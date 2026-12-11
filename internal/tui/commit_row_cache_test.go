package tui

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestCommitRowCacheMatchesUncachedPanel(t *testing.T) {
	m, now := panelFrameFixture()
	m.renderCache = &renderCache{}
	check := func(width, height int, at time.Time) {
		t.Helper()
		got := commitPanelAt(width, height, m, at)
		uncached := m
		uncached.renderCache = nil
		want := commitPanelAt(width, height, uncached, at)
		if got != want {
			assertFrameCells(t, got, want)
			t.Fatal("terminal cells matched but ANSI output changed")
		}
	}

	check(80, 9, now)
	rows := m.renderCache.commitRows.rows
	if len(rows) != 2 || rows[commitRowKey{1, true}].rows[1] == "" {
		t.Fatal("expected cached history, including the selected commit's refs")
	}
	m.selected = 2
	check(80, 9, now)
	m.selected = 1
	check(80, 9, now)
	check(80, 9, now.Add(time.Minute)) // Advance the visible age without changing the snapshot.
	m.offset = 1
	check(80, 3, now) // Show the commit but not its attached ref row.
	check(80, 9, now)
	m.offset, m.selected = 0, 0
	m.workingStats = fileStats{added: 10, removed: 3}
	check(80, 9, now)
	m.workingClean = true
	check(80, 9, now)
	for _, width := range []int{25, 26, 10, 3, 80} {
		check(width, 9, now)
	}
	m.entries = slices.Clone(m.entries)
	m.entries[1].subject = "Refreshed subject"
	m.entries[1].refs = []string{"new branch"}
	check(80, 9, now)
	m.entries = append(m.entries, logEntry{fullHash: "new", subject: "new batch", when: now})
	check(80, 9, now)
}

func TestCommitRowCacheReusesAndReplacesSlots(t *testing.T) {
	var c commitRowCache
	key := commitRowKey{1, false}
	calls := 0
	render := func() [2]string {
		calls++
		return [2]string{fmt.Sprint(calls), "refs"}
	}
	if first := c.get(key, "now", render); c.get(key, "now", render) != first || calls != 1 {
		t.Fatal("identical row missed cache")
	}
	c.get(commitRowKey{1, true}, "now", render)
	c.get(key, "1m ago", render)
	if calls != 3 || len(c.rows) != 2 {
		t.Fatal("selection should get its own variant; an age change should replace the old row")
	}
	for i := 2; i < 3*commitRowSlots; i++ {
		c.get(commitRowKey{i, false}, "now", render)
	}
	if len(c.rows) != commitRowSlots+1 {
		t.Fatalf("cached %d variants, expected %d", len(c.rows), commitRowSlots+1)
	}
	before := calls
	c.get(key, "1m ago", render)
	if calls != before+1 {
		t.Fatal("an entry colliding with the same slot was reused")
	}
}
