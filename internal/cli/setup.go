package cli

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
)

var apiHashPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

func ValidateAPIID(value string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || id <= 0 {
		return 0, errors.New("API ID must be a positive integer")
	}
	return id, nil
}

func ValidateAPIHash(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !apiHashPattern.MatchString(value) {
		return "", errors.New("API hash must be exactly 32 hexadecimal characters")
	}
	return value, nil
}

func (a *App) setupWizard(ctx context.Context) error {
	if a.UI == nil || !a.UI.IsTerminal() {
		return ui.ErrNeedsTerminal
	}
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}

	a.UI.Println("Get your api_id and api_hash at https://my.telegram.org/apps")
	for {
		current := ""
		if cfg.APIID > 0 {
			current = strconv.Itoa(cfg.APIID)
		}
		answer, err := a.UI.AskDefault("Telegram API ID", current)
		if err != nil {
			return err
		}
		cfg.APIID, err = ValidateAPIID(answer)
		if err != nil {
			a.UI.Println(err)
			continue
		}
		break
	}
	for {
		answer, err := a.UI.AskSecretDefault("Telegram API hash", cfg.APIHash != "")
		if err != nil {
			return err
		}
		if answer == "" && cfg.APIHash != "" {
			break
		}
		cfg.APIHash, err = ValidateAPIHash(answer)
		if err != nil {
			a.UI.Println(err)
			continue
		}
		break
	}
	if cfg.BotRights == "" {
		cfg.BotRights = "full"
	}

	err = a.runner(cfg).Run(ctx, true, setupPrompter{ui: a.UI}, func(runCtx context.Context, api telegram.API) error {
		a.UI.SetContext(runCtx)
		defer a.UI.SetContext(ctx)
		bot, err := a.chooseBot(runCtx, api, cfg.Bot)
		if err != nil {
			return err
		}
		cfg.Bot = bot

		folders, err := api.ListFolders(runCtx)
		if err != nil {
			return err
		}
		selectedFolder, err := a.UI.SelectFolder(folders, telegram.Folder{ID: cfg.Folder.ID, Title: cfg.Folder.Title})
		if err != nil {
			return err
		}
		cfg.Folder = store.FolderConfig{ID: selectedFolder.ID, Title: selectedFolder.Title}

		currentTopics := cfg.DefaultTopics
		if len(currentTopics) == 0 {
			currentTopics = ui.DefaultTopics
		}
		a.UI.Println("Default topics:")
		for i, topic := range currentTopics {
			a.UI.Printf("%d. %s\n", i+1, topic)
		}
		useCurrent, err := a.askUseTopics()
		if err != nil {
			return err
		}
		if useCurrent {
			cfg.DefaultTopics, err = ui.ValidateTopicList(currentTopics)
			if err != nil {
				return err
			}
		} else {
			custom, err := a.UI.ReadCustomTopics()
			if err != nil {
				return err
			}
			cfg.DefaultTopics, err = a.UI.EditTopics(custom)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	cfg.SetupComplete = true
	if err := a.Store.SaveConfig(cfg); err != nil {
		return err
	}
	a.UI.Println("Setup complete.")
	if cfg.Folder.ID == 0 {
		a.UI.Printf("Folder: %s (will be created with the first room)\n", cfg.Folder.Title)
	} else {
		a.UI.Printf("Folder: %s\n", cfg.Folder.Title)
	}
	if cfg.Bot == nil {
		a.UI.Println("Bot: not configured")
	} else if cfg.Bot.Username != "" {
		a.UI.Printf("Bot: @%s\n", cfg.Bot.Username)
	} else {
		a.UI.Printf("Bot: ID %d\n", cfg.Bot.ID)
	}
	a.UI.Println("Topics:")
	for i, topic := range cfg.DefaultTopics {
		a.UI.Printf("%d. %s\n", i+1, topic)
	}
	a.UI.Println("Example: huntroom new acme")
	return nil
}

func (a *App) chooseBot(ctx context.Context, api telegram.API, current *store.BotConfig) (*store.BotConfig, error) {
	defaultInput := ""
	if current != nil {
		if current.Username != "" {
			defaultInput = "@" + current.Username
		} else {
			defaultInput = strconv.FormatInt(current.ID, 10)
		}
	}
	for {
		label := "Bot @username or numeric ID (Enter to skip)"
		if current != nil {
			label = "Bot @username or numeric ID (Enter keeps current; type skip to clear)"
		}
		input, err := a.UI.AskDefault(label, defaultInput)
		if err != nil {
			return nil, err
		}
		input = strings.TrimSpace(input)
		if strings.EqualFold(input, "skip") {
			return nil, nil
		}
		if input == "" {
			return nil, nil
		}
		if current != nil && strings.EqualFold(input, defaultInput) {
			return current, nil
		}

		if id, parseErr := strconv.ParseInt(input, 10, 64); parseErr == nil {
			bot, found, err := api.FindBotByID(ctx, id)
			if err != nil {
				a.UI.Println(err)
				continue
			}
			if !found {
				a.UI.Println("That ID was not found among your Telegram dialogs; an ID alone is not enough. Enter the bot username.")
				input, err = a.UI.Ask("Bot username (for example @mybot): ")
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(input) == "" {
					continue
				}
				bot, err = api.ResolveBot(ctx, input)
				if err != nil {
					a.UI.Println(err)
					continue
				}
			}
			if bot.NoChats {
				a.UI.Println("This bot cannot be added to groups until group access is enabled in @BotFather with /setjoingroups.")
				retry, err := a.UI.AskYesNo("Retry bot selection?", false)
				if err != nil {
					return nil, err
				}
				if retry {
					continue
				}
				return nil, nil
			}
			return botConfig(bot), nil
		}

		bot, err := api.ResolveBot(ctx, input)
		if err != nil {
			a.UI.Println(err)
			continue
		}
		if bot.NoChats {
			a.UI.Println("This bot cannot be added to groups until group access is enabled in @BotFather with /setjoingroups.")
			retry, err := a.UI.AskYesNo("Retry bot selection?", false)
			if err != nil {
				return nil, err
			}
			if retry {
				continue
			}
			return nil, nil
		}
		return botConfig(bot), nil
	}
}

func botConfig(bot telegram.Bot) *store.BotConfig {
	return &store.BotConfig{ID: bot.ID, Username: bot.Username, AccessHash: bot.AccessHash}
}

type setupPrompter struct {
	ui *ui.UI
}

func (p setupPrompter) Phone(context.Context) (string, error) {
	for {
		phone, err := p.ui.AskHidden("Phone number in international format (for example +15551234567): ")
		if err != nil {
			return "", err
		}
		trimmed := strings.TrimSpace(phone)
		if validPhone(trimmed) {
			return normalizePhone(trimmed), nil
		}
		p.ui.Println("Enter an international phone number beginning with + and containing at least 7 digits.")
	}
}

func (p setupPrompter) Code(_ context.Context, _ string) (string, error) {
	p.ui.Println("Check your Telegram app for the login code.")
	code, err := p.ui.AskHidden("Login code: ")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(code), nil
}

func (p setupPrompter) Password(context.Context) (string, error) {
	return p.ui.AskHidden("Two-factor password: ")
}

func normalizePhone(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	return "+" + digits.String()
}

func validPhone(phone string) bool {
	if !strings.HasPrefix(phone, "+") {
		return false
	}
	digits := 0
	for _, r := range phone[1:] {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}
		if r == ' ' || r == '-' || r == '(' || r == ')' {
			continue
		}
		return false
	}
	return digits >= 7 && digits <= 15
}

func (a *App) askUseTopics() (bool, error) {
	for {
		answer, err := a.UI.Ask("Use these topics? [y/n]: ")
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "", "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			a.UI.Println("Please answer y or n.")
		}
	}
}
