package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/repository"
)

type repositoryRefreshMsg struct {
	requestID  uint64
	repository repository.Snapshot
	info       *repository.Info
	batch      batchMsg
	working    filesMsg
	err        error
}

// Build a fresh snapshot off the UI goroutine, keeping at least the currently
// loaded history so a refresh can preserve the selection and scroll position.
func (m *Model) refreshRepository() tea.Cmd {
	if m.fileDiffs != nil {
		m.fileDiffs.cancel()
	}
	m.cancelWorking()
	m.working = nil
	m.workingContext, m.cancelWorking = context.WithCancel(m.viewContext)
	ctx, viewCtx := m.workingContext, m.viewContext
	m.refreshRequestID++
	requestID, count := m.refreshRequestID, max(1, m.commitCount())
	openRepo := m.openRepo
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		repo, err := openRepo(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return repositoryRefreshMsg{requestID: requestID, err: err}
		}
		repo.History = bindHistory(viewCtx, repo.History)
		result := repositoryRefreshMsg{requestID: requestID, repository: repo}
		if repo.ReadInfo != nil {
			if info, err := repo.ReadInfo(ctx); err == nil {
				result.info = &info
			}
		}
		result.working = readFileList(ctx, repo.Files, "")
		for len(result.batch.entries) < count && ctx.Err() == nil {
			batch := readHistoryBatch(ctx, repo.History)
			result.batch.entries = append(result.batch.entries, batch.entries...)
			result.batch.done, result.batch.err = batch.done, batch.err
			if batch.done || batch.err != nil {
				break
			}
		}
		if ctx.Err() != nil {
			repo.History.Close()
			return nil
		}
		return result
	}
}
