package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

func readRepository() (string, string, error) {
	root, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", fmt.Errorf("find Git repository: %w", err)
	}

	revision, err := gitOutput("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		// A detached HEAD has no symbolic reference. Read the full hash so
		// the displayed abbreviation is exactly six characters.
		revision, err = gitOutput("rev-parse", "--verify", "HEAD")
		if err != nil {
			return "", "", fmt.Errorf("read Git HEAD: %w", err)
		}
		if len(revision) < 6 {
			return "", "", fmt.Errorf("invalid Git HEAD: %q", revision)
		}
		revision = revision[:6]
	}

	return filepath.Base(root), revision, nil
}

func gitOutput(args ...string) (string, error) {
	output, err := exec.Command("git", args...).Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			if message := strings.TrimSpace(string(exit.Stderr)); message != "" {
				return "", fmt.Errorf("%s: %w", message, err)
			}
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
