package ui

import (
	"fmt"
	"strings"
)

func (u *UI) EditTopics(initial []string) ([]string, error) {
	topics, err := ValidateTopicList(initial)
	if err != nil {
		return nil, err
	}
	topics = append([]string(nil), topics...)
	for {
		u.Println("Topics:")
		for i, topic := range topics {
			u.Printf("%d. %s\n", i+1, topic)
		}
		u.Println("[e] Edit  [a] Add  [d] Delete  [c] Confirm")
		choice, err := u.Ask("> ")
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(choice) {
		case "e":
			selected, err := u.ChooseNumber("Topic number: ", 1, len(topics))
			if err != nil {
				return nil, err
			}
			name, err := u.Ask(fmt.Sprintf("New name [%s]: ", topics[selected-1]))
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(name) == "" {
				continue
			}
			name, err = ValidateTopicName(name)
			if err != nil {
				u.Println(err)
				continue
			}
			candidate := append([]string(nil), topics...)
			candidate[selected-1] = name
			if _, err := ValidateTopicList(candidate); err != nil {
				u.Println(err)
				continue
			}
			topics = candidate
		case "a":
			name, err := u.Ask("Topic name (Enter to cancel): ")
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(name) == "" {
				continue
			}
			name, err = ValidateTopicName(name)
			if err != nil {
				u.Println(err)
				continue
			}
			candidate := append(append([]string(nil), topics...), name)
			if _, err := ValidateTopicList(candidate); err != nil {
				u.Println(err)
				continue
			}
			topics = candidate
		case "d":
			if len(topics) == 1 {
				u.Println("At least one topic is required.")
				continue
			}
			selected, err := u.ChooseNumber("Topic number to delete: ", 1, len(topics))
			if err != nil {
				return nil, err
			}
			topics = append(topics[:selected-1], topics[selected:]...)
		case "c":
			return append([]string(nil), topics...), nil
		default:
			u.Println("Choose e, a, d, or c.")
		}
	}
}

func (u *UI) ReadCustomTopics() ([]string, error) {
	var topics []string
	for {
		name, err := u.Ask(fmt.Sprintf("Topic %d name: ", len(topics)+1))
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(name) == "" {
			if len(topics) == 0 {
				u.Println("At least one topic is required.")
				continue
			}
			return topics, nil
		}
		name, err = ValidateTopicName(name)
		if err != nil {
			u.Println(err)
			continue
		}
		candidate := append(append([]string(nil), topics...), name)
		if _, err := ValidateTopicList(candidate); err != nil {
			u.Println(err)
			continue
		}
		topics = candidate
	}
}
