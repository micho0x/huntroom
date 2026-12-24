package telegram

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestAppendForumPeerPreservesDialogFilter(t *testing.T) {
	pinned := &tg.InputPeerUser{UserID: 11, AccessHash: 12}
	included := &tg.InputPeerChat{ChatID: 13}
	excluded := &tg.InputPeerChannel{ChannelID: 14, AccessHash: 15}
	filter := &tg.DialogFilter{
		ID: 4, Title: tg.TextWithEntities{Text: "Research"},
		Contacts: true, Groups: true, ExcludeMuted: true, ExcludeRead: true,
		PinnedPeers:  []tg.InputPeerClass{pinned},
		IncludePeers: []tg.InputPeerClass{included},
		ExcludePeers: []tg.InputPeerClass{excluded},
	}
	filter.SetEmoticon("🔎")
	filter.SetColor(5)
	filter.SetTitleNoanimate(true)
	before := *filter
	beforePinned := append([]tg.InputPeerClass(nil), filter.PinnedPeers...)
	beforeIncluded := append([]tg.InputPeerClass(nil), filter.IncludePeers...)
	beforeExcluded := append([]tg.InputPeerClass(nil), filter.ExcludePeers...)
	wanted := &tg.InputPeerChannel{ChannelID: 99, AccessHash: 100}

	updatedClass, count, changed, err := appendForumPeer(filter, wanted)
	if err != nil {
		t.Fatal(err)
	}
	updated, ok := updatedClass.(*tg.DialogFilter)
	if !ok {
		t.Fatalf("updated filter type = %T", updatedClass)
	}
	if !changed || count != 3 {
		t.Fatalf("changed=%t count=%d", changed, count)
	}
	if updated.ID != before.ID || updated.Title.Text != before.Title.Text || updated.Contacts != before.Contacts || updated.Groups != before.Groups || updated.ExcludeMuted != before.ExcludeMuted || updated.ExcludeRead != before.ExcludeRead || updated.TitleNoanimate != before.TitleNoanimate {
		t.Fatal("dialog filter scalar fields changed")
	}
	if emoticon, ok := updated.GetEmoticon(); !ok || emoticon != "🔎" {
		t.Fatalf("emoticon = %q, %t", emoticon, ok)
	}
	if color, ok := updated.GetColor(); !ok || color != 5 {
		t.Fatalf("color = %d, %t", color, ok)
	}
	if !reflect.DeepEqual(updated.PinnedPeers, beforePinned) || !reflect.DeepEqual(updated.ExcludePeers, beforeExcluded) {
		t.Fatal("pinned or excluded peers changed")
	}
	if len(updated.IncludePeers) != 2 || !reflect.DeepEqual(updated.IncludePeers[0], included) || !reflect.DeepEqual(updated.IncludePeers[1], wanted) {
		t.Fatalf("included peers = %#v", updated.IncludePeers)
	}
	if len(filter.IncludePeers) != 1 || !reflect.DeepEqual(filter.IncludePeers, beforeIncluded) {
		t.Fatal("the source filter was mutated")
	}
}

func TestAppendForumPeerPreservesSharedChatlistFields(t *testing.T) {
	filter := &tg.DialogFilterChatlist{
		ID: 7, Title: tg.TextWithEntities{Text: "Shared"}, HasMyInvites: true,
		PinnedPeers:  []tg.InputPeerClass{&tg.InputPeerChat{ChatID: 23}},
		IncludePeers: []tg.InputPeerClass{&tg.InputPeerUser{UserID: 24, AccessHash: 25}},
	}
	filter.SetEmoticon("📌")
	filter.SetColor(3)
	wanted := &tg.InputPeerChannel{ChannelID: 26, AccessHash: 27}

	updatedClass, count, changed, err := appendForumPeer(filter, wanted)
	if err != nil {
		t.Fatal(err)
	}
	updated, ok := updatedClass.(*tg.DialogFilterChatlist)
	if !ok {
		t.Fatalf("updated filter type = %T", updatedClass)
	}
	if !changed || count != 3 || updated.ID != filter.ID || updated.Title.Text != filter.Title.Text || !updated.HasMyInvites {
		t.Fatalf("shared filter was not preserved: %#v", updated)
	}
	if emoticon, ok := updated.GetEmoticon(); !ok || emoticon != "📌" {
		t.Fatalf("emoticon = %q, %t", emoticon, ok)
	}
	if color, ok := updated.GetColor(); !ok || color != 3 {
		t.Fatalf("color = %d, %t", color, ok)
	}
	if len(filter.IncludePeers) != 1 || len(updated.IncludePeers) != 2 {
		t.Fatalf("source includes=%d updated includes=%d", len(filter.IncludePeers), len(updated.IncludePeers))
	}
}

func TestHasChannelRecognizesMessageReference(t *testing.T) {
	peers := []tg.InputPeerClass{&tg.InputPeerChannelFromMessage{ChannelID: 123, MsgID: 4, Peer: &tg.InputPeerChat{ChatID: 5}}}
	if !hasChannel(peers, &tg.InputPeerChannel{ChannelID: 123, AccessHash: 456}) {
		t.Fatal("channel message reference was not recognized as the same channel")
	}
}

