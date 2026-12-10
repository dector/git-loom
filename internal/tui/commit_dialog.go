package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	dialogBase    = "\x1b[48;2;32;32;32m\x1b[38;2;176;176;176m"
	dialogText    = "\x1b[38;2;176;176;176m"
	dialogMuted   = "\x1b[38;2;135;146;154m"
	dialogAccent  = "\x1b[38;2;56;189;248m"
	dialogWarning = "\x1b[38;2;224;108;117m"
)

func renderCommitDialog(m Model, behind string) (string, *tea.Cursor) {
	if m.width < 10 || m.height < 6 {
		return behind, nil
	}
	width := min(120, m.width-4)
	height := min(28, max(12, m.height*3/4))
	if m.commitConfirm {
		width = min(64, m.width-4)
		height = 11
	}
	height = min(height, m.height-2)
	inner := max(1, width-6)
	var cursor *tea.Cursor
	var content []string
	line := func(text string) { content = append(content, text) }
	wrap := func(text string) {
		for _, part := range strings.Split(ansi.Wrap(text, inner, ""), "\n") {
			line(part)
		}
	}
	title := " Commit message "
	if m.commitConfirm {
		title = " Commit all tracked changes? "
		if inner < 30 || m.height < 18 {
			title = " Commit all? "
			wrap("Stage tracked changes?")
			wrap(dialogMuted + "Untracked files stay out." + dialogText)
			line("")
			line(dialogAccent + "\x1b[1mEnter: Yes\x1b[22m" + dialogText)
			line(dialogMuted + "Esc: Cancel" + dialogText)
		} else {
			line("")
			wrap("Stage all tracked changes, including deletions, and commit them with your already-staged files?")
			line("")
			wrap(dialogMuted + "Untracked files stay out unless already staged." + dialogText)
			line("")
			wrap(dialogAccent + "\x1b[1m[ Yes · Enter ]\x1b[22m" + dialogText + "   " + dialogMuted + "[ Cancel · Esc ]" + dialogText)
		}
		if m.commitError != "" {
			wrap(dialogWarning + cleanText(m.commitError) + dialogText)
		}
		// Wrapped text may need extra room in a narrow terminal.
		height = min(m.height-2, max(height, len(content)+3))
	} else {
		mode := "Staged changes"
		if m.commitAll {
			mode = "All tracked changes + staged files"
		}
		first := strings.SplitN(string(m.commitDraft), "\n", 2)[0]
		count := utf8.RuneCountInString(first)
		counter := fmt.Sprintf("Subject %d/72", count)
		color := dialogMuted
		if count > 72 {
			color = dialogWarning
		}
		if ansi.StringWidth(mode)+len(counter)+2 <= inner {
			line(dialogMuted + mode + strings.Repeat(" ", inner-ansi.StringWidth(mode)-len(counter)) + color + counter + dialogText)
		} else {
			line(color + counter + dialogText)
		}
		line("")
		footer := []string{
			dialogMuted + "Ctrl+Enter commit · Enter newline" + dialogText,
			dialogMuted + "Esc save & close · PgUp/PgDn scroll files" + dialogText,
		}
		if inner < 40 {
			footer[1] = dialogMuted + "Esc close · PgUp/Dn files" + dialogText
		}
		if inner < 30 {
			footer = []string{
				dialogMuted + "Ctrl+Enter commit" + dialogText,
				dialogMuted + "Enter newline" + dialogText,
				dialogMuted + "Esc save/close" + dialogText,
			}
		}
		if m.commitHooks > 0 {
			hint := fmt.Sprintf("%d hooks", m.commitHooks)
			if m.commitHooks == 1 {
				hint = "1 hook"
			}
			if ansi.StringWidth(footer[0])+3+len(hint) <= inner {
				footer[0] += dialogMuted + " · " + dialogAccent + hint + dialogText
			} else {
				title = " Commit · " + hint + " "
				if ansi.StringWidth(title) > width-2 {
					title = " " + hint + " "
				}
			}
		}
		status := ""
		if m.gitRunning {
			status = dialogAccent + "Committing…" + dialogText
		} else if m.commitError != "" {
			status = dialogWarning + cleanText(m.commitError) + dialogText
		} else if m.commitHooksError != "" {
			status = dialogWarning + "Hooks: " + m.commitHooksError + dialogText
		} else if count > 72 {
			status = dialogWarning + "Long subject — consider keeping it under 72 characters." + dialogText
		}
		available := max(1, height-2-len(content)-len(footer)-2)
		editorWidth, editorHeight := inner, available
		sideBySide := inner >= 72
		summaryHeight := available
		if sideBySide {
			editorWidth = inner - max(26, inner/3) - 3
		} else {
			summaryHeight = min(8, max(2, available/2))
			editorHeight = max(1, available-summaryHeight-1)
			if available < 5 {
				summaryHeight = 0
				editorHeight = available
				included, excluded := m.commitFileGroups()
				content[1] = dialogMuted + fmt.Sprintf("In %d · Out %d", len(included), len(excluded)) + dialogText
			}
		}
		rows, cursorColumn, cursorRow := commitEditorRows(m, editorWidth)
		start := max(0, cursorRow-editorHeight+1)
		cursor = tea.NewCursor(cursorColumn, len(content)+cursorRow-start)
		var summary []string
		if sideBySide {
			summary = m.commitSummary(inner-editorWidth-3, summaryHeight)
		}
		for i := 0; i < editorHeight; i++ {
			text := ""
			if start+i < len(rows) {
				text = rows[start+i]
			}
			if sideBySide {
				text += strings.Repeat(" ", max(0, editorWidth-ansi.StringWidth(text))) + dialogMuted + " │ " + dialogText
				if i < len(summary) {
					text += summary[i]
				}
			}
			line(text)
		}
		if !sideBySide && summaryHeight > 0 {
			line(dialogMuted + strings.Repeat("─", inner) + dialogText)
			for _, text := range m.commitSummary(inner, summaryHeight) {
				line(text)
			}
			for len(content) < 2+editorHeight+1+summaryHeight {
				line("")
			}
		}
		line(status)
		line(dialogMuted + strings.Repeat("─", inner) + dialogText)
		for _, text := range footer {
			line(text)
		}
	}

	return renderMessageDialog(m, behind, title, width, height, content, cursor)
}

