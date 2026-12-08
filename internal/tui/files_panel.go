package tui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type fileNode struct {
	name, path, status string
	children           map[string]*fileNode
	staged             bool
	stats              fileStats
}

type fileRow struct {
	path, name, status string
	depth, hidden      int
	folder, collapsed  bool
	staged             bool
	marked, partial    bool
	stats              fileStats
}

// Prepare once per file-list, stats, or folder change; navigation and rendering
// share the same rows and never rebuild the tree themselves.
func (m *Model) prepareFileRows() {
	if !m.fileRowsDirty {
		return
	}
	m.fileRows = fileTreeRows(m.files, m.collapsed)
	if m.filesRevision == "" {
		type counts struct{ marked, total int }
		folders := make(map[string]counts)
		for _, file := range m.files {
			path := file.path
			for {
				pos := strings.LastIndexByte(path, '/')
				if pos < 0 {
					break
				}
				path = path[:pos]
				count := folders[path]
				count.total++
				if m.markedPaths[file.path] {
					count.marked++
				}
				folders[path] = count
			}
		}
		for i := range m.fileRows {
			row := &m.fileRows[i]
			row.marked = m.markedPaths[row.path]
			if row.folder {
				count := folders[row.path]
				row.marked = count.total > 0 && count.marked == count.total
				row.partial = count.marked > 0 && !row.marked
			}
		}
	}
	m.fileColumns = statsColumns(m.files)
	m.fileRowsDirty = false
}

func fileTreeRows(files []fileChange, collapsed map[string]bool) []fileRow {
	root := &fileNode{children: make(map[string]*fileNode)}
	for _, file := range files {
		node := root
		path := ""
		for _, part := range strings.Split(file.path, "/") {
			if path != "" {
				path += "/"
			}
			path += part
			if node.children[part] == nil {
				node.children[part] = &fileNode{name: part, path: path, children: make(map[string]*fileNode)}
			}
			node = node.children[part]
		}
		node.status = file.status
		node.staged = file.staged
		node.stats = file.stats
	}
	// A directory is staged only when every changed descendant is staged.
	var staged func(*fileNode) bool
	staged = func(node *fileNode) bool {
		if len(node.children) == 0 {
			return node.staged
		}
		node.staged = true
		for _, child := range node.children {
			if !staged(child) {
				node.staged = false
			}
		}
		return node.staged
	}
	staged(root)
	var descendants func(*fileNode) int
	descendants = func(node *fileNode) int {
		count := len(node.children)
		for _, child := range node.children {
			count += descendants(child)
		}
		return count
	}
	var rows []fileRow
	var visit func(*fileNode, int)
	visit = func(node *fileNode, depth int) {
		children := make([]*fileNode, 0, len(node.children))
		for _, child := range node.children {
			children = append(children, child)
		}
		sort.Slice(children, func(i, j int) bool {
			a, b := children[i], children[j]
			if (len(a.children) > 0) != (len(b.children) > 0) {
				return len(a.children) > 0
			}
			return a.name < b.name
		})
		for _, child := range children {
			folder := len(child.children) > 0
			closed := folder && collapsed[child.path]
			row := fileRow{path: child.path, name: child.name, status: child.status, depth: depth, folder: folder, collapsed: closed, staged: child.staged, stats: child.stats}
			if closed {
				row.hidden = descendants(child)
			}
			rows = append(rows, row)
			if !closed {
				visit(child, depth+1)
			}
		}
	}
	visit(root, 0)
	return rows
}

func field(text, color string, bold bool) string {
	style := ansi.NewStyle().ForegroundColor(lipgloss.Color(color))
	if bold {
		style = style.Bold()
	}
	return style.String() + text + ansi.NewStyle().Normal().DefaultForegroundColor().String()
}

func fileStatusColor(status string) string {
	switch status {
	case "A":
		return "#8FD49B"
	case "M":
		return "#FFC176"
	case "D":
		return "#F08080"
	default:
		return "#B0B0B0"
	}
}

type fileStatsColumns struct {
	added, removed int
}

func statsColumns(files []fileChange) fileStatsColumns {
	columns := fileStatsColumns{added: 2, removed: 2}
	for _, file := range files {
		if file.stats.pending || file.stats.binary || file.stats.unavailable {
			continue
		}
		columns.added = max(columns.added, len(fmt.Sprintf("+%d", file.stats.added)))
		columns.removed = max(columns.removed, len(fmt.Sprintf("-%d", file.stats.removed)))
	}
	return columns
}

