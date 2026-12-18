package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dector/git-loom/internal/history"
	"github.com/dector/git-loom/internal/repository"
	"github.com/dector/git-loom/pkg/vcp"
)

type workingTestReader struct {
	path                    string
	workingLists, workDiffs int
}

func (r *workingTestReader) ChangedFiles(_ context.Context, revision string) ([]vcp.FileChange, error) {
	path := "head.txt"
	if revision == "" {
		r.workingLists++
		path = r.path
		if path == "" {
			return nil, nil
		}
	}
	return []vcp.FileChange{{Path: path, Kind: vcp.Modified}}, nil
}

func (r *workingTestReader) DiffFile(_ context.Context, revision, _ string) (vcp.FileDiff, error) {
	if revision == "" {
		r.workDiffs++
	}
	return vcp.FileDiff{Added: 7}, nil
}

type workingTestHistory struct{}

func (workingTestHistory) Close() {}
func (workingTestHistory) Next(context.Context) (history.Page, error) {
	return history.Page{Done: true, Commits: []history.Commit{{ID: "head", Message: "Head commit"}}}, nil
}

func newWorkingTestModel(t *testing.T, reader *workingTestReader) Model {
	t.Helper()
	m, err := New(t.Context(), func(context.Context) (repository.Snapshot, error) {
		return repository.Snapshot{Files: reader, History: workingTestHistory{}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.cancelView)
	m.width, m.height = 100, 24
	return m
}

func TestCleanWorkingPreviewOmitsLineCounts(t *testing.T) {
	m := newWorkingTestModel(t, &workingTestReader{})
	m, _ = updateWorkingTestModel(m, m.loadWorking()())
	rendered := ansi.Strip(m.View().Content)
	if !strings.Contains(rendered, "No changes") || strings.Contains(rendered, "+0") || strings.Contains(rendered, "-0") {
		t.Fatalf("expected a clean preview without line counts:\n%s", rendered)
	}
}

func TestWorkingPreviewReusesListBeforeStats(t *testing.T) {
	reader := &workingTestReader{path: "working.txt"}
	m := newWorkingTestModel(t, reader)
	m, _ = updateWorkingTestModel(m, m.loadBatch()())
	down, up := tea.KeyPressMsg{Code: 'j', Text: "j"}, tea.KeyPressMsg{Code: 'k', Text: "k"}
	m, loadHead := updateWorkingTestModel(m, down)
	m, loadHeadStats := updateWorkingTestModel(m, loadHead())
	m, _ = updateWorkingTestModel(m, loadHeadStats())
	if !strings.Contains(ansi.Strip(m.View().Content), "head.txt") {
		t.Fatal("expected HEAD file before navigating back")
	}

	// The working list can arrive while HEAD is selected. Leave its diff
	// command unrun to simulate slow diffs without using timers.
	m, loadWorkingStats := updateWorkingTestModel(m, m.loadWorking()())
	if m.filesLoading || m.filesRevision != "head" {
		t.Fatal("working list arrival disturbed the HEAD preview")
	}
	m, cmd := updateWorkingTestModel(m, up)
	if cmd != nil || m.filesLoading || reader.workingLists != 1 || reader.workDiffs != 0 {
		t.Fatal("returning to the working tree should not wait for another command")
	}
	if rendered := ansi.Strip(m.View().Content); !strings.Contains(rendered, "working.txt") || strings.Contains(rendered, "head.txt") {
		t.Fatal("preview did not switch to the working tree in the navigation update")
	}

	workingProcessor := m.fileDiffs
	m, _ = updateWorkingTestModel(m, down)
	m, _ = updateWorkingTestModel(m, loadWorkingStats())
	if m.workingStats.added != 7 || reader.workDiffs != 1 {
		t.Fatal("working stats did not finish while browsing history")
	}
	m, cmd = updateWorkingTestModel(m, up)
	if cmd != nil || m.fileDiffs != workingProcessor || m.files[0].stats.added != 7 {
		t.Fatal("returning to the working tree did not reuse the completed stats and diffs")
	}
}

func TestWorkingPreviewDoesNotShowHeadWhileStartupLoadIsPending(t *testing.T) {
	reader := &workingTestReader{path: "working.txt"}
	m := newWorkingTestModel(t, reader)
	loadWorking := m.loadWorking()

	// History can arrive first. Visit HEAD and return before the working
	// list arrives, without relying on timers or command scheduling.
	m, _ = updateWorkingTestModel(m, m.loadBatch()())
	if !m.selectedWorkingRow() || !m.filesLoading {
		t.Fatal("history arrival changed the startup selection or finished the working load")
	}
	m, loadHead := updateWorkingTestModel(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, loadHeadStats := updateWorkingTestModel(m, loadHead())
	headStats := loadHeadStats()
	if !strings.Contains(ansi.Strip(m.View().Content), "head.txt") {
		t.Fatal("expected HEAD file before navigating back")
	}
	m, _ = updateWorkingTestModel(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if !m.selectedWorkingRow() || !m.filesLoading {
		t.Fatal("expected the working row to be selected and still loading")
	}
	if rendered := ansi.Strip(m.View().Content); strings.Contains(rendered, "head.txt") || strings.Contains(rendered, "No changes") {
		t.Fatal("working row showed HEAD files or a clean tree while still loading")
	}
	m, _ = updateWorkingTestModel(m, headStats)
	if len(m.files) != 0 || !m.filesLoading {
		t.Fatal("late HEAD stats affected the pending working preview")
	}
	m, _ = updateWorkingTestModel(m, loadWorking())
	if rendered := ansi.Strip(m.View().Content); m.filesLoading || !strings.Contains(rendered, "working.txt") || strings.Contains(rendered, "head.txt") {
		t.Fatal("working files did not replace the pending preview")
	}
}

func TestWorkingSnapshotRefreshAndStaging(t *testing.T) {
	reader := &workingTestReader{path: "before.txt"}
	m := newWorkingTestModel(t, reader)
	m, _ = updateWorkingTestModel(m, m.loadBatch()())
	m, loadStats := updateWorkingTestModel(m, m.loadWorking()())
	oldStats := loadStats()
	oldProcessor := m.fileDiffs
	m, _ = updateWorkingTestModel(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = updateWorkingTestModel(m, stagingMsg{processor: oldProcessor, staged: map[string]bool{"before.txt": true}})
	m, _ = updateWorkingTestModel(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if !m.files[0].staged {
		t.Fatal("returning to the working tree lost the staging update")
	}

	reader.path = "after.txt"
	refresh := m.refreshRepository()
	m, _ = updateWorkingTestModel(m, refresh())
	m, _ = updateWorkingTestModel(m, oldStats)
	if m.filesLoading || m.files[0].path != "after.txt" || !m.files[0].stats.pending || m.fileDiffs == oldProcessor {
		t.Fatal("refresh did not replace the working snapshot or accepted obsolete stats")
	}
}

func updateWorkingTestModel(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}
