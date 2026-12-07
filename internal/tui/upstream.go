package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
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
}

func (m Model) checkUpstream() tea.Cmd {
	directory := m.directory
	return func() tea.Msg {
		run := func(args ...string) (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "git", append([]string{"-C", directory}, args...)...)
			// Background refresh must never block on a terminal or credential prompt.
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_SSH_COMMAND=ssh -oBatchMode=yes")
			cmd.WaitDelay = time.Second
			output, err := cmd.Output()
			return strings.TrimSpace(string(output)), err
		}
		// Fetch even with detached HEAD or no upstream. A failed remote must
		// not prevent the others from refreshing or cached counts being read.
		if remotes, err := run("remote"); err == nil {
			for _, remote := range strings.Fields(remotes) {
				_, _ = run("fetch", "--quiet", "--no-tags", "--", remote)
			}
		}
		branch, err := run("symbolic-ref", "--quiet", "HEAD")
		if err != nil {
			return upstreamMsg{}
		}
		remote, err := run("for-each-ref", "--format=%(upstream:remotename)", branch)
		if err != nil || remote == "" {
			return upstreamMsg{}
		}
		counts, err := run("rev-list", "--left-right", "--count", "HEAD...@{upstream}", "--")
		if err != nil {
			return upstreamMsg{}
		}
		fields := strings.Fields(counts)
		if len(fields) != 2 {
			return upstreamMsg{}
		}
		ahead, errAhead := strconv.Atoi(fields[0])
		behind, errBehind := strconv.Atoi(fields[1])
		if errAhead != nil || errBehind != nil {
			return upstreamMsg{}
		}
		return upstreamMsg{ahead: ahead, behind: behind}
	}
}
