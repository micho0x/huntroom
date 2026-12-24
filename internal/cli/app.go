package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/gotd/td/tgerr"
	"github.com/micho0x/huntroom/internal/room"
	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
	"github.com/spf13/cobra"
)

type RunnerFactory func(apiID int, apiHash, sessionPath string) telegram.Runner

type App struct {
	Store         *store.Store
	UI            *ui.UI
	Out           io.Writer
	ErrOut        io.Writer
	RunnerFactory RunnerFactory
}

func New(s *store.Store, userUI *ui.UI, out, errOut io.Writer) *App {
	return &App{
		Store: s, UI: userUI, Out: out, ErrOut: errOut,
		RunnerFactory: func(apiID int, apiHash, sessionPath string) telegram.Runner {
			return telegram.NewClient(apiID, apiHash, sessionPath)
		},
	}
}

func (a *App) Execute(ctx context.Context, args []string) int {
	if a.UI != nil {
		a.UI.SetContext(ctx)
	}
	if err := a.Store.Lock(); err != nil {
		_, _ = fmt.Fprintln(a.ErrOut, friendlyError(err))
		return 1
	}
	defer func() { _ = a.Store.Unlock() }()

	root := a.command()
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		if commandExitCode(err) == 0 {
			return 0
		}
		_, _ = fmt.Fprintln(a.ErrOut, friendlyError(err))
		return commandExitCode(err)
	}
	return 0
}

func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var pending *room.PendingError
	if errors.As(err, &pending) {
		return 2
	}
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return 0
	}
	return 1
}

func (a *App) command() *cobra.Command {
	root := &cobra.Command{
		Use:           "huntroom",
		Short:         "Create and organize private Telegram research forums",
		Long:          "HuntRoom creates private Telegram forum groups for authorized security research and records topic IDs for your own tooling.",
		Example:       "  huntroom setup\n  huntroom new acme\n  huntroom -ct\n  huntroom list --json\n  huntroom resume",
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          a.runMenu,
	}
	root.SetOut(a.Out)
	root.SetErr(a.ErrOut)
	root.AddCommand(a.setupCommand(), a.newCommand(), a.topicsCommand(), a.folderCommand(), a.listCommand(), a.resumeCommand(), a.logoutCommand())
	return root
}

func (a *App) setupCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Configure Telegram, folders, bot, and default topics",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.setupWizard(cmd.Context())
		},
	}
}

func (a *App) newCommand() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "new [name]",
		Short: "Create a private forum room for a target",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			return a.newRoom(cmd.Context(), name, force)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Create a new group and replace an existing room record")
	return cmd
}

func (a *App) topicsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "topics",
		Short: "Edit default topics for future rooms (alias: -ct)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.editDefaultTopics(cmd.Context())
		},
	}
}

func (a *App) folderCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "folder",
		Short: "Change the folder used for future rooms",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.changeFolder(cmd.Context())
		},
	}
}

func (a *App) listCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recorded rooms (works offline)",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return a.listRooms(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Write the machine-readable room map to stdout")
	return cmd
}

func (a *App) resumeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "resume [name]",
		Short: "Finish one or all incomplete rooms",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			return a.resumeRooms(cmd.Context(), name)
		},
	}
}

func (a *App) logoutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Log out the Telegram session and remove its local file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.logout(cmd.Context())
		},
	}
}

func (a *App) runMenu(cmd *cobra.Command, _ []string) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.SetupComplete {
		return a.setupWizard(cmd.Context())
	}
	for {
		a.UI.Println("HuntRoom")
		a.UI.Println("1. New room")
		a.UI.Println("2. Edit topics")
		a.UI.Println("3. Change folder")
		a.UI.Println("4. List rooms")
		a.UI.Println("5. Help")
		a.UI.Println("6. Exit")
		choice, err := a.UI.ChooseNumber("Choose [1-6]: ", 1, 6)
		if err != nil {
			return err
		}
		switch choice {
		case 1:
			if err := a.newRoom(cmd.Context(), "", false); err != nil {
				return err
			}
		case 2:
			if err := a.editDefaultTopics(cmd.Context()); err != nil {
				return err
			}
		case 3:
			if err := a.changeFolder(cmd.Context()); err != nil {
				return err
			}
		case 4:
			if err := a.listRooms(false); err != nil {
				return err
			}
		case 5:
			if err := cmd.Help(); err != nil {
				return err
			}
		case 6:
			return nil
		}
	}
}

