package tui

import tea "charm.land/bubbletea/v2"

type repositoryRefreshMsg struct {
	requestID  uint64
	repository repository
	batch      batchMsg
	working    filesMsg
	err        error
}

// Build a fresh snapshot off the UI goroutine, keeping at least the currently
// loaded history so a refresh can preserve the selection and scroll position.
func (m *Model) refreshRepository() tea.Cmd {
	m.refreshRequestID++
	requestID, count := m.refreshRequestID, max(1, m.commitCount())
	return func() tea.Msg {
		repo, err := readRepository()
		result := repositoryRefreshMsg{requestID: requestID, repository: repo, err: err}
		if err != nil {
			return result
		}
		result.working = readFiles(repo.history.repo, "")
		for len(result.batch.entries) < count {
			batch := repo.history.batch()
			result.batch.entries = append(result.batch.entries, batch.entries...)
			result.batch.done, result.batch.err = batch.done, batch.err
			if batch.done || batch.err != nil {
				break
			}
		}
		return result
	}
}
