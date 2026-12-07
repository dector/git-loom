package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	git "github.com/go-git/go-git/v5"
)

func compactPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == home {
		return "~"
	}
	if relative, err := filepath.Rel(home, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "~" + string(filepath.Separator) + relative
	}
	return path
}

type upstreamMsg struct {
	ahead, behind int
	records       []operationRecord
}

func (m Model) checkUpstream() tea.Cmd {
	directory := m.directory
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		var result upstreamMsg
		started := time.Now()
		repo, err := openNetworkRepository(directory)
		if err != nil {
			result.records = append(result.records, operationRecord{started: started, action: "read Git config", err: err})
			return result
		}
		cfg, err := repo.Config()
		if err != nil {
			result.records = append(result.records, operationRecord{started: started, action: "read Git config", err: err})
			return result
		}
		remotes := make([]string, 0, len(cfg.Remotes))
		for name := range cfg.Remotes {
			remotes = append(remotes, name)
		}
		sort.Strings(remotes)
		// Fetch all remotes even for detached HEAD and continue after failures.
		for _, name := range remotes {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			started := time.Now()
			var output bytes.Buffer
			err := fetchRemote(ctx, repo, name, &output)
			if errors.Is(err, git.NoErrAlreadyUpToDate) {
				err = nil
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			cancel()
			result.records = append(result.records, operationRecord{
				started: started, action: "git fetch --no-tags " + name,
				output: strings.TrimSpace(output.String()), err: err,
			})
		}
		head, err := repo.Head()
		if err != nil || !head.Name().IsBranch() {
			return result
		}
		branch := cfg.Branches[head.Name().Short()]
		if branch == nil || branch.Remote == "" || branch.Merge == "" {
			return result
		}
		upstream, err := upstreamReference(repo, cfg, branch)
		if err != nil {
			return result
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		result.ahead, result.behind, err = aheadBehind(ctx, repo, head.Hash(), upstream.Hash())
		if err != nil {
			result.records = append(result.records, operationRecord{started: time.Now(), action: "count upstream commits", err: err})
		}
		return result
	}
}
