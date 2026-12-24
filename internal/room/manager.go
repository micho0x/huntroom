package room

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
)

const (
	StatusIncomplete = "incomplete"
	StatusComplete   = "complete"
)

var ErrCancelled = errors.New("cancelled")

type PendingError struct {
	Room    store.RoomRecord
	Pending []string
	Cause   error
}

func FormatResumeCommand(name string) string {
	return "huntroom resume " + quoteShellArg(name)
}

func quoteShellArg(value string) string {
	if value == "" {
		return "''"
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
			return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
		}
	}
	return value
}

func (e *PendingError) Error() string {
	pending := strings.Join(e.Pending, ", ")
	if pending == "" {
		pending = "room state"
	}
	message := fmt.Sprintf("room %q was created but is incomplete; pending: %s. Run `%s` to continue", e.Room.Name, pending, FormatResumeCommand(e.Room.Name))
	if e.Cause != nil {
		message += ". " + e.Cause.Error()
	}
	return message
}

func (e *PendingError) Unwrap() error { return e.Cause }

type Manager struct {
	Store  *store.Store
	Runner telegram.Runner
	UI     *ui.UI
}

func (m *Manager) Create(ctx context.Context, cfg store.Config, rawName string, force bool) (store.RoomRecord, error) {
	name, err := ui.ValidateRoomName(rawName)
	if err != nil {
		return store.RoomRecord{}, err
	}
	_, existing, findErr := m.Store.FindRoom(name)
	if findErr == nil {
		if existing.Status == StatusIncomplete {
			return existing, fmt.Errorf("room %q is incomplete; run `%s`", existing.Name, FormatResumeCommand(existing.Name))
		}
		if !force {
			if m.UI == nil || !m.UI.IsTerminal() {
				return existing, fmt.Errorf("room %q is already recorded; use --force to replace its record", existing.Name)
			}
			confirmed, err := m.UI.AskYesNo(fmt.Sprintf("Room %q already exists. Create a new group and replace its record?", existing.Name), false)
			if err != nil {
				return existing, err
			}
			if !confirmed {
				return existing, ErrCancelled
			}
		}
	} else if !errors.Is(findErr, store.ErrNotFound) {
		return store.RoomRecord{}, findErr
	}
	if !cfg.SetupComplete {
		return store.RoomRecord{}, errors.New("setup is incomplete; run `huntroom setup` first")
	}
	topics, err := ui.ValidateTopicList(cfg.DefaultTopics)
	if err != nil {
		return store.RoomRecord{}, fmt.Errorf("default topics are invalid: %w", err)
	}

	var record store.RoomRecord
	created := false
	saved := false
	runErr := m.Runner.Run(ctx, false, nil, func(runCtx context.Context, api telegram.API) error {
		if m.UI != nil {
			m.UI.SetContext(runCtx)
			defer m.UI.SetContext(ctx)
		}
		forum, err := api.CreateForum(runCtx, name)
		if err != nil {
			return err
		}
		record = newRecord(name, forum, cfg, topics)
		created = true
		if err := m.Store.SaveRoom(record); err != nil {
			return err
		}
		saved = true
		return m.finish(runCtx, api, &cfg, &record)
	})
	if runErr != nil {
		if created && !saved {
			return record, fmt.Errorf("Telegram created group %q (channel_id=%d, chat_id=%d), but HuntRoom could not record it in rooms.json: %w", record.Name, record.ChannelID, record.ChatID, runErr)
		}
		if saved && record.Status != StatusComplete {
			return record, m.pending(record, runErr)
		}
		return record, runErr
	}
	if record.Status != StatusComplete {
		return record, m.pending(record, errors.New("some setup steps are still pending"))
	}
	return record, nil
}

func (m *Manager) Resume(ctx context.Context, cfg store.Config, name string) (store.RoomRecord, error) {
	_, record, err := m.Store.FindRoom(name)
	if err != nil {
		return store.RoomRecord{}, fmt.Errorf("room %q: %w", name, err)
	}
	if record.Status == StatusComplete {
		return record, fmt.Errorf("room %q is already complete", record.Name)
	}
	return m.resumeRecord(ctx, &cfg, record)
}

func (m *Manager) ResumeAll(ctx context.Context, cfg store.Config) ([]store.RoomRecord, error) {
	rooms, err := m.Store.LoadRooms()
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(rooms))
	for key, record := range rooms {
		if record.Status == StatusIncomplete {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return nil, nil
	}
	results := make([]store.RoomRecord, 0, len(keys))
	var failures []error
	for _, key := range keys {
		record, err := m.resumeRecord(ctx, &cfg, rooms[key])
		results = append(results, record)
		if err != nil {
			failures = append(failures, err)
		}
	}
	return results, errors.Join(failures...)
}

