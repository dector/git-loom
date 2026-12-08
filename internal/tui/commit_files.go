package tui

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	git "github.com/go-git/go-git/v5"
)

type commitFile struct {
	path                        string
	staged, unstaged, autoStage bool
}

type commitFilesMsg struct {
	requestID uint64
	files     []commitFile
	err       error
}

func (m *Model) loadCommitFiles() tea.Cmd {
	m.commitFilesRequestID++
	m.commitFilesLoading, m.commitFilesError = true, ""
	repo, id := m.history.repo, m.commitFilesRequestID
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		result := commitFilesMsg{requestID: id}
		worktree, err := repo.Worktree()
		if err != nil {
			result.err = err
			return result
		}
		status, err := worktree.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
		result.err = err
		if err != nil {
			return result
		}
		for path, state := range status {
			result.files = append(result.files, commitFile{
				path:     path,
				staged:   state.Staging != git.Unmodified && state.Staging != git.Untracked,
				unstaged: state.Worktree != git.Unmodified,
				// Match go-git's CommitOptions.All: only modified/deleted files.
				autoStage: state.Worktree == git.Modified || state.Worktree == git.Deleted,
			})
		}
		sort.Slice(result.files, func(i, j int) bool { return result.files[i].path < result.files[j].path })
		return result
	}
}

func (m Model) commitFileGroups() (included, excluded []string) {
	for _, file := range m.commitFiles {
		include := file.staged || m.commitAll && file.autoStage
		exclude := file.unstaged && !(m.commitAll && file.autoStage)
		path := cleanText(file.path)
		if include {
			label := path
			if exclude {
				label += " (staged changes)"
			}
			included = append(included, label)
		}
		if exclude {
			label := path
			if include {
				label += " (unstaged changes)"
			}
			excluded = append(excluded, label)
		}
	}
	return
}

func (m Model) commitSummary(width, height int) []string {
	if height <= 0 {
		return nil
	}
	if m.commitFilesLoading {
		return []string{dialogMuted + "Loading file status…" + dialogText}
	}
	if m.commitFilesError != "" {
		return []string{dialogWarning + "File status unavailable" + dialogText}
	}
	included, excluded := m.commitFileGroups()
	if height < 4 {
		return []string{fmt.Sprintf("Will commit %d · Left out %d", len(included), len(excluded)), dialogMuted + "Enlarge terminal to see files" + dialogText}
	}
	group := func(title, color string, files []string, h int) []string {
		rows := []string{color + "\x1b[1m" + fmt.Sprintf("%s (%d)", title, len(files)) + "\x1b[22m" + dialogText}
		capacity := h - 1
		if len(files) == 0 {
			rows = append(rows, dialogMuted+"None"+dialogText)
		} else {
			start := min(m.commitFilesOffset, max(0, len(files)-capacity))
			for i := start; i < len(files) && len(rows) < h; i++ {
				label := files[i]
				if len(rows) == h-1 && i < len(files)-1 {
					suffix := fmt.Sprintf(" · +%d", len(files)-i-1)
					label = ansi.Truncate(label, max(0, width-ansi.StringWidth(suffix)), "…") + suffix
				}
				rows = append(rows, ansi.Truncate(label, width, "…"))
			}
		}
		for len(rows) < h {
			rows = append(rows, "")
		}
		return rows
	}
	first := height / 2
	rows := group("Will commit", dialogAccent, included, first)
	return append(rows, group("Left out", dialogMuted, excluded, height-first)...)
}
