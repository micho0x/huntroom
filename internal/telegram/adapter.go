package telegram

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var ErrFolderFull = errors.New("the selected Telegram folder is full")
var ErrFolderLimit = errors.New("Telegram folder limit reached")
var ErrBotNoChats = errors.New("the bot cannot be added to groups; enable /setjoingroups in @BotFather")

type rpc struct {
	client  *tg.Client
	premium bool
}

func (r *rpc) CreateForum(ctx context.Context, title string) (Forum, error) {
	request := &tg.ChannelsCreateChannelRequest{Title: title, About: ""}
	request.SetMegagroup(true)
	request.SetForum(true)
	updates, err := r.client.ChannelsCreateChannel(ctx, request)
	if err != nil {
		return Forum{}, err
	}
	chats, _, err := updateContents(updates)
	if err != nil {
		return Forum{}, err
	}
	for _, chat := range chats {
		if channel, ok := chat.(*tg.Channel); ok && channel.Megagroup {
			return Forum{ID: channel.ID, AccessHash: channel.AccessHash}, nil
		}
	}
	return Forum{}, errors.New("Telegram created the group but did not return its channel ID and access hash")
}

func (r *rpc) CreateTopic(ctx context.Context, forum Forum, title string) (int, error) {
	randomID, err := randomID()
	if err != nil {
		return 0, fmt.Errorf("generate topic request ID: %w", err)
	}
	request := &tg.MessagesCreateForumTopicRequest{
		Peer:     &tg.InputPeerChannel{ChannelID: forum.ID, AccessHash: forum.AccessHash},
		Title:    title,
		RandomID: randomID,
	}
	updates, err := r.client.MessagesCreateForumTopic(ctx, request)
	if err != nil {
		return 0, err
	}
	_, items, err := updateContents(updates)
	if err != nil {
		return 0, err
	}
	for _, update := range items {
		newMessage, ok := update.(*tg.UpdateNewChannelMessage)
		if !ok {
			continue
		}
		service, ok := newMessage.Message.(*tg.MessageService)
		if !ok {
			continue
		}
		action, ok := service.Action.(*tg.MessageActionTopicCreate)
		if ok && action.Title == title {
			return service.ID, nil
		}
	}
	return 0, fmt.Errorf("Telegram created topic %q but did not return its service-message ID", title)
}

func randomID() (int64, error) {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return 0, err
	}
	return int64(binary.LittleEndian.Uint64(data[:])), nil
}

func updateContents(updates tg.UpdatesClass) ([]tg.ChatClass, []tg.UpdateClass, error) {
	switch updates := updates.(type) {
	case *tg.Updates:
		return updates.Chats, updates.Updates, nil
	case *tg.UpdatesCombined:
		return updates.Chats, updates.Updates, nil
	default:
		return nil, nil, fmt.Errorf("unexpected Telegram updates response %T", updates)
	}
}

func (r *rpc) ListTopics(ctx context.Context, forum Forum) ([]Topic, error) {
	peer := &tg.InputPeerChannel{ChannelID: forum.ID, AccessHash: forum.AccessHash}
	var result []Topic
	seen := make(map[int]struct{})
	var offsetDate, offsetID, offsetTopic int
	for page := 0; page < 100; page++ {
		response, err := r.client.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
			Peer: peer, Limit: 100, OffsetDate: offsetDate, OffsetID: offsetID, OffsetTopic: offsetTopic,
		})
		if err != nil {
			return nil, err
		}
		if len(response.Topics) == 0 {
			break
		}
		added := 0
		for _, item := range response.Topics {
			if topic, ok := item.(*tg.ForumTopic); ok {
				if _, exists := seen[topic.ID]; exists {
					continue
				}
				seen[topic.ID] = struct{}{}
				result = append(result, Topic{ID: topic.ID, Title: topic.Title})
				added++
			}
		}
		if added == 0 || len(result) >= response.Count {
			break
		}
		last, ok := response.Topics[len(response.Topics)-1].(*tg.ForumTopic)
		if !ok {
			break
		}
		offsetDate, offsetID, offsetTopic = nextTopicOffset(last, response.OrderByCreateDate, response.Messages)
	}
	return result, nil
}