func renderMessageDialog(m Model, behind, title string, width, height int, content []string, cursor *tea.Cursor) (string, *tea.Cursor) {
	inner := max(1, width-6)
	// Every cell, including padding and borders, has the existing background.
	// Never use a full SGR reset inside the modal.
	border := func(text string) string { return dialogAccent + text + dialogText }
	row := func(text string) string {
		text = ansi.Truncate(text, inner, "")
		return dialogBase + border("│") + "  " + text + "\x1b[22;24m" + dialogText + strings.Repeat(" ", max(0, inner-ansi.StringWidth(text))) + "  " + border("│")
	}
	label := ansi.Truncate(title, width-2, "")
	lines := []string{dialogBase + border("╭") + dialogAccent + "\x1b[1m" + label + "\x1b[22m" + strings.Repeat("─", max(0, width-2-ansi.StringWidth(label))) + border("╮")}
	for i := 0; i < height-2; i++ {
		text := ""
		if i < len(content) {
			text = content[i]
		}
		lines = append(lines, row(text))
	}
	lines = append(lines, dialogBase+border("╰"+strings.Repeat("─", width-2)+"╯"))
	dialog := strings.Join(lines, "\n")
	canvas := lipgloss.NewCanvas(m.width, m.height)
	canvas.Compose(lipgloss.NewCompositor(
		lipgloss.NewLayer(behind),
		lipgloss.NewLayer(dialog).X((m.width-width)/2).Y((m.height-height)/2).Z(1),
	))
	if cursor != nil {
		cursor.X += (m.width-width)/2 + 3
		cursor.Y += (m.height-height)/2 + 1
		if m.gitRunning || cursor.Y >= (m.height-height)/2+height-1 {
			cursor = nil
		}
	}
	return canvas.Render(), cursor
}

func commitEditorRows(m Model, width int) ([]string, int, int) {
	var rows []string
	var text strings.Builder
	column, cursorColumn, cursorRow, index := 0, 0, 0, 0
	flush := func() { rows = append(rows, text.String()); text.Reset(); column = 0 }
	remaining := string(m.commitDraft)
	for len(remaining) > 0 {
		cell, cellWidth := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
		length := utf8.RuneCountInString(cell)
		if cell != "\n" && column+cellWidth > width && column > 0 {
			flush()
		}
		if m.commitCursor >= index && m.commitCursor < index+length {
			cursorColumn, cursorRow = column, len(rows)
			if column >= width {
				cursorColumn, cursorRow = 0, len(rows)+1
			}
		}
		if cell == "\n" {
			flush()
		} else {
			text.WriteString(cell)
			column += cellWidth
		}
		index += length
		remaining = remaining[len(cell):]
	}
	if m.commitCursor == len(m.commitDraft) {
		if column >= width {
			flush()
		}
		cursorColumn, cursorRow = column, len(rows)
	}
	flush()
	return rows, cursorColumn, cursorRow
}
