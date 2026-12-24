package room

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
)

func TestBotAPIChatID(t *testing.T) {
	if got, want := BotAPIChatID(1234567890), int64(-1001234567890); got != want {
		t.Fatalf("BotAPIChatID = %d, want %d", got, want)
	}
}

func TestResumeAfterFailureDoesNotDuplicateCreatedWork(t *testing.T) {
	for _, failure := range []string{"topic", "folder", "invite", "promote"} {
		t.Run(failure, func(t *testing.T) {
			s, err := store.NewAt(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			fake := &fakeAPI{
				failOnce: failure,
				topics:   make(map[string]int),
			}
			manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
			cfg := testConfig()
			record, err := manager.Create(context.Background(), cfg, "acme", false)
			var pending *PendingError
			if !errors.As(err, &pending) {
				t.Fatalf("Create error = %v, want PendingError", err)
			}
			if record.Status != StatusIncomplete {
				t.Fatalf("initial status = %q", record.Status)
			}

			record, err = manager.Resume(context.Background(), cfg, "acme")
			if err != nil {
				t.Fatalf("Resume: %v", err)
			}
			if record.Status != StatusComplete {
				t.Fatalf("resumed status = %q", record.Status)
			}
			if fake.createForumCalls != 1 {
				t.Fatalf("CreateForum calls = %d, want 1", fake.createForumCalls)
			}
			for _, title := range cfg.DefaultTopics {
				if fake.topicCreates[title] != 1 {
					t.Errorf("CreateTopic(%q) calls = %d, want 1", title, fake.topicCreates[title])
				}
			}
			if fake.folderUpdates != 1 {
				t.Errorf("successful folder updates = %d, want 1", fake.folderUpdates)
			}
			if !fake.botInvited || !fake.botPromoted {
				t.Errorf("bot state invited=%t promoted=%t", fake.botInvited, fake.botPromoted)
			}
			if failure == "promote" && fake.inviteCalls != 1 {
				t.Errorf("invite calls after promote retry = %d, want 1", fake.inviteCalls)
			}
		})
	}
}

func TestCreateForumFailureDoesNotRecordRoom(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeAPI{failOnce: "forum", topics: make(map[string]int)}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
	if _, err := manager.Create(context.Background(), testConfig(), "acme", false); err == nil {
		t.Fatal("expected forum creation failure")
	}
	rooms, err := s.LoadRooms()
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 0 {
		t.Fatalf("rooms after failed forum creation = %#v", rooms)
	}
}

func testConfig() store.Config {
	return store.Config{
		SetupComplete: true,
		BotRights:     "full",
		Folder:        store.FolderConfig{Title: "Research"},
		DefaultTopics: []string{"Leads", "Alerts"},
		Bot:           &store.BotConfig{ID: 77, Username: "testbot", AccessHash: 88},
	}
}

type fakeRunner struct{ api telegram.API }

func (r fakeRunner) Run(ctx context.Context, _ bool, _ telegram.AuthPrompter, fn func(context.Context, telegram.API) error) error {
	return fn(ctx, r.api)
}

func (fakeRunner) Logout(context.Context) error { return nil }

type fakeAPI struct {
	failOnce         string
	failed           bool
	topics           map[string]int
	topicCreates     map[string]int
	listTopicCalls   int
	createForumCalls int
	folderUpdates    int
	folderCalls      []telegram.Folder
	inviteCalls      int
	promoteCalls     int
	lastBot          telegram.Bot
	lastRights       string
	botInvited       bool
	botPromoted      bool
	createdFolderID  int
	nextForumID      int64
	onCreateForum    func()
}

func (f *fakeAPI) fail(step string) bool {
	if f.failOnce == step && !f.failed {
		f.failed = true
		return true
	}
	return false
}

func (f *fakeAPI) CreateForum(context.Context, string) (telegram.Forum, error) {
	f.createForumCalls++
	if f.fail("forum") {
		return telegram.Forum{}, errors.New("injected forum failure")
	}
	if f.onCreateForum != nil {
		f.onCreateForum()
	}
	id := f.nextForumID
	if id == 0 {
		id = 42
	}
	return telegram.Forum{ID: id, AccessHash: id + 1}, nil
}

func (f *fakeAPI) CreateTopic(_ context.Context, _ telegram.Forum, title string) (int, error) {
	if f.topicCreates == nil {
		f.topicCreates = make(map[string]int)
	}
	f.topicCreates[title]++
	id := len(f.topics) + 3
	f.topics[title] = id
	if title == "Alerts" && f.fail("topic") {
		return 0, errors.New("reply lost after topic was created")
	}
	return id, nil
}

func (f *fakeAPI) ListTopics(context.Context, telegram.Forum) ([]telegram.Topic, error) {
	f.listTopicCalls++
	result := make([]telegram.Topic, 0, len(f.topics))
	for title, id := range f.topics {
		result = append(result, telegram.Topic{ID: id, Title: title})
	}
	return result, nil
}

func (f *fakeAPI) ListFolders(context.Context) ([]telegram.Folder, error) {
	return []telegram.Folder{{ID: 2, Title: "Research"}, {ID: 5, Title: "Overflow"}}, nil
}

func (f *fakeAPI) AddForumToFolder(_ context.Context, folder telegram.Folder, _ telegram.Forum) (telegram.Folder, error) {
	f.folderCalls = append(f.folderCalls, folder)
	if f.fail("folder") {
		return telegram.Folder{}, telegram.ErrFolderFull
	}
	f.folderUpdates++
	id := folder.ID
	if id == 0 {
		if f.createdFolderID != 0 {
			id = f.createdFolderID
		} else {
			f.createdFolderID = 2
			id = 2
		}
	}
	return telegram.Folder{ID: id, Title: folder.Title}, nil
}

func (f *fakeAPI) ResolveBot(context.Context, string) (telegram.Bot, error) {
	return telegram.Bot{}, errors.New("not used")
}

func (f *fakeAPI) FindBotByID(context.Context, int64) (telegram.Bot, bool, error) {
	return telegram.Bot{}, false, errors.New("not used")
}

func (f *fakeAPI) InviteBot(_ context.Context, _ telegram.Forum, bot telegram.Bot) error {
	f.inviteCalls++
	f.lastBot = bot
	if f.fail("invite") {
		return errors.New("injected invite failure")
	}
	f.botInvited = true
	return nil
}

func (f *fakeAPI) PromoteBot(_ context.Context, _ telegram.Forum, bot telegram.Bot, rights string) error {
	f.promoteCalls++
	f.lastBot = bot
	f.lastRights = rights
	if f.fail("promote") {
		return errors.New("injected promotion failure")
	}
	f.botPromoted = true
	return nil
}

func TestResumeIncompleteNamesCaseInsensitively(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	record := newRecord("Acme", telegram.Forum{ID: 42, AccessHash: 43}, cfg, []string{"Leads", "Alerts", "Notes"})
	if err := s.SaveRoom(record); err != nil {
		t.Fatal(err)
	}
	fake := &fakeAPI{topics: make(map[string]int)}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
	resumed, err := manager.Resume(context.Background(), cfg, "acme")
	if err != nil {
		t.Fatalf("Resume(acme): %v", err)
	}
	if resumed.Status != StatusComplete || resumed.Name != "Acme" {
		t.Fatalf("unexpected resumed record: %#v", resumed)
	}
	if fake.listTopicCalls != 1 {
		t.Fatalf("ListTopics calls = %d, want 1", fake.listTopicCalls)
	}
}

func TestInitialSaveRoomFailureDoesNotReturnPendingError(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeAPI{
		topics:      make(map[string]int),
		nextForumID: 777,
		onCreateForum: func() {
			// Make rooms.json a directory right after CreateForum succeeds so SaveRoom fails.
			_ = os.Mkdir(s.RoomsPath(), 0o700)
		},
	}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
	_, err = manager.Create(context.Background(), testConfig(), "acme", false)
	if err == nil {
		t.Fatal("expected SaveRoom failure")
	}
	var pending *PendingError
	if errors.As(err, &pending) {
		t.Fatalf("expected non-PendingError when initial SaveRoom fails, got %v", err)
	}
	if !strings.Contains(err.Error(), "777") || !strings.Contains(err.Error(), "-1000000000777") {
		t.Fatalf("error missing created IDs: %v", err)
	}
}

func TestCreateDuplicateAndNoBotBehavior(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Bot = nil
	fake := &fakeAPI{topics: make(map[string]int)}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}

	record, err := manager.Create(context.Background(), cfg, "acme", false)
	if err != nil {
		t.Fatalf("Create without bot: %v", err)
	}
	if record.Status != StatusComplete || fake.inviteCalls != 0 || fake.promoteCalls != 0 {
		t.Fatalf("unexpected no-bot result: record=%#v invites=%d promotes=%d", record, fake.inviteCalls, fake.promoteCalls)
	}

	if _, err := manager.Create(context.Background(), cfg, "ACME", false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("duplicate without terminal/force error = %v", err)
	}
	if _, err := manager.Create(context.Background(), cfg, "ACME", true); err != nil {
		t.Fatalf("duplicate with --force failed: %v", err)
	}
}

