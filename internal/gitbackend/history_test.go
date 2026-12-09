package gitbackend

import (
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

func TestHistoryNextContinuesAcrossBatches(t *testing.T) {
	repo, err := git.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, batchSize+3)
	for i := range want {
		signature := &object.Signature{Name: "Test", Email: "test@example.com", When: time.Unix(int64(i)+1, 0).UTC()}
		id, err := worktree.Commit("commit", &git.CommitOptions{
			Author: signature, Committer: signature, AllowEmptyCommits: true,
		})
		if err != nil {
			t.Fatalf("create commit %d: %v", i, err)
		}
		want[len(want)-1-i] = id.String()
	}

	walker := NewHistory(repo)
	t.Cleanup(walker.Close)
	offset := 0
	for _, expected := range []struct {
		count int
		done  bool
	}{{batchSize, false}, {3, true}, {0, true}} {
		page, err := walker.Next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Commits) != expected.count || page.Done != expected.done {
			t.Fatalf("page at %d: got count=%d done=%v, want count=%d done=%v", offset, len(page.Commits), page.Done, expected.count, expected.done)
		}
		for _, commit := range page.Commits {
			if commit.ID != want[offset] {
				t.Fatalf("commit %d: got %s, want %s", offset, commit.ID, want[offset])
			}
			offset++
		}
	}
}
