package cli

import (
	"context"
	"errors"

	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
)

type listEntry struct {
	ChatID int64          `json:"chat_id"`
	Status string         `json:"status"`
	Topics map[string]int `json:"topics"`
}

func (a *App) editDefaultTopics(ctx context.Context) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.SetupComplete {
		return errors.New("setup is incomplete; run `huntroom setup` first")
	}
	topics, err := a.UI.EditTopics(cfg.DefaultTopics)
	if err != nil {
		return err
	}
	cfg.DefaultTopics = topics
	if err := a.Store.SaveConfig(cfg); err != nil {
		return err
	}
	change, err := a.UI.AskYesNo("Change the folder for new rooms?", false)
	if err != nil {
		return err
	}
	if change {
		return a.selectFolder(ctx, &cfg)
	}
	return nil
}

func (a *App) changeFolder(ctx context.Context) error {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.SetupComplete {
		return errors.New("setup is incomplete; run `huntroom setup` first")
	}
	return a.selectFolder(ctx, &cfg)
}

func (a *App) selectFolder(ctx context.Context, cfg *store.Config) error {
	if a.UI == nil || !a.UI.IsTerminal() {
		return ui.ErrNeedsTerminal
	}
	current := telegram.Folder{ID: cfg.Folder.ID, Title: cfg.Folder.Title}
	var selected telegram.Folder
	err := a.runner(*cfg).Run(ctx, false, nil, func(runCtx context.Context, api telegram.API) error {
		a.UI.SetContext(runCtx)
		defer a.UI.SetContext(ctx)
		folders, err := api.ListFolders(runCtx)
		if err != nil {
			return err
		}
		selected, err = a.UI.SelectFolder(folders, current)
		return err
	})
	if err != nil {
		return err
	}
	cfg.Folder = store.FolderConfig{ID: selected.ID, Title: selected.Title}
	if err := a.Store.SaveConfig(*cfg); err != nil {
		return err
	}
	if cfg.Folder.ID == 0 {
		a.UI.Printf("Folder %q will be created when the first room is added.\n", cfg.Folder.Title)
	} else {
		a.UI.Printf("New rooms will go in %q.\n", cfg.Folder.Title)
	}
	return nil
}