func (a *App) runner(cfg store.Config) telegram.Runner {
	return a.RunnerFactory(cfg.APIID, cfg.APIHash, a.Store.SessionPath())
}

func (a *App) newRoom(ctx context.Context, name string, force bool) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.SetupComplete {
		if err := a.setupWizard(ctx); err != nil {
			return err
		}
		cfg, err = a.Store.LoadConfig()
		if err != nil {
			return err
		}
	}
	if name == "" {
		for {
			name, err = a.UI.Ask("Room name: ")
			if err != nil {
				return err
			}
			if _, err = ui.ValidateRoomName(name); err == nil {
				break
			}
			a.UI.Println(err)
		}
	}
	manager := room.Manager{Store: a.Store, Runner: a.runner(cfg), UI: a.UI}
	record, err := manager.Create(ctx, cfg, name, force)
	if errors.Is(err, room.ErrCancelled) {
		a.UI.Println("Cancelled.")
		return nil
	}
	if err != nil {
		return err
	}
	a.printRoom(record, cfg)
	return nil
}

func (a *App) resumeRooms(ctx context.Context, name string) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.SetupComplete {
		return errors.New("setup is incomplete; run `huntroom setup` first")
	}
	manager := room.Manager{Store: a.Store, Runner: a.runner(cfg), UI: a.UI}
	if name != "" {
		record, err := manager.Resume(ctx, cfg, name)
		if err != nil {
			return err
		}
		if updated, loadErr := a.Store.LoadConfig(); loadErr == nil {
			cfg = updated
		}
		a.printRoom(record, cfg)
		return nil
	}
	records, err := manager.ResumeAll(ctx, cfg)
	if updated, loadErr := a.Store.LoadConfig(); loadErr == nil {
		cfg = updated
	}
	for _, record := range records {
		if record.Status == room.StatusComplete {
			a.printRoom(record, cfg)
		}
	}
	if len(records) == 0 && err == nil {
		a.UI.Println("No incomplete rooms.")
	}
	return err
}

func (a *App) printRoom(record store.RoomRecord, cfg store.Config) {
	a.UI.Printf("Room: %s\n", record.Name)
	a.UI.Printf("Channel ID: %d\n", record.ChannelID)
	a.UI.Printf("Bot API chat ID: %d\n", record.ChatID)
	a.UI.Println("Topics:")
	for _, title := range record.TopicSnapshot {
		a.UI.Printf("  %s: %d\n", title, record.Topics[title])
	}
	folderTitle := cfg.Folder.Title
	if record.Folder != nil {
		folderTitle = record.Folder.Title
	}
	if record.Steps.Folder {
		a.UI.Printf("Folder: %s\n", folderTitle)
	} else {
		a.UI.Printf("Folder: %s (pending)\n", folderTitle)
	}
	targetBot := record.Bot
	if targetBot == nil && record.Folder == nil {
		targetBot = cfg.Bot
	}
	if targetBot == nil {
		a.UI.Println("Bot: not configured")
	} else {
		label := formatBotLabel(targetBot)
		if record.Steps.Bot {
			a.UI.Printf("Bot: %s (administrator)\n", label)
		} else {
			a.UI.Printf("Bot: %s (pending)\n", label)
		}
	}
	if record.Status == room.StatusComplete {
		a.UI.Println("Status: complete")
	} else {
		a.UI.Println("Status: incomplete")
	}
}

func formatBotLabel(bot *store.BotConfig) string {
	if bot.Username != "" {
		return "@" + bot.Username
	}
	return fmt.Sprintf("ID %d", bot.ID)
}

func (a *App) listRooms(asJSON bool) error {
	rooms, err := a.Store.LoadRooms()
	if err != nil {
		return err
	}
	if asJSON {
		result := make(map[string]listEntry, len(rooms))
		for key, record := range rooms {
			name := record.Name
			if name == "" {
				name = key
			}
			topics := record.Topics
			if topics == nil {
				topics = map[string]int{}
			}
			result[name] = listEntry{ChatID: record.ChatID, Status: record.Status, Topics: topics}
		}
		return json.NewEncoder(a.Out).Encode(result)
	}
	keys := make([]string, 0, len(rooms))
	for key := range rooms {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		a.UI.Println("No rooms recorded.")
		return nil
	}
	for _, key := range keys {
		record := rooms[key]
		a.UI.Printf("%s\tchat_id=%d\tstatus=%s\n", record.Name, record.ChatID, record.Status)
	}
	return nil
}