func TestResumeUsesSnapshottedFolderBotAndRights(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldCfg := testConfig()
	oldCfg.BotRights = "minimal"
	record := newRecord("acme", telegram.Forum{ID: 42, AccessHash: 43}, oldCfg, []string{"Leads"})
	if err := s.SaveRoom(record); err != nil {
		t.Fatal(err)
	}
	newCfg := store.Config{
		SetupComplete: true,
		BotRights:     "full",
		Folder:        store.FolderConfig{ID: 99, Title: "LaterFolder"},
		DefaultTopics: []string{"Different"},
		Bot:           nil,
	}
	if err := s.SaveConfig(newCfg); err != nil {
		t.Fatal(err)
	}
	fake := &fakeAPI{topics: make(map[string]int)}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
	resumed, err := manager.Resume(context.Background(), newCfg, "acme")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resumed.Folder == nil || resumed.Folder.Title != "Research" {
		t.Fatalf("expected original folder snapshot, got %#v", resumed.Folder)
	}
	if fake.lastBot.Username != "testbot" || fake.lastRights != "minimal" {
		t.Fatalf("expected original bot/rights, got bot=%#v rights=%q", fake.lastBot, fake.lastRights)
	}
	loadedCfg, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loadedCfg.Folder.ID != 99 || loadedCfg.Folder.Title != "LaterFolder" {
		t.Fatalf("resume overwrote unrelated default folder: %#v", loadedCfg.Folder)
	}
}

