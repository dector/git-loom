package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func renderStashDialog(m Model, behind string) (string, *tea.Cursor) {
	if m.width < 10 || m.height < 6 {
		return behind, nil
	}
	width := min(100, m.width-4)
	height := min(26, m.height-2)
	inner := max(1, width-6)
	columns := statsColumns(m.stashFiles)
	content := []string{dialogMuted + fmt.Sprintf("%d marked files · staged + unstaged changes", len(m.stashFiles)) + dialogText}
	if len(m.stashDraft) == 0 {
		content = append(content, dialogMuted+"Message (blank uses Git's default):"+dialogText)
	} else {
		content = append(content, dialogMuted+"Message:"+dialogText)
	}
	editor := Model{commitDraft: m.stashDraft, commitCursor: m.stashCursor}
	rows, cursorColumn, cursorRow := commitEditorRows(editor, inner)
	editorHeight := min(3, max(1, height-10))
	start := max(0, cursorRow-editorHeight+1)
	cursor := tea.NewCursor(cursorColumn, len(content)+cursorRow-start)
	for i := 0; i < editorHeight; i++ {
		text := ""
		if start+i < len(rows) {
			text = rows[start+i]
		}
		content = append(content, text)
	}
	status := ""
	if m.gitRunning {
		status = dialogAccent + "Stashing…" + dialogText
	} else if m.stashError != "" {
		status = dialogWarning + cleanText(m.stashError) + dialogText
	}
	content = append(content, status, dialogMuted+strings.Repeat("─", inner)+dialogText)
	footer := []string{
		dialogMuted + "Enter stash · Esc cancel" + dialogText,
		dialogMuted + "PgUp/PgDn scroll files · draft is not saved" + dialogText,
	}
	capacity := max(0, height-2-len(content)-len(footer))
	for i := min(m.stashFilesOffset, max(0, len(m.stashFiles)-capacity)); i < len(m.stashFiles) && capacity > 0; i++ {
		file := m.stashFiles[i]
		text := field(file.status, fileStatusColor(file.status), false) + " " + cleanText(file.path)
		text = withFileStats(text, file.stats, columns, inner, false)
		if capacity == 1 && i < len(m.stashFiles)-1 {
			text = withRowSuffix(text, dialogMuted+fmt.Sprintf("+%d more", len(m.stashFiles)-i-1)+dialogText, inner)
		}
		content = append(content, text)
		capacity--
	}
	for capacity > 0 {
		content = append(content, "")
		capacity--
	}
	content = append(content, footer...)
	return renderMessageDialog(m, behind, " Stash marked files ", width, height, content, cursor)
}
