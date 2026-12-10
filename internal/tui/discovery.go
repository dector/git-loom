package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/repository"
)

type repositoryInfoMsg struct {
	requestID uint64
	info      repository.Info
}

func (m Model) loadInfo() tea.Cmd {
	if m.readInfo == nil {
		return nil
	}
	return func() tea.Msg {
		info, err := m.readInfo(m.viewContext)
		if err != nil || m.viewContext.Err() != nil {
			return nil
		}
		return repositoryInfoMsg{requestID: m.refreshRequestID, info: info}
	}
}

func (m *Model) applyInfo(info repository.Info) {
	if info.Name != "" {
		m.repository = cleanText(info.Name)
	}
	m.revision = cleanText(info.Revision)
}

type writeActionsMsg struct {
	started time.Time
	actions repository.WriteActions
	err     error
}

func (m Model) loadWriteActions() tea.Cmd {
	if m.discoverWrites == nil {
		return nil
	}
	return func() tea.Msg {
		started := time.Now()
		actions, err := m.discoverWrites(m.viewContext)
		if m.viewContext.Err() != nil {
			return nil
		}
		return writeActionsMsg{started: started, actions: actions, err: err}
	}
}

func (m *Model) applyWriteActions(actions repository.WriteActions) {
	m.stasher = actions.StashFiles
	if m.stasher == nil && (m.stashOpen || len(m.markedPaths) > 0) {
		m.closeStash()
		m.markedPaths = nil
		m.fileRowsDirty = true
	}
	m.stageFiles, m.unstageFiles = actions.StageFiles, actions.UnstageFiles
	m.committer = actions.Committer
	if m.committer == nil {
		m.commitOpen = false
	}
	m.fetchUpstream = actions.FetchUpstream
	m.pushBranch, m.pullBranch = actions.PushBranch, actions.PullBranch
}