func TestResumeAllPropagatesUpdatedFolderToConfigAndNextRoom(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	r1 := newRecord("alpha", telegram.Forum{ID: 1, AccessHash: 2}, cfg, []string{"Leads"})
	r1.Folder = nil // legacy record uses live cfg.Folder
	r2 := newRecord("beta", telegram.Forum{ID: 3, AccessHash: 4}, cfg, []string{"Leads"})
	r2.Folder = nil
	if err := s.SaveRoom(r1); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRoom(r2); err != nil {
		t.Fatal(err)
	}
	fake := &fakeAPI{topics: make(map[string]int)}
	manager := Manager{Store: s, Runner: fakeRunner{api: fake}}
	results, err := manager.ResumeAll(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ResumeAll: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if len(fake.folderCalls) != 2 || fake.folderCalls[0].ID != 0 || fake.folderCalls[1].ID != 2 {
		t.Fatalf("expected second room to see updated folder ID 2, got %#v", fake.folderCalls)
	}
}

func TestAddFolderExplainsFullFolderAndRetries(t *testing.T) {
	var output bytes.Buffer
	fake := &fakeAPI{failOnce: "folder", topics: make(map[string]int)}
	manager := Manager{UI: ui.NewForTest(strings.NewReader("2\n"), &output)}
	got, switched, err := manager.addFolder(context.Background(), fake, store.FolderConfig{ID: 2, Title: "Research"}, telegram.Forum{ID: 42, AccessHash: 43})
	if err != nil {
		t.Fatalf("addFolder: %v", err)
	}
	if !switched || got.ID != 5 || got.Title != "Overflow" {
		t.Fatalf("got=%#v switched=%t", got, switched)
	}
	if !strings.Contains(output.String(), "is full") {
		t.Fatalf("expected full-folder explanation in output: %s", output.String())
	}
}

func TestFormatResumeCommandQuotesSpaces(t *testing.T) {
	if got := FormatResumeCommand("acme"); got != "huntroom resume acme" {
		t.Fatalf("got %q", got)
	}
	if got := FormatResumeCommand("My Target's Room"); got != "huntroom resume 'My Target'\\''s Room'" {
		t.Fatalf("got %q", got)
	}
}
