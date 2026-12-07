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
	records       []operationRecord
}

func (m Model) checkUpstream() tea.Cmd {
	directory := m.directory
	return func() tea.Msg {
		var records []operationRecord
		run := func(args ...string) (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "git", append([]string{"-C", directory}, args...)...)
			// Background refresh must never block on a terminal or credential prompt.
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_SSH_COMMAND=ssh -oBatchMode=yes")
			cmd.WaitDelay = time.Second
			started := time.Now()
			var output []byte
			var err error
			if args[0] == "fetch" {
				output, err = cmd.CombinedOutput()
			} else {
				// Keep stderr warnings out of parsed branch names and counts.
				output, err = cmd.Output()
				if args[0] == "remote" {
					if exitErr, ok := err.(*exec.ExitError); ok {
						output = append(output, exitErr.Stderr...)
					}
				}
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			text := strings.TrimSpace(string(output))
			if args[0] == "fetch" || (args[0] == "remote" && err != nil) {
				records = append(records, operationRecord{
					started: started,
					action:  "git " + strings.Join(args, " "),
					output:  text,
					err:     err,
				})
			}
			return text, err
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
			return upstreamMsg{records: records}
		}
		remote, err := run("for-each-ref", "--format=%(upstream:remotename)", branch)
		if err != nil || remote == "" {
			return upstreamMsg{records: records}
		}
		counts, err := run("rev-list", "--left-right", "--count", "HEAD...@{upstream}", "--")
		if err != nil {
			return upstreamMsg{records: records}
		}
		fields := strings.Fields(counts)
		if len(fields) != 2 {
			return upstreamMsg{records: records}
		}
		ahead, errAhead := strconv.Atoi(fields[0])
		behind, errBehind := strconv.Atoi(fields[1])
		if errAhead != nil || errBehind != nil {
			return upstreamMsg{records: records}
		}
		return upstreamMsg{ahead: ahead, behind: behind, records: records}
	}
}