func nextTopicOffset(last *tg.ForumTopic, orderByCreateDate bool, messages []tg.MessageClass) (offsetDate, offsetID, offsetTopic int) {
	offsetTopic = last.ID
	offsetID = last.TopMessage
	offsetDate = last.Date
	if !orderByCreateDate {
		for _, message := range messages {
			if messageID(message) == last.TopMessage && (last.Peer == nil || messagePeer(message) == nil || samePeer(messagePeer(message), last.Peer)) {
				if date := messageDate(message); date != 0 {
					offsetDate = date
				}
				break
			}
		}
	}
	return offsetDate, offsetID, offsetTopic
}

func messageID(message tg.MessageClass) int {
	switch message := message.(type) {
	case *tg.Message:
		return message.ID
	case *tg.MessageService:
		return message.ID
	default:
		return 0
	}
}

func messageDate(message tg.MessageClass) int {
	switch message := message.(type) {
	case *tg.Message:
		return message.Date
	case *tg.MessageService:
		return message.Date
	default:
		return 0
	}
}

func messagePeer(message tg.MessageClass) tg.PeerClass {
	switch message := message.(type) {
	case *tg.Message:
		return message.PeerID
	case *tg.MessageService:
		return message.PeerID
	default:
		return nil
	}
}

func samePeer(a, b tg.PeerClass) bool {
	switch left := a.(type) {
	case *tg.PeerUser:
		right, ok := b.(*tg.PeerUser)
		return ok && left.UserID == right.UserID
	case *tg.PeerChat:
		right, ok := b.(*tg.PeerChat)
		return ok && left.ChatID == right.ChatID
	case *tg.PeerChannel:
		right, ok := b.(*tg.PeerChannel)
		return ok && left.ChannelID == right.ChannelID
	default:
		return false
	}
}

func (r *rpc) ListFolders(ctx context.Context) ([]Folder, error) {
	response, err := r.client.MessagesGetDialogFilters(ctx)
	if err != nil {
		return nil, err
	}
	folders := make([]Folder, 0, len(response.Filters))
	for _, filter := range response.Filters {
		switch filter := filter.(type) {
		case *tg.DialogFilter:
			folders = append(folders, Folder{ID: filter.ID, Title: filter.Title.Text})
		case *tg.DialogFilterChatlist:
			folders = append(folders, Folder{ID: filter.ID, Title: filter.Title.Text, Shared: true})
		case *tg.DialogFilterDefault:
			// The default All chats entry is not a user folder.
		}
	}
	return folders, nil
}

func (r *rpc) AddForumToFolder(ctx context.Context, selected Folder, forum Forum) (Folder, error) {
	response, err := r.client.MessagesGetDialogFilters(ctx)
	if err != nil {
		return Folder{}, err
	}
	peer := &tg.InputPeerChannel{ChannelID: forum.ID, AccessHash: forum.AccessHash}
	filters := response.Filters
	var found tg.DialogFilterClass
	if selected.ID > 0 {
		for _, filter := range filters {
			if folderID(filter) == selected.ID {
				found = filter
				break
			}
		}
	}
	if found == nil && strings.TrimSpace(selected.Title) != "" {
		for _, filter := range filters {
			if strings.EqualFold(folderTitle(filter), selected.Title) {
				found = filter
				break
			}
		}
	}
	if found == nil {
		return r.createFolderWithForum(ctx, filters, selected.Title, peer)
	}

	updated, count, changed, err := appendForumPeer(found, peer)
	if err != nil {
		return Folder{}, err
	}
	resolved := Folder{ID: folderID(found), Title: folderTitle(found), Shared: isSharedFolder(found)}
	if !changed {
		return resolved, nil
	}
	capacity := 100
	if r.premium {
		capacity = 200
	}
	if count > capacity {
		return Folder{}, ErrFolderFull
	}
	request := &tg.MessagesUpdateDialogFilterRequest{ID: resolved.ID}
	request.SetFilter(updated)
	updatedOK, err := r.client.MessagesUpdateDialogFilter(ctx, request)
	if err != nil {
		return Folder{}, mapFolderError(err)
	}
	if !updatedOK {
		return Folder{}, errors.New("Telegram did not update the selected folder")
	}
	return resolved, nil
}