func (m *Manager) resumeRecord(ctx context.Context, cfg *store.Config, record store.RoomRecord) (store.RoomRecord, error) {
	if !record.Steps.Forum || record.ChannelID == 0 || record.AccessHash == 0 {
		return record, errors.New("room record is missing its Telegram group details; run setup and contact support")
	}
	if record.Topics == nil {
		record.Topics = map[string]int{}
	}
	runErr := m.Runner.Run(ctx, false, nil, func(runCtx context.Context, api telegram.API) error {
		if m.UI != nil {
			m.UI.SetContext(runCtx)
			defer m.UI.SetContext(ctx)
		}
		return m.finish(runCtx, api, cfg, &record)
	})
	if runErr != nil {
		return record, m.pending(record, runErr)
	}
	if record.Status != StatusComplete {
		return record, m.pending(record, errors.New("some setup steps are still pending"))
	}
	return record, nil
}

func newRecord(name string, forum telegram.Forum, cfg store.Config, topics []string) store.RoomRecord {
	folderCopy := cfg.Folder
	var botCopy *store.BotConfig
	botRights := ""
	noBot := cfg.Bot == nil
	if cfg.Bot != nil {
		b := *cfg.Bot
		botCopy = &b
		botRights = cfg.BotRights
		if botRights == "" {
			botRights = "full"
		}
	}
	return store.RoomRecord{
		Name:          name,
		ChannelID:     forum.ID,
		AccessHash:    forum.AccessHash,
		ChatID:        BotAPIChatID(forum.ID),
		Folder:        &folderCopy,
		Bot:           botCopy,
		BotRights:     botRights,
		TopicSnapshot: append([]string(nil), topics...),
		Topics:        make(map[string]int, len(topics)),
		Steps:         store.RoomSteps{Forum: true, BotInvited: noBot, Bot: noBot},
		Status:        StatusIncomplete,
		CreatedAt:     time.Now().UTC(),
	}
}

func BotAPIChatID(channelID int64) int64 {
	return -(1_000_000_000_000 + channelID)
}

func (m *Manager) finish(ctx context.Context, api telegram.API, cfg *store.Config, record *store.RoomRecord) error {
	var failures []error
	forum := telegram.Forum{ID: record.ChannelID, AccessHash: record.AccessHash}

	needsTopics := false
	for _, title := range record.TopicSnapshot {
		if record.Topics[title] <= 0 {
			needsTopics = true
			break
		}
	}
	if needsTopics {
		existing, err := api.ListTopics(ctx, forum)
		if err != nil {
			failures = append(failures, fmt.Errorf("list existing topics before creating missing ones: %w", err))
		} else {
			existingByTitle := indexTopics(existing)
			for _, title := range record.TopicSnapshot {
				if record.Topics[title] > 0 {
					continue
				}
				topicID := existingByTitle[strings.ToLower(title)]
				if topicID <= 0 {
					topicID, err = api.CreateTopic(ctx, forum, title)
					if err != nil {
						failures = append(failures, fmt.Errorf("create topic %q: %w", title, err))
						break
					}
					if topicID <= 0 {
						failures = append(failures, fmt.Errorf("create topic %q: Telegram returned an invalid topic ID %d", title, topicID))
						break
					}
				}
				record.Topics[title] = topicID
				existingByTitle[strings.ToLower(title)] = topicID
				if err := m.Store.SaveRoom(*record); err != nil {
					failures = append(failures, fmt.Errorf("save topic %q ID: %w", title, err))
					break
				}
			}
		}
	}

	if !record.Steps.Folder {
		targetFolder := cfg.Folder
		matchesCurrentConfig := record.Folder == nil || sameFolderConfig(*record.Folder, cfg.Folder)
		if record.Folder != nil {
			targetFolder = *record.Folder
		}
		updatedFolder, switched, err := m.addFolder(ctx, api, targetFolder, forum)
		if err != nil {
			failures = append(failures, fmt.Errorf("add group to folder: %w", err))
		} else {
			folderCopy := updatedFolder
			record.Folder = &folderCopy
			record.Steps.Folder = true
			if err := m.Store.SaveRoom(*record); err != nil {
				record.Steps.Folder = false
				failures = append(failures, fmt.Errorf("save folder completion: %w", err))
			}
			if matchesCurrentConfig || switched {
				cfg.Folder = updatedFolder
				if err := m.Store.SaveConfig(*cfg); err != nil {
					failures = append(failures, fmt.Errorf("save folder selection: %w", err))
				}
			}
		}
	}

	if !(record.Steps.BotInvited && record.Steps.Bot) {
		targetBot := record.Bot
		rights := record.BotRights
		if targetBot == nil && record.Folder == nil {
			targetBot = cfg.Bot
			rights = cfg.BotRights
		}
		if targetBot == nil {
			record.Steps.BotInvited = true
			record.Steps.Bot = true
		} else {
			if rights == "" {
				rights = "full"
			}
			bot := telegram.Bot{ID: targetBot.ID, Username: targetBot.Username, AccessHash: targetBot.AccessHash}
			label := botLabel(targetBot)
			if !record.Steps.BotInvited {
				if err := api.InviteBot(ctx, forum, bot); err != nil {
					failures = append(failures, fmt.Errorf("invite bot %s: %w", label, err))
				} else {
					record.Steps.BotInvited = true
					if err := m.Store.SaveRoom(*record); err != nil {
						failures = append(failures, fmt.Errorf("save bot invite completion: %w", err))
					}
				}
			}
			if record.Steps.BotInvited && !record.Steps.Bot {
				if err := api.PromoteBot(ctx, forum, bot, rights); err != nil {
					failures = append(failures, fmt.Errorf("promote bot %s: %w", label, err))
				} else {
					record.Steps.Bot = true
					if err := m.Store.SaveRoom(*record); err != nil {
						failures = append(failures, fmt.Errorf("save bot promotion completion: %w", err))
					}
				}
			}
		}
	}

	record.Status = StatusIncomplete
	if m.allStepsComplete(*record) {
		record.Status = StatusComplete
	}
	if err := m.Store.SaveRoom(*record); err != nil {
		failures = append(failures, fmt.Errorf("save room status: %w", err))
		record.Status = StatusIncomplete
	}
	return errors.Join(failures...)
}

