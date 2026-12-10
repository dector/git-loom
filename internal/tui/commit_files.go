package tui

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dector/git-loom/internal/repository"
)

type commitFilesMsg struct {
	requestID uint64
	files     []repository.CommitFile
	err       error
	hooks     int
	hookErr   error
}

func (m *Model) loadCommitFiles() tea.Cmd {
	m.commitFilesRequestID++
	m.commitFilesLoading, m.commitFilesError = true, ""
	m.commitHooks, m.commitHooksError = 0, ""
	committer, id, ctx := m.committer, m.commitFilesRequestID, m.viewContext
	return func() tea.Msg {
		if !networkMu.lockContext(ctx) {
			return nil
		}
		defer networkMu.Unlock()
		result := commitFilesMsg{requestID: id}
		preview := committer.Preview(ctx)
		result.files, result.err = preview.Files, preview.FilesErr
		result.hooks, result.hookErr = preview.Hooks, preview.HooksErr
		if ctx.Err() != nil {
			return nil
		}
		sort.Slice(result.files, func(i, j int) bool { return result.files[i].Path < result.files[j].Path })
		return result
	}
}

func (m Model) commitFileGroups() (included, excluded []string) {
	for _, file := range m.commitFiles {
		include := file.Staged || m.commitAll && file.AutoStage
		exclude := file.Unstaged && !(m.commitAll && file.AutoStage)
		path := cleanText(file.Path)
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
