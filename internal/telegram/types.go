package telegram

import "context"

type Bot struct {
	ID         int64
	Username   string
	AccessHash int64
	NoChats    bool
}

type Folder struct {
	ID     int
	Title  string
	Shared bool
}

type Forum struct {
	ID         int64
	AccessHash int64
}

type Topic struct {
	ID    int
	Title string
}

// API is the narrow Telegram surface used by setup and room management.
type API interface {
	CreateForum(context.Context, string) (Forum, error)
	CreateTopic(context.Context, Forum, string) (int, error)
	ListTopics(context.Context, Forum) ([]Topic, error)
	ListFolders(context.Context) ([]Folder, error)
	AddForumToFolder(context.Context, Folder, Forum) (Folder, error)
	ResolveBot(context.Context, string) (Bot, error)
	FindBotByID(context.Context, int64) (Bot, bool, error)
	InviteBot(context.Context, Forum, Bot) error
	PromoteBot(context.Context, Forum, Bot, string) error
}

type AuthPrompter interface {
	Phone(context.Context) (string, error)
	Code(context.Context, string) (string, error)
	Password(context.Context) (string, error)
}

// Runner opens an authenticated MTProto session and invokes fn inside gotd's
// client lifecycle. authenticate should only be true during setup.
type Runner interface {
	Run(context.Context, bool, AuthPrompter, func(context.Context, API) error) error
	Logout(context.Context) error
}
