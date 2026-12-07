package tui

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type gitOperationMsg struct {
	started        time.Time
	action, output string
	err            error
}

func (m Model) runGitOperation(action string) tea.Cmd {
	directory := m.directory
	return func() tea.Msg {
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "-C", directory, action)
		// The TUI owns the terminal; fail rather than waiting for hidden prompts.
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_SSH_COMMAND=ssh -oBatchMode=yes", "GIT_EDITOR=true", "GIT_MERGE_AUTOEDIT=no")
		cmd.WaitDelay = time.Second
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return gitOperationMsg{started: started, action: action, output: strings.TrimSpace(string(output)), err: err}
	}
}
