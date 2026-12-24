package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/term"
)

var ErrNeedsTerminal = errors.New("this action needs interactive input, but stdin is not a terminal")

var DefaultTopics = []string{"Leads", "Alerts", "Notes", "Findings", "Recon", "Scope&Policy"}

type UI struct {
	in           io.Reader
	out          io.Writer
	reader       *bufio.Reader
	isTerminal   bool
	stdinFile    *os.File
	ctx          context.Context
	readPassword func(fd int) ([]byte, error)
	lineMu       sync.Mutex
	pendingLine  chan lineResult
}

func New(in io.Reader, out io.Writer) *UI {
	u := &UI{in: in, out: out, reader: bufio.NewReader(in)}
	if file, ok := in.(*os.File); ok {
		u.stdinFile = file
		u.isTerminal = term.IsTerminal(int(file.Fd()))
	}
	return u
}

func NewForTest(in io.Reader, out io.Writer) *UI {
	u := &UI{in: in, out: out, reader: bufio.NewReader(in), isTerminal: true}
	u.readPassword = func(int) ([]byte, error) {
		line, err := u.readLine()
		if errors.Is(err, io.EOF) {
			if line == "" {
				return nil, io.EOF
			}
			err = nil
		}
		if err != nil {
			return nil, err
		}
		return []byte(strings.TrimRight(line, "\r\n")), nil
	}
	return u
}

func (u *UI) IsTerminal() bool { return u.isTerminal }

func (u *UI) SetContext(ctx context.Context) { u.ctx = ctx }

func (u *UI) Printf(format string, args ...any) {
	_, _ = fmt.Fprintf(u.out, format, args...)
}

func (u *UI) Println(args ...any) {
	_, _ = fmt.Fprintln(u.out, args...)
}

func (u *UI) Ask(prompt string) (string, error) {
	if !u.isTerminal {
		return "", ErrNeedsTerminal
	}
	u.Printf("%s", prompt)
	line, err := u.readLine()
	if errors.Is(err, io.EOF) {
		if line == "" {
			return "", io.EOF
		}
	} else if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (u *UI) AskDefault(label, current string) (string, error) {
	prompt := label
	if current != "" {
		prompt += " [" + current + "]"
	}
	prompt += ": "
	answer, err := u.Ask(prompt)
	if err != nil {
		return "", err
	}
	if answer == "" {
		return current, nil
	}
	return answer, nil
}

func (u *UI) AskYesNo(prompt string, defaultYes bool) (bool, error) {
	for {
		suffix := "[y/N]: "
		if defaultYes {
			suffix = "[Y/n]: "
		}
		answer, err := u.Ask(prompt + " " + suffix)
		if err != nil {
			return false, err
		}
		if answer == "" {
			return defaultYes, nil
		}
		switch strings.ToLower(answer) {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			u.Println("Please answer y or n.")
		}
	}
}

func (u *UI) AskHidden(prompt string) (string, error) {
	return u.askHidden(prompt)
}

// AskSecretDefault accepts an empty hidden value to keep an already-saved
// secret without displaying that secret in the prompt.
func (u *UI) AskSecretDefault(prompt string, hasCurrent bool) (string, error) {
	if hasCurrent {
		prompt += " (Enter keeps current)"
	}
	return u.askHidden(prompt + ": ")
}

func (u *UI) askHidden(prompt string) (string, error) {
	if !u.isTerminal {
		return "", ErrNeedsTerminal
	}
	if u.readPassword != nil {
		if u.ctx != nil && u.ctx.Err() != nil {
			return "", u.ctx.Err()
		}
		u.Printf("%s", prompt)
		value, err := u.readPassword(0)
		u.Println()
		if err != nil {
			return "", err
		}
		return string(value), nil
	}
	if u.stdinFile == nil {
		return "", ErrNeedsTerminal
	}
	if u.ctx != nil && u.ctx.Err() != nil {
		return "", u.ctx.Err()
	}
	u.Printf("%s", prompt)
	fd := int(u.stdinFile.Fd())
	var value []byte
	var err error
	if u.ctx == nil {
		value, err = term.ReadPassword(fd)
	} else {
		oldState, stateErr := term.GetState(fd)
		result := make(chan passwordResult, 1)
		go func() {
			password, readErr := term.ReadPassword(fd)
			result <- passwordResult{value: password, err: readErr}
		}()
		select {
		case <-u.ctx.Done():
			if stateErr == nil {
				_ = term.Restore(fd, oldState)
			}
			u.Println()
			return "", u.ctx.Err()
		case read := <-result:
			value, err = read.value, read.err
		}
	}
	u.Println()
	if err != nil {
		return "", err
	}
	return string(value), nil
}

type passwordResult struct {
	value []byte
	err   error
}

func (u *UI) readLine() (string, error) {
	if u.ctx == nil {
		u.lineMu.Lock()
		ch := u.pendingLine
		if ch == nil {
			line, err := u.reader.ReadString('\n')
			u.lineMu.Unlock()
			return line, err
		}
		u.lineMu.Unlock()
		read := <-ch
		u.lineMu.Lock()
		if u.pendingLine == ch {
			u.pendingLine = nil
		}
		u.lineMu.Unlock()
		return read.line, read.err
	}
	u.lineMu.Lock()
	ch := u.pendingLine
	if ch == nil {
		ch = make(chan lineResult, 1)
		u.pendingLine = ch
		go func(out chan lineResult) {
			line, err := u.reader.ReadString('\n')
			out <- lineResult{line: line, err: err}
		}(ch)
	}
	u.lineMu.Unlock()
	select {
	case <-u.ctx.Done():
		return "", u.ctx.Err()
	case read := <-ch:
		u.lineMu.Lock()
		if u.pendingLine == ch {
			u.pendingLine = nil
		}
		u.lineMu.Unlock()
		return read.line, read.err
	}
}

type lineResult struct {
	line string
	err  error
}

func (u *UI) ChooseNumber(prompt string, minimum, maximum int) (int, error) {
	for {
		answer, err := u.Ask(prompt)
		if err != nil {
			return 0, err
		}
		selected, parseErr := strconv.Atoi(answer)
		if parseErr == nil && selected >= minimum && selected <= maximum {
			return selected, nil
		}
		u.Printf("Choose a number from %d to %d.\n", minimum, maximum)
	}
}

func ValidateRoomName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 128 {
		return "", errors.New("room name must be between 1 and 128 characters")
	}
	return name, nil
}

func ValidateTopicName(name string) (string, error) {
	name = strings.TrimSpace(name)
	length := utf8.RuneCountInString(name)
	if length < 1 || length > 128 {
		return "", errors.New("topic name must be between 1 and 128 characters")
	}
	if strings.EqualFold(name, "General") {
		return "", errors.New("General is reserved for Telegram's built-in topic")
	}
	return name, nil
}

func ValidateTopicList(topics []string) ([]string, error) {
	if len(topics) == 0 {
		return nil, errors.New("at least one topic is required")
	}
	result := make([]string, len(topics))
	seen := make([]string, 0, len(topics))
	for i, topic := range topics {
		valid, err := ValidateTopicName(topic)
		if err != nil {
			return nil, fmt.Errorf("topic %d: %w", i+1, err)
		}
		for _, previous := range seen {
			if strings.EqualFold(previous, valid) {
				return nil, fmt.Errorf("topic %q is duplicated (topic names must be unique, ignoring case)", valid)
			}
		}
		seen = append(seen, valid)
		result[i] = valid
	}
	return result, nil
}
