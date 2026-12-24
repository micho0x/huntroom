package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/micho0x/huntroom/internal/cli"
	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/ui"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	s, err := store.New()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	app := cli.New(s, ui.New(os.Stdin, os.Stdout), os.Stdout, os.Stderr)
	return app.Execute(ctx, rewriteArgs(os.Args[1:]))
}

func rewriteArgs(args []string) []string {
	if len(args) == 0 {
		return args
	}
	result := append([]string(nil), args...)
	switch result[0] {
	case "-ct":
		result[0] = "topics"
	case "-help":
		result[0] = "--help"
	}
	return result
}
