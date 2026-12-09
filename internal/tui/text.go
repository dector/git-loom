package tui

import (
	"strings"
	"unicode"
)

// Preserve message paragraphs, but sanitize each line before terminal rendering.
func cleanMessage(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = cleanText(lines[i])
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Repository-controlled text must not introduce terminal escapes or extra rows.
func cleanText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
