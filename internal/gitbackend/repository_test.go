package gitbackend

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/dector/git-loom/internal/history"
	"github.com/dector/git-loom/pkg/vcp"
)

func TestLocalSnapshotReadsPackedHistoryAndCleanStatusConcurrently(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is needed to pack the test repository")
	}
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("nested", "file.txt")
	if err := os.WriteFile(filepath.Join(dir, path), []byte("unchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add(filepath.ToSlash(path)); err != nil {
		t.Fatal(err)
	}
	id, err := wt.Commit("initial", &git.CommitOptions{
		Author: &object.Signature{Name: "Test", Email: "test@example.org", When: time.Unix(1, 0).UTC()},
	})
	if err != nil {
		t.Fatal(err)
	}
	pack := exec.CommandContext(t.Context(), gitPath, "-C", dir, "repack", "-ad")
	if output, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("pack test repository: %v\n%s", err, output)
	}
	loose := id.String()
	if _, err := os.Stat(filepath.Join(dir, ".git", "objects", loose[:2], loose[2:])); !os.IsNotExist(err) {
		t.Fatalf("expected HEAD to exist only in the pack, stat loose object: %v", err)
	}

	snapshot, err := openLocalRepo(t.Context(), dir, vcp.GitOperations{})
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.History.Close()
	if snapshot.History.(*History).repo == snapshot.Files.(*FileReader).repo {
		t.Fatal("history and working files share a go-git handle")
	}
	type historyResult struct {
		page history.Page
		err  error
	}
	historyDone := make(chan historyResult, 1)
	go func() {
		page, err := snapshot.History.Next(t.Context())
		historyDone <- historyResult{page, err}
	}()
	files, filesErr := snapshot.Files.ChangedFiles(t.Context(), "")
	result := <-historyDone
	if result.err != nil || len(result.page.Commits) != 1 || result.page.Commits[0].ID != id.String() {
		t.Fatalf("read packed history: %+v, %v", result.page, result.err)
	}
	if filesErr != nil || len(files) != 0 {
		t.Fatalf("expected a clean worktree, got %+v, %v", files, filesErr)
	}
}
