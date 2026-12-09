package tui

import (
	"context"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"gitloom/internal/repository"
)

// Serialize network operations so refresh and pull do not update refs together.
var networkMu sync.Mutex

type gitOperationMsg struct {
	started        time.Time
	action, output string
	err            error
}

func (m *Model) startGitOperation(action string) tea.Cmd {
	if m.gitRunning {
		return nil
	}
	var run repository.BranchSync
	switch action {
	case "push":
		run = m.pushBranch
	case "pull":
		run = m.pullBranch
	}
	if run == nil {
		return nil
	}
	m.gitRunning, m.gitAction = true, action
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		output, err := run(ctx)
		return gitOperationMsg{started: started, action: action, output: output, err: err}
	}
}
