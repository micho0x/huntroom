package store

import "time"

const CurrentSchemaVersion = 1

// Config contains the local setup choices and Telegram API credentials.
type Config struct {
	SchemaVersion int          `json:"schema_version"`
	SetupComplete bool         `json:"setup_complete"`
	APIID         int          `json:"api_id"`
	APIHash       string       `json:"api_hash"`
	Bot           *BotConfig   `json:"bot"`
	BotRights     string       `json:"bot_rights"`
	Folder        FolderConfig `json:"folder"`
	DefaultTopics []string     `json:"default_topics"`
}

type BotConfig struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	AccessHash int64  `json:"access_hash"`
}

type FolderConfig struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type RoomRecord struct {
	Name          string         `json:"name"`
	ChannelID     int64          `json:"channel_id"`
	AccessHash    int64          `json:"access_hash"`
	ChatID        int64          `json:"chat_id"`
	Folder        *FolderConfig  `json:"folder,omitempty"`
	Bot           *BotConfig     `json:"bot,omitempty"`
	BotRights     string         `json:"bot_rights,omitempty"`
	TopicSnapshot []string       `json:"topic_snapshot"`
	Topics        map[string]int `json:"topics"`
	Steps         RoomSteps      `json:"completed_steps"`
	Status        string         `json:"status"`
	CreatedAt     time.Time      `json:"created_at"`
}

type RoomSteps struct {
	Forum      bool `json:"forum"`
	Folder     bool `json:"folder"`
	BotInvited bool `json:"bot_invited"`
	Bot        bool `json:"bot"`
}

type Rooms map[string]RoomRecord

func DefaultConfig() Config {
	return Config{
		SchemaVersion: CurrentSchemaVersion,
		BotRights:     "full",
		DefaultTopics: []string{"Leads", "Alerts", "Notes", "Findings", "Recon", "Scope&Policy"},
	}
}