func (r *rpc) createFolderWithForum(ctx context.Context, filters []tg.DialogFilterClass, title string, peer tg.InputPeerClass) (Folder, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Folder{}, errors.New("folder title is required")
	}
	if utf8.RuneCountInString(title) > 12 {
		return Folder{}, errors.New("Telegram folder titles can be at most 12 characters")
	}
	id := 2
	used := make(map[int]struct{}, len(filters))
	for _, filter := range filters {
		if current := folderID(filter); current > 0 {
			used[current] = struct{}{}
		}
	}
	for {
		if _, exists := used[id]; !exists {
			break
		}
		id++
	}
	filter := &tg.DialogFilter{
		ID: id, Title: tg.TextWithEntities{Text: title},
		IncludePeers: []tg.InputPeerClass{peer},
	}
	request := &tg.MessagesUpdateDialogFilterRequest{ID: id}
	request.SetFilter(filter)
	updatedOK, err := r.client.MessagesUpdateDialogFilter(ctx, request)
	if err != nil {
		return Folder{}, mapFolderError(err)
	}
	if !updatedOK {
		return Folder{}, errors.New("Telegram did not create the new folder")
	}
	return Folder{ID: id, Title: title}, nil
}

func appendForumPeer(filter tg.DialogFilterClass, peer *tg.InputPeerChannel) (tg.DialogFilterClass, int, bool, error) {
	switch filter := filter.(type) {
	case *tg.DialogFilter:
		copy := *filter
		copy.PinnedPeers = append([]tg.InputPeerClass(nil), filter.PinnedPeers...)
		copy.IncludePeers = append([]tg.InputPeerClass(nil), filter.IncludePeers...)
		if hasChannel(copy.IncludePeers, peer) {
			return &copy, countDistinctPeers(copy.PinnedPeers, copy.IncludePeers), false, nil
		}
		copy.IncludePeers = append(copy.IncludePeers, peer)
		return &copy, countDistinctPeers(copy.PinnedPeers, copy.IncludePeers), true, nil
	case *tg.DialogFilterChatlist:
		copy := *filter
		copy.PinnedPeers = append([]tg.InputPeerClass(nil), filter.PinnedPeers...)
		copy.IncludePeers = append([]tg.InputPeerClass(nil), filter.IncludePeers...)
		if hasChannel(copy.IncludePeers, peer) {
			return &copy, countDistinctPeers(copy.PinnedPeers, copy.IncludePeers), false, nil
		}
		copy.IncludePeers = append(copy.IncludePeers, peer)
		return &copy, countDistinctPeers(copy.PinnedPeers, copy.IncludePeers), true, nil
	default:
		return nil, 0, false, fmt.Errorf("unsupported Telegram folder type %T", filter)
	}
}

func countDistinctPeers(pinned, included []tg.InputPeerClass) int {
	seen := make(map[string]struct{}, len(pinned)+len(included))
	count := 0
	for _, list := range [][]tg.InputPeerClass{pinned, included} {
		for _, peer := range list {
			key := inputPeerKey(peer)
			if key == "" {
				count++
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			count++
		}
	}
	return count
}

func inputPeerKey(peer tg.InputPeerClass) string {
	switch p := peer.(type) {
	case *tg.InputPeerUser:
		return fmt.Sprintf("user:%d", p.UserID)
	case *tg.InputPeerUserFromMessage:
		return fmt.Sprintf("user:%d", p.UserID)
	case *tg.InputPeerChat:
		return fmt.Sprintf("chat:%d", p.ChatID)
	case *tg.InputPeerChannel:
		return fmt.Sprintf("channel:%d", p.ChannelID)
	case *tg.InputPeerChannelFromMessage:
		return fmt.Sprintf("channel:%d", p.ChannelID)
	case *tg.InputPeerSelf:
		return "self"
	default:
		return ""
	}
}

func hasChannel(peers []tg.InputPeerClass, wanted *tg.InputPeerChannel) bool {
	for _, peer := range peers {
		switch channel := peer.(type) {
		case *tg.InputPeerChannel:
			if channel.ChannelID == wanted.ChannelID {
				return true
			}
		case *tg.InputPeerChannelFromMessage:
			if channel.ChannelID == wanted.ChannelID {
				return true
			}
		}
	}
	return false
}

func folderID(filter tg.DialogFilterClass) int {
	switch filter := filter.(type) {
	case *tg.DialogFilter:
		return filter.ID
	case *tg.DialogFilterChatlist:
		return filter.ID
	default:
		return 0
	}
}

func folderTitle(filter tg.DialogFilterClass) string {
	switch filter := filter.(type) {
	case *tg.DialogFilter:
		return filter.Title.Text
	case *tg.DialogFilterChatlist:
		return filter.Title.Text
	default:
		return ""
	}
}

func isSharedFolder(filter tg.DialogFilterClass) bool {
	_, ok := filter.(*tg.DialogFilterChatlist)
	return ok
}

func mapFolderError(err error) error {
	if rpcErr, ok := tgerr.As(err); ok {
		switch rpcErr.Type {
		case "FILTERS_TOO_MUCH", "CHATLISTS_TOO_MUCH", "FOLDER_TOO_MUCH":
			return fmt.Errorf("%w: %v", ErrFolderLimit, err)
		}
	}
	message := strings.ToUpper(err.Error())
	if strings.Contains(message, "FILTERS_TOO_MUCH") || strings.Contains(message, "CHATLISTS_TOO_MUCH") || strings.Contains(message, "FOLDER_TOO_MUCH") {
		return fmt.Errorf("%w: %v", ErrFolderLimit, err)
	}
	return err
}

func (r *rpc) ResolveBot(ctx context.Context, username string) (Bot, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if username == "" {
		return Bot{}, errors.New("bot username is required")
	}
	resolved, err := r.client.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return Bot{}, err
	}
	for _, item := range resolved.Users {
		user, ok := item.(*tg.User)
		if !ok || !user.Bot {
			continue
		}
		if user.AccessHash == 0 {
			return Bot{}, fmt.Errorf("Telegram did not return an access hash for @%s", username)
		}
		return Bot{ID: user.ID, Username: user.Username, AccessHash: user.AccessHash, NoChats: user.BotNochats}, nil
	}
	return Bot{}, fmt.Errorf("@%s was not resolved as a bot; check the username", username)
}

