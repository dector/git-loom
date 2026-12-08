package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func renderFixture() Model {
	m := Model{width: 160, height: 44, repository: "gitloom", revision: "trunk", done: true, softWrap: true,
		entries: []logEntry{{subject: "· Uncommitted changes"}},
		files:   []fileChange{{path: "internal/tui/layout.go", status: "M"}, {path: "main.go", status: "A"}}, fileRowsDirty: true}
	for i := 0; i < 80; i++ {
		m.entries = append(m.entries, logEntry{hash: fmt.Sprintf("%07d", i), fullHash: fmt.Sprintf("commit-%d", i), subject: "A commit with a short subject", message: "A commit message", graph: "*", when: time.Now().Add(-2 * time.Hour)})
	}
	m.prepareFileRows()
	m.clampDetailsViewport()
	return m
}

func TestLayoutDimensions(t *testing.T) {
	for _, size := range [][2]int{{160, 44}, {240, 70}, {80, 24}, {30, 10}, {30, 8}, {10, 7}, {10, 5}, {5, 7}, {5, 6}, {5, 5}, {4, 4}, {1, 1}} {
		for _, focus := range []panelFocus{focusLog, focusFiles, focusDetails} {
			for _, mode := range []bool{false, true} {
				m := renderFixture()
				m.width, m.height = size[0], size[1]
				m.focus = focus
				m.focusMode = mode
				m.clampDetailsViewport()
				output := renderLayout(m)
				if lipgloss.Height(output) != m.height || lipgloss.Width(output) != m.width {
					t.Errorf("size %v focus %v mode %v: got %dx%d", size, focus, mode, lipgloss.Width(output), lipgloss.Height(output))
				}
				for i, line := range strings.Split(output, "\n") {
					if ansi.StringWidth(line) != m.width {
						t.Errorf("size %v row %d width %d", size, i, ansi.StringWidth(line))
					}
				}
			}
		}
	}
}

func TestLayoutCacheInvalidation(t *testing.T) {
	m := renderFixture()
	m.renderCache = &renderCache{}
	check := func(name string) {
		t.Helper()
		cached := renderLayout(m)
		fresh := m
		fresh.renderCache = nil
		if cached != renderLayout(fresh) {
			t.Fatalf("stale render after %s", name)
		}
	}
	check("initial")
	changes := []struct {
		name  string
		apply func()
	}{
		{"selection", func() { m.selected = 2; m.clampDetailsViewport() }},
		{"scroll", func() { m.selected = 40; m.clampViewport(); m.clampDetailsViewport() }},
		{"stats", func() {
			m.files[0].stats.added = 123
			m.filesGeneration++
			m.fileRowsDirty = true
			m.prepareFileRows()
			m.clampDetailsViewport()
		}},
		{"history append", func() { m.entries = append(m.entries, logEntry{fullHash: "new", subject: "new commit"}) }},
		{"history replacement", func() { m.entries = append([]logEntry(nil), m.entries...); m.entries[1].subject = "replaced" }},
		{"loading", func() { m.loading, m.done = true, false }},
		{"load error", func() { m.loadErr = errors.New("log failed") }},
		{"working stats", func() { m.workingStats.added = 7; m.workingClean = false }},
		{"folder", func() { m.collapsed = map[string]bool{"internal": true}; m.fileRowsDirty = true; m.prepareFileRows() }},
		{"ages", func() { m.entries[m.offset].when = time.Now().Add(-4 * time.Hour) }},
		{"files focus", func() { m.focus = focusFiles; m.clampFilesViewport(); m.clampDetailsViewport() }},
		{"file selection", func() { m.fileSelected = 1 }},
		{"files error", func() { m.filesErr = errors.New("failed"); m.clampDetailsViewport() }},
		{"help", func() { m.helpOpen = true }},
		{"focus mode", func() { m.focusMode = true; m.clampDetailsViewport() }},
		{"resize", func() { m.width = 30; m.height = 10; m.clampViewport(); m.clampDetailsViewport() }},
		{"close help", func() { m.helpOpen = false }},
		{"details", func() { m.focus = focusDetails; m.clampDetailsViewport() }},
		{"diff", func() { m.diffPath = "main.go"; m.diffText = "+new line\n-old line"; m.clampDetailsViewport() }},
		{"wrap", func() { m.softWrap = false; m.clampDetailsViewport() }},
		{"details scroll", func() { m.detailOffset = 1 }},
		{"operations", func() { m.operationsOpen = true; m.clampDetailsViewport() }},
		{"spinner", func() { m.gitRunning = true; m.gitAction = "push"; m.spinnerFrame = 1 }},
		{"error", func() { m.operationError = "failed operation"; m.operationErrorUnread = true }},
		{"prefix", func() { m.prefix = ",g" }},
	}
	for _, change := range changes {
		change.apply()
		check(change.name)
	}
}

func TestUnchangedPanelsReused(t *testing.T) {
	m := renderFixture()
	m.renderCache = &renderCache{}
	before := renderLayout(m)
	top, log, bottom := m.renderCache.top.panel, m.renderCache.log.panel, m.renderCache.bottom.panel
	topKey, logKey, bottomKey := m.renderCache.top.key, m.renderCache.log.key, m.renderCache.bottom.key
	m.files[0].stats.added = 42
	m.filesGeneration++
	m.fileRowsDirty = true
	m.prepareFileRows()
	m.clampDetailsViewport()
	if renderLayout(m) == before {
		t.Fatal("stats did not affect layout")
	}
	if m.renderCache.top.key != topKey || m.renderCache.log.key != logKey || m.renderCache.bottom.key != bottomKey {
		t.Fatal("file stats invalidated unrelated panels")
	}
	for name, pair := range map[string][2]renderedPanel{"top": {top, m.renderCache.top.panel}, "log": {log, m.renderCache.log.panel}, "bottom": {bottom, m.renderCache.bottom.panel}} {
		if &pair[0].rows[0] != &pair[1].rows[0] {
			t.Errorf("%s panel rebuilt on file stats update", name)
		}
	}
	before = renderLayout(m)
	next, _ := m.Update(diffMsg{requestID: m.diffRequestID + 1, text: "discard me"})
	m = next.(Model)
	if renderLayout(m) != before {
		t.Fatal("discarded diff changed layout")
	}
}

func BenchmarkLayout(b *testing.B) {
	for _, scenario := range []string{"unchanged", "navigation", "stats"} {
		b.Run(scenario, func(b *testing.B) {
			m := renderFixture()
			// Update initializes the render cache for models constructed outside New.
			next, _ := m.Update(nil)
			m = next.(Model)
			renderLayout(m)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				switch scenario {
				case "navigation":
					m.selected = 1 + i%30
					m.clampViewport()
					m.clampDetailsViewport()
				case "stats":
					m.files[0].stats.added = i
					m.filesGeneration++
					m.fileRowsDirty = true
					m.prepareFileRows()
					m.clampDetailsViewport()
				}
				renderLayout(m)
			}
		})
	}
}
