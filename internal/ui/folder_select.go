package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	tg "github.com/micho0x/huntroom/internal/telegram"
)

// SelectFolder lets setup and folder changes share the same selection flow.
// current is used as the default when its ID or title still identifies a folder.
func (u *UI) SelectFolder(folders []tg.Folder, current tg.Folder) (tg.Folder, error) {
	defaultChoice := 0
	if current.ID > 0 {
		for i, folder := range folders {
			if folder.ID == current.ID {
				defaultChoice = i + 1
				break
			}
		}
	}
	if defaultChoice == 0 && current.Title != "" {
		for i, folder := range folders {
			if strings.EqualFold(folder.Title, current.Title) {
				defaultChoice = i + 1
				break
			}
		}
	}
	if len(folders) == 0 {
		return u.newFolder(defaultNewFolderTitle(current, folders), folders)
	}

	u.Println("Where should new rooms go?")
	for i, folder := range folders {
		label := folder.Title
		if folder.Shared {
			label += " (shared)"
		}
		u.Printf("%d. %s\n", i+1, label)
	}
	createChoice := len(folders) + 1
	u.Printf("%d. Create a new folder\n", createChoice)
	if defaultChoice == 0 && current.Title != "" {
		defaultChoice = createChoice
	}
	selected, err := u.chooseNumberDefault(fmt.Sprintf("Choose [1-%d]", createChoice), 1, createChoice, defaultChoice)
	if err != nil {
		return tg.Folder{}, err
	}
	if selected == createChoice {
		return u.newFolder(defaultNewFolderTitle(current, folders), folders)
	}
	return folders[selected-1], nil
}

func (u *UI) chooseNumberDefault(label string, minimum, maximum, defaultValue int) (int, error) {
	for {
		prompt := label
		if defaultValue >= minimum && defaultValue <= maximum {
			prompt += fmt.Sprintf(" [%d]", defaultValue)
		}
		answer, err := u.Ask(prompt + ": ")
		if err != nil {
			return 0, err
		}
		if answer == "" && defaultValue >= minimum && defaultValue <= maximum {
			return defaultValue, nil
		}
		selected, err := parseChoice(answer)
		if err == nil && selected >= minimum && selected <= maximum {
			return selected, nil
		}
		u.Printf("Choose a number from %d to %d.\n", minimum, maximum)
	}
}

func defaultNewFolderTitle(current tg.Folder, folders []tg.Folder) string {
	title := strings.TrimSpace(current.Title)
	if current.ID == 0 && title != "" && utf8.RuneCountInString(title) <= 12 && !hasFolderTitle(folders, title) {
		return title
	}
	return "HuntRoom"
}

func hasFolderTitle(folders []tg.Folder, title string) bool {
	for _, folder := range folders {
		if strings.EqualFold(folder.Title, title) {
			return true
		}
	}
	return false
}

func (u *UI) newFolder(defaultTitle string, folders []tg.Folder) (tg.Folder, error) {
	for {
		title, err := u.AskDefault("Folder name", defaultTitle)
		if err != nil {
			return tg.Folder{}, err
		}
		title = strings.TrimSpace(title)
		if title == "" {
			u.Println("Folder name is required.")
			continue
		}
		if utf8.RuneCountInString(title) > 12 {
			u.Println("Folder titles can be at most 12 characters.")
			defaultTitle = "HuntRoom"
			continue
		}
		var existing *tg.Folder
		for i := range folders {
			if strings.EqualFold(folders[i].Title, title) {
				folder := folders[i]
				existing = &folder
				break
			}
		}
		if existing != nil {
			use, err := u.AskYesNo(fmt.Sprintf("A folder named %q already exists. Use it?", existing.Title), true)
			if err != nil {
				return tg.Folder{}, err
			}
			if use {
				return *existing, nil
			}
			if strings.EqualFold(existing.Title, "HuntRoom") {
				defaultTitle = ""
			} else {
				defaultTitle = "HuntRoom"
			}
			continue
		}
		return tg.Folder{Title: title}, nil
	}
}

func parseChoice(value string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(value))
}