func (a *App) logout(ctx context.Context) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	var logoutErrors []error
	if cfg.APIID > 0 && cfg.APIHash != "" {
		if err := a.runner(cfg).Logout(ctx); err != nil {
			if errors.Is(err, context.Canceled) {
				a.UI.Println("Logout cancelled; local session file was kept.")
				return err
			}
			logoutErrors = append(logoutErrors, fmt.Errorf("Telegram logout: %w", err))
		}
	}
	if err := os.Remove(a.Store.SessionPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		logoutErrors = append(logoutErrors, fmt.Errorf("remove Telegram session: %w", err))
	}
	if err := errors.Join(logoutErrors...); err != nil {
		return err
	}
	a.UI.Println("Logged out and removed the local Telegram session.")
	return nil
}

func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	var pendingErrors []*room.PendingError
	collectPending(err, &pendingErrors)
	if len(pendingErrors) > 0 {
		messages := make([]string, 0, len(pendingErrors))
		for _, pending := range pendingErrors {
			parts := strings.Join(pending.Pending, ", ")
			if parts == "" {
				parts = "room state"
			}
			message := fmt.Sprintf("room %q was created but is incomplete; pending: %s. Run `%s` to continue", pending.Room.Name, parts, room.FormatResumeCommand(pending.Room.Name))
			if pending.Cause != nil {
				message += ". " + friendlyCause(pending.Cause)
			}
			messages = append(messages, message)
		}
		return strings.Join(messages, "\n")
	}
	return friendlyCause(err)
}

func collectPending(err error, pending *[]*room.PendingError) {
	if err == nil {
		return
	}
	if item, ok := err.(*room.PendingError); ok {
		*pending = append(*pending, item)
		return
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			collectPending(child, pending)
		}
		return
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		collectPending(one.Unwrap(), pending)
	}
}

func friendlyCause(err error) string {
	if err == nil {
		return ""
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		parts := make([]string, 0)
		for _, child := range many.Unwrap() {
			if text := friendlyCause(child); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "; ")
	}
	if msg, matched := translateLeafError(err); matched {
		return msg
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		inner := one.Unwrap()
		if inner != nil {
			innerFriendly := friendlyCause(inner)
			innerText := inner.Error()
			outer := err.Error()
			if innerFriendly == innerText {
				return outer
			}
			if innerText != "" && strings.HasSuffix(outer, innerText) {
				return strings.TrimSuffix(outer, innerText) + innerFriendly
			}
			return outer + ": " + innerFriendly
		}
	}
	return err.Error()
}

func translateLeafError(err error) (string, bool) {
	switch err {
	case ui.ErrNeedsTerminal:
		return "interactive input is required, but stdin is not a terminal", true
	case telegram.ErrNotAuthenticated:
		return "Telegram session is not authorized; run `huntroom setup`", true
	case telegram.ErrBotNoChats:
		return "Telegram bot group access is disabled; enable /setjoingroups in @BotFather, then run `huntroom resume`", true
	case telegram.ErrSessionRevoked:
		return telegram.ErrSessionRevoked.Error(), true
	}
	if rpcErr, ok := err.(*tgerr.Error); ok {
		switch rpcErr.Type {
		case "FRESH_CHANGE_ADMINS_FORBIDDEN":
			return "Telegram recently changed administrator rights; the bot promotion remains pending. Run `huntroom resume` later", true
		case "BOT_GROUPS_BLOCKED":
			return "Telegram bot group access is disabled; enable /setjoingroups in @BotFather", true
		case "USER_RESTRICTED":
			return "Telegram has restricted this account for spam; stop and resolve the restriction before continuing", true
		case "CHANNELS_TOO_MUCH":
			return "this Telegram account has reached its group limit", true
		case "FLOOD_WAIT", "FLOOD_PREMIUM_WAIT":
			return fmt.Sprintf("Telegram requires a flood wait of %d seconds; no pending state was discarded", rpcErr.Argument), true
		case "AUTH_KEY_UNREGISTERED", "SESSION_REVOKED":
			return "the Telegram session is invalid or revoked; run `huntroom setup` again", true
		}
	}
	return "", false
}
