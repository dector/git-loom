package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/repository"
)

// Serialize Git actions that share refs or the index. Reads queued here can
// stop on view close rather than waiting for a write to finish.
var networkMu = make(operationGate, 1)

type operationGate chan struct{}

func (g operationGate) Lock()   { g <- struct{}{} }
func (g operationGate) Unlock() { <-g }

func (g operationGate) lockContext(ctx context.Context) bool {
	select {
	case g <- struct{}{}:
		if ctx.Err() == nil {
			return true
		}
		g.Unlock()
	case <-ctx.Done():
	}
	return false
}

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