func (m *Manager) addFolder(ctx context.Context, api telegram.API, target store.FolderConfig, forum telegram.Forum) (store.FolderConfig, bool, error) {
	selected := telegram.Folder{ID: target.ID, Title: target.Title}
	switched := false
	for attempts := 0; attempts < 10; attempts++ {
		folder, err := api.AddForumToFolder(ctx, selected, forum)
		if err == nil {
			return store.FolderConfig{ID: folder.ID, Title: folder.Title}, switched, nil
		}
		if !errors.Is(err, telegram.ErrFolderFull) && !errors.Is(err, telegram.ErrFolderLimit) {
			return store.FolderConfig{}, switched, err
		}
		if m.UI == nil || !m.UI.IsTerminal() {
			return store.FolderConfig{}, switched, err
		}
		if errors.Is(err, telegram.ErrFolderFull) {
			m.UI.Printf("Folder %q is full. Choose another folder (or create a new one).\n", selected.Title)
		} else {
			m.UI.Println("Telegram rejected creating a new folder because the folder limit was reached. Choose an existing folder.")
		}
		folders, listErr := api.ListFolders(ctx)
		if listErr != nil {
			return store.FolderConfig{}, switched, errors.Join(err, listErr)
		}
		choice, chooseErr := m.UI.SelectFolder(folders, telegram.Folder{})
		if chooseErr != nil {
			return store.FolderConfig{}, switched, chooseErr
		}
		if choice.ID != selected.ID || !strings.EqualFold(choice.Title, selected.Title) {
			switched = true
		}
		selected = choice
	}
	return store.FolderConfig{}, switched, errors.New("too many folder retries; choose a folder with available space and run resume")
}

func sameFolderConfig(a, b store.FolderConfig) bool {
	if a.ID > 0 && b.ID > 0 {
		return a.ID == b.ID
	}
	return a.ID == b.ID && strings.EqualFold(strings.TrimSpace(a.Title), strings.TrimSpace(b.Title))
}

func botLabel(bot *store.BotConfig) string {
	if bot.Username != "" {
		return "@" + bot.Username
	}
	return fmt.Sprintf("ID %d", bot.ID)
}

func (m *Manager) allStepsComplete(record store.RoomRecord) bool {
	if !record.Steps.Forum || !record.Steps.Folder || !record.Steps.BotInvited || !record.Steps.Bot {
		return false
	}
	for _, title := range record.TopicSnapshot {
		if record.Topics[title] <= 0 {
			return false
		}
	}
	return true
}

func (m *Manager) pending(record store.RoomRecord, cause error) error {
	pending := make([]string, 0)
	if !record.Steps.Forum {
		pending = append(pending, "forum")
	}
	for _, title := range record.TopicSnapshot {
		if record.Topics[title] <= 0 {
			pending = append(pending, "topic "+title)
		}
	}
	if !record.Steps.Folder {
		pending = append(pending, "folder")
	}
	if !record.Steps.BotInvited {
		pending = append(pending, "bot invite")
	} else if !record.Steps.Bot {
		pending = append(pending, "bot promotion")
	}
	return &PendingError{Room: record, Pending: pending, Cause: cause}
}

func indexTopics(topics []telegram.Topic) map[string]int {
	indexed := make(map[string]int, len(topics))
	for _, topic := range topics {
		if topic.ID <= 0 {
			continue
		}
		key := strings.ToLower(topic.Title)
		if _, exists := indexed[key]; !exists {
			indexed[key] = topic.ID
		}
	}
	return indexed
}
