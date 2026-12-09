package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"gitloom/internal/gitbackend"
	"gitloom/internal/history"
	"gitloom/pkg/vcp"
)

type repository struct {
	name, revision string
	history        history.Reader
	localRepo      *git.Repository
	files          vcp.FileReader
}

func openLocalRepo(path string) (repository, error) {
	if path == "" {
		return repository{}, errors.New("local Git repository path is empty")
	}
	directory, err := filepath.Abs(path)
	if err != nil {
		return repository{}, fmt.Errorf("resolve Git repository path: %w", err)
	}
	r, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	})
	if err != nil {
		return repository{}, fmt.Errorf("find Git repository: %w", err)
	}
	if _, err := r.Worktree(); err != nil {
		return repository{}, fmt.Errorf("read Git worktree: %w", err)
	}
	head, err := r.Reference(plumbing.HEAD, false)
	if err != nil {
		return repository{}, fmt.Errorf("read Git HEAD: %w", err)
	}
	revision := head.Hash().String()[:6]
	if head.Type() == plumbing.SymbolicReference {
		revision = head.Target().Short()
	}
	return repository{
		name: directory, revision: revision,
		history:   gitbackend.NewHistory(r),
		localRepo: r,
		files:     gitbackend.NewFileReader(r),
	}, nil
}

// Preserve message paragraphs, but sanitize each line before terminal rendering.
func cleanMessage(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = cleanText(lines[i])
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Repository-controlled text must not introduce terminal escapes or extra rows.
func cleanText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
