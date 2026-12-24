package ui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	tg "github.com/micho0x/huntroom/internal/telegram"
)

func TestValidateNames(t *testing.T) {
	if got, err := ValidateRoomName("  acme  "); err != nil || got != "acme" {
		t.Fatalf("ValidateRoomName = %q, %v", got, err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("x", 129)} {
		if _, err := ValidateRoomName(name); err == nil {
			t.Errorf("expected invalid room name for %q", name)
		}
	}
	for _, name := range []string{"", "General", strings.Repeat("x", 129)} {
		if _, err := ValidateTopicName(name); err == nil {
			t.Errorf("expected invalid topic name for %q", name)
		}
	}
	if _, err := ValidateTopicList([]string{"Leads", "leads"}); err == nil {
		t.Fatal("expected case-insensitive duplicate error")
	}
	if _, err := ValidateTopicList(nil); err == nil {
		t.Fatal("expected empty topic list error")
	}
}

func TestTopicEditorAddDeleteAndConfirm(t *testing.T) {
	var output bytes.Buffer
	ui := NewForTest(strings.NewReader("a\nFindings\nd\n2\nc\n"), &output)
	topics, err := ui.EditTopics([]string{"Leads", "Alerts"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(topics, ",") != "Leads,Findings" {
		t.Fatalf("topics = %#v", topics)
	}
	if !strings.Contains(output.String(), "Topics:") {
		t.Fatalf("editor did not print list: %s", output.String())
	}
}

func TestTopicEditorDoesNotDeleteLastTopic(t *testing.T) {
	var output bytes.Buffer
	ui := NewForTest(strings.NewReader("d\nc\n"), &output)
	topics, err := ui.EditTopics([]string{"Leads"})
	if err != nil {
		t.Fatal(err)
	}
	if len(topics) != 1 || topics[0] != "Leads" {
		t.Fatalf("topics = %#v", topics)
	}
	if !strings.Contains(output.String(), "At least one topic is required") {
		t.Fatalf("missing protection message: %s", output.String())
	}
}

func TestTopicEditorEditAndValidation(t *testing.T) {
	var output bytes.Buffer
	ui := NewForTest(strings.NewReader("e\n1\n\ne\n1\nGeneral\ne\n1\nalerts\ne\n1\nTriage\nc\n"), &output)
	topics, err := ui.EditTopics([]string{"Leads", "Alerts"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(topics, ",") != "Triage,Alerts" {
		t.Fatalf("topics = %#v", topics)
	}
	if !strings.Contains(output.String(), "reserved") || !strings.Contains(output.String(), "duplicated") {
		t.Fatalf("missing validation messages: %s", output.String())
	}
}

func TestReadCustomTopics(t *testing.T) {
	var output bytes.Buffer
	ui := NewForTest(strings.NewReader("\nGeneral\nLeads\nleads\nNotes\n\n"), &output)
	topics, err := ui.ReadCustomTopics()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(topics, ",") != "Leads,Notes" {
		t.Fatalf("topics = %#v", topics)
	}
	if !strings.Contains(output.String(), "At least one topic is required") {
		t.Fatalf("missing empty-list protection: %s", output.String())
	}
}

func TestSelectFolderWithNoFoldersUsesHuntRoomDefault(t *testing.T) {
	var output bytes.Buffer
	ui := NewForTest(strings.NewReader("\n"), &output)
	selected, err := ui.SelectFolder(nil, tg.Folder{})
	if err != nil {
		t.Fatal(err)
	}
	if selected.ID != 0 || selected.Title != "HuntRoom" {
		t.Fatalf("SelectFolder = %#v", selected)
	}
	if !strings.Contains(output.String(), "Folder name [HuntRoom]:") {
		t.Fatalf("unexpected prompt: %s", output.String())
	}
}

func TestSelectFolderWithManyFoldersAndCreateRules(t *testing.T) {
	var output bytes.Buffer
	folders := []tg.Folder{
		{ID: 10, Title: "Research"},
		{ID: 2, Title: "Shared", Shared: true},
		{ID: 4, Title: "Archive"},
	}
	// Prefer ID match (folder 2) over title match (folder 1), even when renamed.
	ui := NewForTest(strings.NewReader("\n"), &output)
	selected, err := ui.SelectFolder(folders, tg.Folder{ID: 2, Title: "Research"})
	if err != nil || selected.ID != 2 || !selected.Shared {
		t.Fatalf("ID-first selection = %#v, %v", selected, err)
	}
	if !strings.Contains(output.String(), "Shared (shared)") || !strings.Contains(output.String(), "4. Create a new folder") {
		t.Fatalf("unexpected picker output: %s", output.String())
	}

	// Create new folder: invalid >12 chars resets default to HuntRoom; duplicate prompt accepted.
	output.Reset()
	ui = NewForTest(strings.NewReader("4\nVeryLongFolderName\nResearch\ny\n"), &output)
	selected, err = ui.SelectFolder(folders, tg.Folder{ID: 10, Title: "Research"})
	if err != nil || selected.ID != 10 {
		t.Fatalf("duplicate accept = %#v, %v", selected, err)
	}
	if !strings.Contains(output.String(), "at most 12 characters") || strings.Contains(output.String(), "[VeryLongFolderName]") {
		t.Fatalf("invalid title leaked as default: %s", output.String())
	}
}

func TestSelectFolderDeclineDuplicateHuntRoomAndDeferredDefault(t *testing.T) {
	var output bytes.Buffer
	folders := []tg.Folder{{ID: 2, Title: "HuntRoom"}}
	ui := NewForTest(strings.NewReader("2\n\nn\nBounties\n"), &output)
	selected, err := ui.SelectFolder(folders, tg.Folder{})
	if err != nil || selected.ID != 0 || selected.Title != "Bounties" {
		t.Fatalf("declined HuntRoom duplicate = %#v, %v", selected, err)
	}

	output.Reset()
	ui = NewForTest(strings.NewReader("\n"), &output)
	selected, err = ui.SelectFolder(nil, tg.Folder{ID: 0, Title: "Targets"})
	if err != nil || selected.ID != 0 || selected.Title != "Targets" {
		t.Fatalf("deferred folder default = %#v, %v", selected, err)
	}
}

func TestChooseNumberRejectsTrailingText(t *testing.T) {
	ui := NewForTest(strings.NewReader("1x\n2\n"), &bytes.Buffer{})
	got, err := ui.ChooseNumber("Choose: ", 1, 3)
	if err != nil || got != 2 {
		t.Fatalf("ChooseNumber = %d, %v", got, err)
	}
}

func TestAskCanBeCancelled(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	ui := NewForTest(reader, &bytes.Buffer{})
	ctx, cancel := context.WithCancel(context.Background())
	ui.SetContext(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := ui.Ask("value: ")
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Ask error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Ask did not return after cancellation")
	}
	// A subsequent read after cancellation must reuse the pending reader without racing.
	ui.SetContext(context.Background())
	go func() {
		_, _ = io.WriteString(writer, "after\n")
	}()
	got, err := ui.Ask("next: ")
	if err != nil || got != "after" {
		t.Fatalf("Ask after cancellation = %q, %v", got, err)
	}
}

func TestAskRequiresTerminal(t *testing.T) {
	ui := New(strings.NewReader("x\n"), &bytes.Buffer{})
	if _, err := ui.Ask("value: "); !errors.Is(err, ErrNeedsTerminal) {
		t.Fatalf("Ask error = %v", err)
	}
}
