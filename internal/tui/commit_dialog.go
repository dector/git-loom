package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Draw every cell explicitly, including padding. Field and cursor attributes
// reset only foreground/weight/underline, never the existing background.
func renderCommitDialog(m Model) string {
	width, height := m.width, m.height
	if width <= 0 || height <= 0 {
		return ""
	}
	const base = "\x1b[48;2;32;32;32m\x1b[38;2;176;176;176m"
	const muted = "\x1b[38;2;135;146;154m"
	const normal = "\x1b[38;2;176;176;176m"
	const warning = "\x1b[38;2;224;108;117m"
	row := func(text string) string {
		text = ansi.Truncate(text, width, "")
		return base + text + "\x1b[22;24m" + normal + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
	}
	bar := func(text string) string {
		return row(" " + ansi.Truncate(text, max(0, width-2), ""))
	}
	title := "Commit staged changes"
	if m.commitAll {
		title = "Commit all tracked changes + staged files"
	}
	lines := []string{bar("\x1b[1m" + title + "\x1b[22m")}
	if m.commitConfirm {
		lines = append(lines, bar("Stage all tracked changes, including deletions?"), bar("Untracked files stay out unless already staged."), bar("Enter / y: yes · n / Esc: cancel"))
	} else {
		first := strings.SplitN(string(m.commitDraft), "\n", 2)[0]
		count := utf8.RuneCountInString(first)
		counter := fmt.Sprintf("Subject: %d / 72 characters", count)
		if count > 72 {
			counter = warning + counter + " — long subject" + normal
		}
		lines = append(lines, bar(counter))
		if m.gitRunning {
			lines = append(lines, bar("Committing…"))
		} else if m.commitError != "" {
			lines = append(lines, bar(warning+cleanText(m.commitError)+normal))
		} else {
			lines = append(lines, bar(muted+"Enter: commit · Shift+Enter / Ctrl+J: newline · Esc: save draft & close"+normal))
		}
		inner := max(1, width-4)
		var editorRows []string
		var text strings.Builder
		column, cursorRow := 0, 0
		flush := func() { editorRows = append(editorRows, text.String()); text.Reset(); column = 0 }
		for i := 0; i <= len(m.commitDraft); i++ {
			atCursor := i == m.commitCursor
			if i == len(m.commitDraft) {
				if atCursor {
					if column >= inner {
						flush()
					}
					cursorRow = len(editorRows)
					text.WriteString("\x1b[1;4m \x1b[22;24m")
				}
				break
			}
			r := m.commitDraft[i]
			if r == '\n' {
				if atCursor {
					if column >= inner {
						flush()
					}
					cursorRow = len(editorRows)
					text.WriteString("\x1b[1;4m \x1b[22;24m")
				}
				flush()
				continue
			}
			cell := string(r)
			cellWidth := ansi.StringWidth(cell)
			if column+cellWidth > inner && column > 0 {
				flush()
			}
			if atCursor {
				cursorRow = len(editorRows)
				text.WriteString("\x1b[1;4m" + cell + "\x1b[22;24m")
			} else {
				text.WriteString(cell)
			}
			column += cellWidth
		}
		flush()
		available := max(0, height-len(lines)-1)
		start := max(0, cursorRow-available+1)
		for i := start; i < len(editorRows) && len(lines) < height-1; i++ {
			lines = append(lines, row("  "+editorRows[i]))
		}
	}
	for len(lines) < height-1 {
		lines = append(lines, row(""))
	}
	footer := "Esc: save draft & close"
	if m.commitConfirm {
		footer = "Enter / y: confirm · n / Esc: cancel"
	}
	if m.gitRunning {
		footer = "Committing…"
	}
	lines = append(lines, bar(muted+footer+normal))
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}
