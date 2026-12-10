package tui

import (
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type operationRecord struct {
	started        time.Time
	action, output string
	err            error
}

type operationErrorExpiredMsg uint64

func (m *Model) recordOperation(record operationRecord) tea.Cmd {
	m.operationsGeneration++
	m.operations = append(m.operations, record)
	sort.SliceStable(m.operations, func(i, j int) bool {
		return m.operations[i].started.After(m.operations[j].started)
	})
	if len(m.operations) > 100 {
		m.operations = m.operations[:100]
	}
	if record.err == nil {
		return nil
	}
	m.operationErrorUnread = !m.operationsOpen
	m.operationError = cleanText(record.action) + ": " + cleanText(record.err.Error())
	if record.output != "" {
		m.operationError += " · " + cleanText(record.output)
	}
	m.operationErrorGeneration++
	generation := m.operationErrorGeneration
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg {
		return operationErrorExpiredMsg(generation)
	})
}

func (m Model) operationsLines(width int) []detailLine {
	if width <= 0 {
		return nil
	}
	var lines []detailLine
	add := func(text, color string, bold bool) {
		for _, part := range strings.Split(ansi.Hardwrap(cleanText(text), width, true), "\n") {
			lines = append(lines, detailLine{text: part, color: color, bold: bold})
		}
	}
	add("Logs — latest 100", "#B0B0B0", true)
	add("", "#B0B0B0", false)
	if len(m.operations) == 0 {
		add("No completed operations yet.", "#87929A", false)
	}
	for _, record := range m.operations {
		add(record.started.Format("2006-01-02 15:04:05 MST"), "#87929A", false)
		add(record.action, "#B0B0B0", true)
		if record.err != nil {
			add("Failure: "+record.err.Error(), "#E06C75", false)
		} else {
			add("Success", "#98C379", false)
		}
		for _, line := range strings.Split(record.output, "\n") {
			if line != "" {
				add(line, "#B0B0B0", false)
			}
		}
		add("", "#B0B0B0", false)
	}
	return lines
}

func (m *Model) handleOperationsKey(key string) {
	delta, first := m.navigation(key)
	m.operationsOffset += delta
	if first {
		m.operationsOffset = 0
	}
	page := max(1, m.height-4)
	switch key {
	case "esc":
		m.operationsOpen = false
		m.pendingG = [3]bool{}
	case "ctrl+d":
		m.operationsOffset += max(1, page/2)
	case "ctrl+u":
		m.operationsOffset -= max(1, page/2)
	case "ctrl+f":
		m.operationsOffset += max(1, page-2)
	case "ctrl+b":
		m.operationsOffset -= max(1, page-2)
	}
}