func (r *rpc) FindBotByID(ctx context.Context, id int64) (Bot, bool, error) {
	const pageSize = 100
	var offsetDate, offsetID int
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	seenOffsets := make(map[string]struct{})
	for page := 0; page < 100; page++ {
		response, err := r.client.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate, OffsetID: offsetID, OffsetPeer: offsetPeer,
			Limit: pageSize, Hash: 0,
		})
		if err != nil {
			return Bot{}, false, err
		}
		dialogs, users, messages, count, sliced, err := dialogContents(response)
		if err != nil {
			return Bot{}, false, err
		}
		for _, item := range users {
			user, ok := item.(*tg.User)
			if !ok || user.ID != id {
				continue
			}
			if !user.Bot {
				return Bot{}, false, fmt.Errorf("Telegram user ID %d is not a bot; use its username", id)
			}
			if user.AccessHash == 0 {
				return Bot{}, false, fmt.Errorf("Telegram did not return an access hash for bot ID %d; use its username", id)
			}
			return Bot{ID: user.ID, Username: user.Username, AccessHash: user.AccessHash, NoChats: user.BotNochats}, true, nil
		}
		if len(dialogs) == 0 || !sliced || len(dialogs) < pageSize || (count > 0 && pageSize*(page+1) >= count) {
			return Bot{}, false, nil
		}
		nextDate, nextID, nextPeer, ok := nextDialogOffset(dialogs, users, responseChats(response), messages)
		if !ok {
			return Bot{}, false, nil
		}
		offsetDate = nextDate
		offsetID = nextID
		offsetPeer = nextPeer
		key := fmt.Sprintf("%s:%d:%d", inputPeerKey(offsetPeer), offsetID, offsetDate)
		if _, exists := seenOffsets[key]; exists {
			return Bot{}, false, nil
		}
		seenOffsets[key] = struct{}{}
	}
	return Bot{}, false, nil
}

func nextDialogOffset(dialogs []tg.DialogClass, users []tg.UserClass, chats []tg.ChatClass, messages []tg.MessageClass) (offsetDate, offsetID int, offsetPeer tg.InputPeerClass, ok bool) {
	var targetPeer tg.PeerClass
	var topMessage int
	for i := len(dialogs) - 1; i >= 0; i-- {
		switch d := dialogs[i].(type) {
		case *tg.Dialog:
			targetPeer = d.Peer
			topMessage = d.TopMessage
		case *tg.DialogFolder:
			targetPeer = d.Peer
			topMessage = d.TopMessage
		default:
			continue
		}
		if peer := inputPeerFor(targetPeer, users, chats); peer != nil {
			offsetPeer = peer
			offsetID = topMessage
			break
		}
		targetPeer = nil
	}
	if offsetPeer == nil {
		return 0, 0, nil, false
	}
	for _, message := range messages {
		if messageID(message) == topMessage && samePeer(messagePeer(message), targetPeer) {
			offsetDate = messageDate(message)
			break
		}
	}
	return offsetDate, offsetID, offsetPeer, true
}

