package tui

import (
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type fileNode struct {
	name, status string
	children     map[string]*fileNode
}

func fileTreeRows(files []fileChange) []string {
	root := &fileNode{children: make(map[string]*fileNode)}
	for _, file := range files {
		node := root
		for _, part := range strings.Split(file.path, "/") {
			if node.children[part] == nil {
				node.children[part] = &fileNode{name: part, children: make(map[string]*fileNode)}
			}
			node = node.children[part]
		}
		node.status = file.status
	}
	var rows []string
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
			text := cleanText(child.name)
			if len(child.children) > 0 {
				text += "/"
			}
			if child.status != "" {
				text = child.status + " " + text
			}
			rows = append(rows, strings.Repeat("  ", depth)+text)
			visit(child, depth+1)
		}
	}
	visit(root, 0)
	return rows
}

func filesPanel(width, height int, m Model) string {
	if height < 2 {
		return ""
	}
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	rows := fileTreeRows(m.files)
	switch {
	case m.filesLoading:
		rows = []string{"Loading files…"}
	case m.filesErr != nil:
		rows = []string{"files: " + cleanText(m.filesErr.Error())}
	case len(rows) == 0:
		rows = []string{"No changes"}
	}
	rendered := make([]string, 0, innerHeight)
	for _, row := range rows[:min(len(rows), innerHeight)] {
		rendered = append(rendered, lipgloss.NewStyle().Background(background).
			Foreground(lipgloss.Color("#B0B0B0")).Width(innerWidth).MaxWidth(innerWidth).
			Height(1).MaxHeight(1).Render(ansi.Truncate(row, innerWidth, "…")))
	}
	border := panelOutline(m.focus == focusFiles)
	panel := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).
		BorderForeground(border).BorderBackground(background).Background(background).
		Width(width).Height(height).Render(strings.Join(rendered, "\n"))
	title := ansi.Truncate("──| Files |", innerWidth, "")
	top := lipgloss.NewStyle().Foreground(border).Background(background).
		Render("┌" + title + strings.Repeat("─", innerWidth-lipgloss.Width(title)) + "┐")
	_, body, _ := strings.Cut(panel, "\n")
	return top + "\n" + body
}
