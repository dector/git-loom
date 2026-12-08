package tui

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const stagedNameColor = "#8BAF92"

type stagingMsg struct {
	started   time.Time
	action    string
	requestID uint64
	status    git.Status
	err       error
}

func (m *Model) toggleStaging() tea.Cmd {
	if m.gitRunning || m.filesLoading || m.filesErr != nil || m.filesRevision != "" || len(m.entries) == 0 || m.entries[m.selected].fullHash != "" || m.fileSelected < 0 || m.fileSelected >= len(m.fileRows) {
		return nil
	}
	row := m.fileRows[m.fileSelected]
	var paths []string
	for _, file := range m.files {
		if file.path == row.path || (row.folder && strings.HasPrefix(file.path, row.path+"/")) {
			paths = append(paths, file.path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	action := "stage"
	if row.staged {
		action = "unstage"
	}
	repo, requestID := m.history.repo, m.filesRequestID
	m.gitRunning = true
	m.gitAction = action
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		started := time.Now()
		result := stagingMsg{started: started, action: action, requestID: requestID, err: setStaging(repo, paths, !row.staged)}
		// Staging changes the index, not the combined HEAD-to-worktree diff.
		// Refresh flags even after a partial failure, without replacing diffs.
		worktree, err := repo.Worktree()
		if err == nil {
			result.status, err = worktree.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
		}
		result.err = errors.Join(result.err, err)
		return result
	}
}

func (m *Model) applyStagingStatus(msg stagingMsg) {
	if msg.status == nil || msg.requestID != m.filesRequestID || m.filesRevision != "" {
		return
	}
	for i := range m.files {
		state := msg.status[m.files[i].path]
		m.files[i].staged = state != nil && state.Staging != git.Unmodified && state.Staging != git.Untracked
	}
	m.filesGeneration++
	m.fileRowsDirty = true
}

func setStaging(repo *git.Repository, paths []string, stage bool) error {
	if stage {
		worktree, err := repo.Worktree()
		if err != nil {
			return err
		}
		for _, path := range paths {
			if _, err := worktree.Add(path); err != nil {
				return err
			}
		}
		return nil
	}
	var tree *object.Tree
	head, err := repo.Head()
	if err == nil {
		commit, err := repo.CommitObject(head.Hash())
		if err != nil {
			return err
		}
		tree, err = commit.Tree()
		if err != nil {
			return err
		}
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	for _, path := range paths {
		// Remove all conflict stages too. Only the index is changed, never files.
		entries := idx.Entries[:0]
		for _, entry := range idx.Entries {
			if entry.Name != path {
				entries = append(entries, entry)
			}
		}
		idx.Entries = entries
		if tree == nil {
			continue
		}
		entry, err := tree.FindEntry(path)
		if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		restored := idx.Add(path)
		restored.Hash, restored.Mode = entry.Hash, entry.Mode
	}
	return repo.Storer.SetIndex(idx)
}