func dialogContents(response tg.MessagesDialogsClass) ([]tg.DialogClass, []tg.UserClass, []tg.MessageClass, int, bool, error) {
	switch response := response.(type) {
	case *tg.MessagesDialogs:
		return response.Dialogs, response.Users, response.Messages, len(response.Dialogs), false, nil
	case *tg.MessagesDialogsSlice:
		return response.Dialogs, response.Users, response.Messages, response.Count, true, nil
	default:
		return nil, nil, nil, 0, false, fmt.Errorf("unexpected Telegram dialogs response %T", response)
	}
}

func responseChats(response tg.MessagesDialogsClass) []tg.ChatClass {
	switch response := response.(type) {
	case *tg.MessagesDialogs:
		return response.Chats
	case *tg.MessagesDialogsSlice:
		return response.Chats
	default:
		return nil
	}
}

func inputPeerFor(peer tg.PeerClass, users []tg.UserClass, chats []tg.ChatClass) tg.InputPeerClass {
	switch peer := peer.(type) {
	case *tg.PeerUser:
		for _, item := range users {
			if user, ok := item.(*tg.User); ok && user.ID == peer.UserID {
				return &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}
			}
		}
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: peer.ChatID}
	case *tg.PeerChannel:
		for _, item := range chats {
			if channel, ok := item.(*tg.Channel); ok && channel.ID == peer.ChannelID {
				return &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}
			}
		}
	}
	return nil
}

func (r *rpc) InviteBot(ctx context.Context, forum Forum, bot Bot) error {
	response, err := r.client.ChannelsInviteToChannel(ctx, &tg.ChannelsInviteToChannelRequest{
		Channel: &tg.InputChannel{ChannelID: forum.ID, AccessHash: forum.AccessHash},
		Users:   []tg.InputUserClass{&tg.InputUser{UserID: bot.ID, AccessHash: bot.AccessHash}},
	})
	if err != nil {
		if rpcErr, ok := tgerr.As(err); ok {
			switch rpcErr.Type {
			case "BOT_GROUPS_BLOCKED":
				return ErrBotNoChats
			case "USER_ALREADY_PARTICIPANT":
				return nil
			}
		}
		return err
	}
	if len(response.MissingInvitees) != 0 {
		return fmt.Errorf("Telegram did not invite bot %s (%s)", botDisplayName(bot), formatMissingInvitees(response.MissingInvitees))
	}
	return nil
}

func botDisplayName(bot Bot) string {
	if bot.Username != "" {
		return "@" + bot.Username
	}
	return fmt.Sprintf("ID %d", bot.ID)
}

func formatMissingInvitees(items []tg.MissingInvitee) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		reason := "privacy settings prevent direct invites"
		if item.PremiumWouldAllowInvite {
			reason = "Telegram Premium is required to invite this user"
		} else if item.PremiumRequiredForPm {
			reason = "privacy settings block direct invites and Telegram Premium is required to send an invite link"
		}
		parts = append(parts, fmt.Sprintf("user %d: %s", item.UserID, reason))
	}
	return strings.Join(parts, "; ")
}

func (r *rpc) PromoteBot(ctx context.Context, forum Forum, bot Bot, rights string) error {
	adminRights := botAdminRights(rights)
	_, err := r.client.ChannelsEditAdmin(ctx, &tg.ChannelsEditAdminRequest{
		Channel:     &tg.InputChannel{ChannelID: forum.ID, AccessHash: forum.AccessHash},
		UserID:      &tg.InputUser{UserID: bot.ID, AccessHash: bot.AccessHash},
		AdminRights: adminRights,
	})
	return err
}

func botAdminRights(mode string) tg.ChatAdminRights {
	rights := tg.ChatAdminRights{}
	if strings.EqualFold(mode, "minimal") {
		rights.SetManageTopics(true)
		rights.SetPinMessages(true)
		return rights
	}
	// Rights that apply to supergroups. Channel-only posting and story rights
	// are intentionally omitted, and anonymous administration stays disabled.
	rights.SetChangeInfo(true)
	rights.SetDeleteMessages(true)
	rights.SetBanUsers(true)
	rights.SetInviteUsers(true)
	rights.SetPinMessages(true)
	rights.SetAddAdmins(true)
	rights.SetManageCall(true)
	rights.SetOther(true)
	rights.SetManageTopics(true)
	rights.SetManageRanks(true)
	rights.SetManageWelcomeMessages(true)
	rights.SetManageLinkedPeers(true)
	return rights
}
