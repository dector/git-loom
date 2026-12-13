package tui

import (
	"context"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

var diffSyntaxEnabled = os.Getenv("GITLOOM_DIFF_SYNTAX") != "0"

type diffSyntaxSpan struct {
	start, end int // Byte offsets in the original patch line, including its marker.
	foreground string
}

// Only hunk bodies are source code. Lex old and new sides separately so a
// removed quote or comment delimiter cannot change the lexer state on the new side.
func highlightDiff(ctx context.Context, path, patch string) map[int][]diffSyntaxSpan {
	if !diffSyntaxEnabled || ctx.Err() != nil || (!strings.HasPrefix(patch, "@@ ") && !strings.Contains(patch, "\n@@ ")) {
		return nil
	}
	lexer := lexers.Match(path)
	if lexer == nil || lexer == lexers.Fallback {
		return nil
	}
	lines := strings.Split(patch, "\n")
	result := make(map[int][]diffSyntaxSpan)
	var oldSide, newSide []int
	inHunk := false
	for i, line := range lines {
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case strings.HasPrefix(line, "@@ "):
			highlightDiffSide(lexer, lines, oldSide, result)
			highlightDiffSide(lexer, lines, newSide, result)
			oldSide, newSide = oldSide[:0], newSide[:0]
			inHunk = true
		case inHunk && len(line) > 0:
			switch line[0] {
			case '-':
				oldSide = append(oldSide, i)
			case '+':
				newSide = append(newSide, i)
			case ' ':
				oldSide = append(oldSide, i)
				newSide = append(newSide, i)
			}
		}
	}
	highlightDiffSide(lexer, lines, oldSide, result)
	highlightDiffSide(lexer, lines, newSide, result)
	return result
}

func highlightDiffSide(lexer chroma.Lexer, lines []string, indexes []int, result map[int][]diffSyntaxSpan) {
	if len(indexes) == 0 {
		return
	}
	var source strings.Builder
	for _, i := range indexes {
		source.WriteString(lines[i][1:])
		source.WriteByte('\n')
	}
	code := source.String()
	iter, err := lexer.Tokenise(nil, code)
	if err != nil {
		return
	}
	style := styles.Get("onedark")
	spans := make([][]diffSyntaxSpan, len(indexes))
	row, column := 0, 1
	for token := iter(); token != chroma.EOF; token = iter() {
		if !strings.HasPrefix(code, token.Value) {
			return // A lexer that rewrites the input cannot supply usable offsets.
		}
		code = code[len(token.Value):]
		color := style.Get(token.Type).Colour
		var tokenForeground, contextForeground string
		if color.IsSet() {
			tokenForeground = color.String()
			contextForeground = color.Brighten(-0.15).String()
		}
		for value := token.Value; value != ""; {
			part, rest, newline := strings.Cut(value, "\n")
			end := column + len(part)
			if part != "" && tokenForeground != "" {
				foreground := tokenForeground
				if lines[indexes[row]][0] == ' ' {
					foreground = contextForeground
				}
				runs := spans[row]
				if len(runs) > 0 && runs[len(runs)-1].end == column && runs[len(runs)-1].foreground == foreground {
					runs[len(runs)-1].end = end
				} else {
					spans[row] = append(runs, diffSyntaxSpan{column, end, foreground})
				}
			}
			column = end
			if newline {
				row, column = row+1, 1
			}
			value = rest
		}
	}
	if code == "" {
		for row, i := range indexes {
			// Context is present on both sides; prefer the new side.
			result[i] = spans[row]
		}
	}
}

// Apply colors after wrapping plain text so escapes cannot change wrap points.
func colorDiffPart(part, base string, offset int, spans []diffSyntaxSpan) (string, []diffSyntaxSpan) {
	var out strings.Builder
	restore := ansi.NewStyle().ForegroundColor(lipgloss.Color(base)).String()
	end := offset + len(part)
	pos := offset
	styled := false
	for len(spans) > 0 && spans[0].start < end {
		span := spans[0]
		if span.end > pos {
			start, stop := max(pos, span.start), min(end, span.end)
			if start > pos {
				if styled {
					out.WriteString(restore)
				}
				out.WriteString(part[pos-offset : start-offset])
			}
			out.WriteString(ansi.NewStyle().ForegroundColor(lipgloss.Color(span.foreground)).String())
			out.WriteString(part[start-offset : stop-offset])
			pos, styled = stop, true
		}
		if span.end > end {
			break
		}
		spans = spans[1:]
	}
	if styled {
		out.WriteString(restore)
	}
	out.WriteString(part[pos-offset:])
	return out.String(), spans
}