func TestBotAdminRights(t *testing.T) {
	full := botAdminRights("full")
	if !full.ChangeInfo || !full.DeleteMessages || !full.BanUsers || !full.InviteUsers || !full.PinMessages || !full.AddAdmins || !full.ManageCall || !full.Other || !full.ManageTopics || !full.ManageRanks || !full.ManageWelcomeMessages || !full.ManageLinkedPeers {
		t.Fatalf("full rights missing a supergroup permission: %#v", full)
	}
	if full.Anonymous || full.PostMessages || full.EditMessages || full.PostStories || full.EditStories || full.DeleteStories || full.ManageDirectMessages {
		t.Fatalf("full rights enabled a forbidden or channel-only permission: %#v", full)
	}
	minimal := botAdminRights("minimal")
	if !minimal.ManageTopics || !minimal.PinMessages {
		t.Fatalf("minimal rights missing topic or pin permission: %#v", minimal)
	}
	if minimal.ChangeInfo || minimal.DeleteMessages || minimal.BanUsers || minimal.InviteUsers || minimal.AddAdmins || minimal.ManageCall || minimal.Other || minimal.Anonymous {
		t.Fatalf("minimal rights include an extra permission: %#v", minimal)
	}
}

func TestAppendForumPeerDoesNotDuplicateChannel(t *testing.T) {
	peer := &tg.InputPeerChannel{ChannelID: 55, AccessHash: 56}
	filter := &tg.DialogFilter{ID: 2, Title: tg.TextWithEntities{Text: "Existing"}, IncludePeers: []tg.InputPeerClass{peer}}
	updated, count, changed, err := appendForumPeer(filter, &tg.InputPeerChannel{ChannelID: 55, AccessHash: 99})
	if err != nil {
		t.Fatal(err)
	}
	got := updated.(*tg.DialogFilter)
	if changed || count != 1 || len(got.IncludePeers) != 1 {
		t.Fatalf("changed=%t count=%d includes=%d", changed, count, len(got.IncludePeers))
	}
}

func TestCountDistinctPeersDeduplicatesPinnedAndIncluded(t *testing.T) {
	pinned := &tg.InputPeerChannel{ChannelID: 55, AccessHash: 56}
	included := &tg.InputPeerChannel{ChannelID: 55, AccessHash: 99}
	filter := &tg.DialogFilter{
		ID:           2,
		Title:        tg.TextWithEntities{Text: "Work"},
		PinnedPeers:  []tg.InputPeerClass{pinned},
		IncludePeers: []tg.InputPeerClass{included},
	}
	_, count, changed, err := appendForumPeer(filter, &tg.InputPeerChannel{ChannelID: 77, AccessHash: 78})
	if err != nil {
		t.Fatal(err)
	}
	if !changed || count != 2 {
		t.Fatalf("changed=%t count=%d, want true and 2 (deduplicated)", changed, count)
	}
}

func TestNextTopicOffsetRespectsOrderByCreateDate(t *testing.T) {
	last := &tg.ForumTopic{ID: 10, Date: 1000, TopMessage: 50, Peer: &tg.PeerChannel{ChannelID: 7}}
	messages := []tg.MessageClass{
		&tg.Message{ID: 50, Date: 9999, PeerID: &tg.PeerChannel{ChannelID: 7}},
	}
	date, id, topic := nextTopicOffset(last, true, messages)
	if date != 1000 || id != 50 || topic != 10 {
		t.Fatalf("OrderByCreateDate=true got (%d,%d,%d), want (1000,50,10)", date, id, topic)
	}
	date, id, topic = nextTopicOffset(last, false, messages)
	if date != 9999 || id != 50 || topic != 10 {
		t.Fatalf("OrderByCreateDate=false got (%d,%d,%d), want (9999,50,10)", date, id, topic)
	}
}

func TestNextDialogOffsetMatchesPeerAndSkipsDialogFolder(t *testing.T) {
	dialogs := []tg.DialogClass{
		&tg.Dialog{Peer: &tg.PeerChannel{ChannelID: 100}, TopMessage: 42},
		&tg.DialogFolder{Peer: &tg.PeerChannel{ChannelID: 200}, TopMessage: 42},
	}
	chats := []tg.ChatClass{
		&tg.Channel{ID: 100, AccessHash: 101},
		&tg.Channel{ID: 200, AccessHash: 201},
	}
	messages := []tg.MessageClass{
		&tg.Message{ID: 42, Date: 1111, PeerID: &tg.PeerChannel{ChannelID: 100}},
		&tg.Message{ID: 42, Date: 2222, PeerID: &tg.PeerChannel{ChannelID: 200}},
	}
	date, id, peer, ok := nextDialogOffset(dialogs, nil, chats, messages)
	if !ok || date != 2222 || id != 42 {
		t.Fatalf("got ok=%t date=%d id=%d peer=%#v", ok, date, id, peer)
	}
	ch, ok := peer.(*tg.InputPeerChannel)
	if !ok || ch.ChannelID != 200 {
		t.Fatalf("expected channel 200, got %#v", peer)
	}
}

func TestIsDeadSessionUsesTGErrorType(t *testing.T) {
	if !isDeadSession(fmt.Errorf("wrap: %w", tgerr.New(401, "AUTH_KEY_UNREGISTERED"))) {
		t.Fatal("expected AUTH_KEY_UNREGISTERED to match")
	}
	if !isDeadSession(tgerr.New(401, "SESSION_REVOKED")) {
		t.Fatal("expected SESSION_REVOKED to match")
	}
	if isDeadSession(errors.New("room name SESSION_REVOKED failed")) {
		t.Fatal("plain text containing SESSION_REVOKED must not match")
	}
}

func TestFormatMissingInvitees(t *testing.T) {
	got := formatMissingInvitees([]tg.MissingInvitee{
		{UserID: 1, PremiumWouldAllowInvite: true},
		{UserID: 2, PremiumRequiredForPm: true},
		{UserID: 3},
	})
	for _, sub := range []string{"user 1:", "Telegram Premium is required to invite", "user 2:", "send an invite link", "user 3:", "privacy settings prevent"} {
		if !strings.Contains(got, sub) {
			t.Errorf("formatMissingInvitees = %q, missing %q", got, sub)
		}
	}
}
