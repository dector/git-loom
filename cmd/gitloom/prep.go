package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/dector/git-loom/internal/gitbackend"
)

const prepCommitUsage = "gitloom prep commit -m <message> [--force]"

func runCommand(args []string) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Println("Usage:\n  gitloom\n  gitloom prep <command>\n  " + prepCommitUsage)
		return nil
	}
	if len(args) > 0 && args[0] == "prep" && (len(args) == 1 || (len(args) == 2 && (args[1] == "--help" || args[1] == "-h"))) {
		fmt.Println("Usage: gitloom prep <command>\n\nCommands:\n  commit    Save a commit message draft\n\nExample:\n  gitloom prep commit -m 'message'")
		return nil
	}
	if len(args) < 2 || args[0] != "prep" || args[1] != "commit" {
		return fmt.Errorf("unknown command %q; see gitloom --help", strings.Join(args, " "))
	}
	flags := flag.NewFlagSet("gitloom prep commit", flag.ContinueOnError)
	message := flags.String("m", "", "commit message to save as a draft")
	force := flags.Bool("force", false, "replace an existing draft")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage:", prepCommitUsage)
		flags.PrintDefaults()
	}
	if len(args) == 2 {
		flags.Usage()
		return nil
	}
	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments; usage: %s", prepCommitUsage)
	}
	subject := *message
	if end := strings.IndexAny(subject, "\r\n"); end >= 0 {
		subject = subject[:end]
	}
	if strings.TrimSpace(subject) == "" {
		return fmt.Errorf("-m requires a commit subject on the first line; usage: %s", prepCommitUsage)
	}
	directory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	return gitbackend.PrepareCommitDraft(directory, *message, *force)
}