func fileStatsText(stats fileStats, columns fileStatsColumns, bold bool) string {
	switch {
	case stats.pending:
		return ""
	case stats.unavailable:
		return field("unavailable", "#87929A", bold)
	case stats.binary:
		return field("binary", "#87929A", bold)
	default:
		return field(fmt.Sprintf("%*s", columns.added, fmt.Sprintf("+%d", stats.added)), "#8FD49B", bold) + " " +
			field(fmt.Sprintf("%*s", columns.removed, fmt.Sprintf("-%d", stats.removed)), "#F08080", bold)
	}
}

func withFileStats(text string, stats fileStats, columns fileStatsColumns, width int, bold bool) string {
	counts := fileStatsText(stats, columns, bold)
	if counts == "" {
		return text
	}
	return withRowSuffix(text, counts, width)
}

func fileMark(row fileRow, bold bool) string {
	marker := " "
	if row.marked {
		marker = "✓"
	} else if row.partial {
		marker = "−"
	}
	return field(marker, "#38BDF8", bold)
}

func withRowSuffix(text, counts string, width int) string {
	countWidth := ansi.StringWidth(counts)
	// Keep the file identifiable when the panel cannot fit both columns.
	if width < countWidth+4 {
		return ansi.Truncate(text, width, "…")
	}
	text = ansi.Truncate(text, width-countWidth-1, "…")
	return text + strings.Repeat(" ", max(1, width-ansi.StringWidth(text)-countWidth)) + counts
}

func filesPanel(width, height int, m Model) string {
	if height < 2 {
		return ""
	}
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	rows := m.fileRows
	columns := m.fileColumns
	rendered := make([]string, 0, innerHeight)
	line := func(text string, selected bool) string {
		style := lipgloss.NewStyle().Background(background).Foreground(lipgloss.Color("#B0B0B0"))
		if selected {
			style = style.Background(lipgloss.Color("#303030"))
		}
		return style.Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
			Render(ansi.Truncate(text, innerWidth, "…"))
	}
	message := ""
	switch {
	case m.filesLoading && len(rows) == 0:
		// The initial load has no previous list to display.
	case m.filesErr != nil:
		message = "files: " + cleanText(m.filesErr.Error())
	case len(rows) == 0:
		message = "No changes"
	}
	if message != "" && innerHeight > 0 {
		rendered = append(rendered, line(message, false))
	} else {
		for i := m.fileOffset; i < len(rows) && len(rendered) < innerHeight; i++ {
			row := rows[i]
			selected := i == m.fileSelected
			text := strings.Repeat("  ", row.depth)
			if row.folder {
				marker := "▾ "
				if row.collapsed {
					marker = "▸ "
				}
				color := "#38BDF8"
				if row.staged {
					color = stagedNameColor
				}
				text += field(marker+cleanText(row.name)+"/", color, selected)
			} else {
				color := "#B0B0B0"
				if row.staged {
					color = stagedNameColor
				}
				text += field(row.status, fileStatusColor(row.status), selected) + " " + field(cleanText(row.name), color, selected)
			}
			suffix := ""
			if row.collapsed {
				suffix = field(fmt.Sprintf("(%d)", row.hidden), "#87929A", selected)
			} else if !row.folder {
				suffix = fileStatsText(row.stats, columns, selected)
			}
			if m.filesRevision == "" {
				// Reserve the mark cell even on unmarked rows, keeping stats aligned.
				mark := fileMark(row, selected)
				if suffix != "" && innerWidth >= ansi.StringWidth(suffix)+6 {
					suffix = mark + " " + suffix
				} else {
					// Drop stats first, never the selection indicator. Even a
					// one-cell row can still show whether the file is marked.
					text = ansi.Truncate(text, max(0, innerWidth-2), "…")
					if innerWidth > 0 {
						text += strings.Repeat(" ", max(0, innerWidth-ansi.StringWidth(text)-1)) + mark
					}
					suffix = ""
				}
			}
			if suffix != "" {
				text = withRowSuffix(text, suffix, innerWidth)
			}
			rendered = append(rendered, line(text, selected))
		}
	}
	border := panelOutline(m.focus == focusFiles)
	panel := lipgloss.NewStyle().Border(panelBorder(m.focus == focusFiles)).BorderForeground(border).
		BorderBackground(background).Background(background).Width(width).Height(height).Render(strings.Join(rendered, "\n"))
	edge := panelBorder(m.focus == focusFiles)
	titleText := "━╾ Files ╼"
	if m.focus == focusFiles {
		titleText = "── Files ─"
	}
	title := ansi.Truncate(titleText, innerWidth, "")
	top := lipgloss.NewStyle().Foreground(border).Background(background).
		Render(edge.TopLeft + title + strings.Repeat(edge.Top, innerWidth-lipgloss.Width(title)) + edge.TopRight)
	_, body, _ := strings.Cut(panel, "\n")
	return top + "\n" + body
}
