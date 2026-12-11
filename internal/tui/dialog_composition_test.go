package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestDialogViewMatchesCanvas(t *testing.T) {
	m := renderFixture()
	m.renderCache = &renderCache{}
	for _, size := range []sizeKey{{160, 44}, {240, 70}, {80, 24}, {30, 14}, {10, 6}, {9, 5}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m.width, m.height = size.width, size.height
			m.commitHooks = 3
			check := func(name string) {
				t.Helper()
				got := m.View()
				baseline := m
				baseline.renderCache = nil
				want := baseline.View()
				// Byte equality verifies that even styled blanks and resets are
				// emitted exactly as before, not merely that the text matches.
				if got.Content != want.Content || !reflect.DeepEqual(got.Cursor, want.Cursor) {
					t.Fatalf("%s: view differs from the original full canvas (cursor %v vs %v)", name, got.Cursor, want.Cursor)
				}
			}
			m.commitOpen = true
			for i, draft := range []string{"Short", "Shorter", "a\tb\nlast line", "界\u0301 👩🏽‍💻 🇵🇱 e\u0301", strings.Repeat("long line 界\n", 20)} {
				m.commitDraft = []rune(draft)
				m.commitCursor = len(m.commitDraft)
				check(fmt.Sprintf("draft %d", i))
			}
			if size.width == 160 && m.renderCache.dialog.cells == nil {
				t.Fatal("normal layout did not use the fast path")
			}
			m.commitConfirm = true
			check("confirmation")
			m.commitConfirm = false
			m.gitRunning = true
			check("busy")
			m.gitRunning = false
			m.commitOpen, m.stashOpen = false, true
			m.stashDraft, m.stashCursor = []rune("stash 界"), 7
			m.stashFiles = m.files
			check("stash")
			m.selected = 1 - m.selected
			m.focus = focusFiles
			check("updated background")
			m.width, m.height = size.width+2, size.height+1
			check("resize with dialog open")
			m.stashOpen = false
			check("closed")
			if m.renderCache.dialog.cells != nil {
				t.Fatal("closed dialog retained the backdrop")
			}
		})
	}
}

func TestDialogCompositionWideBackdropAndFallback(t *testing.T) {
	size := sizeKey{12, 4}
	// The dialog overlaps the second cell of a wide glyph on the left
	// and the first cell of another on the right, with styled blanks too.
	row := dialogBase + "a界   界    " + "\x1b[m"
	behind := strings.Repeat(row+"\n", 3) + row
	var cache dialogBackdrop
	for _, tc := range []struct {
		behind, modal string
		x, y          int
	}{
		{behind, dialogBase + "abcdZ", 2, 1},
		{behind, dialogBase + "xy\t z", 2, 1},
		{behind, dialogBase + " 界  ", 3, 0},
		{behind, "too far right", 3, 0},
		{"not a full backdrop", "abc", 2, 1},
		{behind, dialogBase + "abcdZ", 2, 2},
	} {
		got := composeDialog(&cache, size, tc.behind, tc.modal, tc.x, tc.y)
		want := composeDialogCanvas(size, tc.behind, lipgloss.NewLayer(tc.modal), tc.x, tc.y)
		if got != want {
			t.Errorf("dialog %q at (%d,%d) differs from original:\ngot  %q\nwant %q", tc.modal, tc.x, tc.y, got, want)
		}
	}
}

func BenchmarkDialogTyping(b *testing.B) {
	for _, size := range []sizeKey{{160, 44}, {240, 70}} {
		b.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(b *testing.B) {
			for _, mode := range []string{"Canvas", "Cached", "Cold"} {
				b.Run(mode, func(b *testing.B) {
					m := renderFixture()
					m.width, m.height = size.width, size.height
					m.commitDraft = []rune("Improve renderer performance")
					m.commitCursor = len(m.commitDraft)
					behind := renderLayout(m)
					if mode != "Canvas" {
						m.renderCache = &renderCache{}
					}
					renderCommitDialog(m, behind)
					b.ReportAllocs()
					for b.Loop() {
						m.commitDraft[0] = 'a' + (m.commitDraft[0]-'a'+27)%26
						if mode == "Cold" {
							m.renderCache.dialog = dialogBackdrop{}
						}
						renderCommitDialog(m, behind)
					}
				})
			}
		})
	}
}
