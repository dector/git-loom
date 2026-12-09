package gitbackend

import (
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

func TestUpstreamStatusUsesCachedRefs(t *testing.T) {
	repo, err := git.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	signature := &object.Signature{Name: "Test", Email: "test@example.com", When: time.Unix(1, 0).UTC()}
	commit := func(message string, parents ...plumbing.Hash) plumbing.Hash {
		t.Helper()
		hash, err := worktree.Commit(message, &git.CommitOptions{
			Author: signature, Committer: signature, Parents: parents, AllowEmptyCommits: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	base := commit("base")
	local := commit("second local commit", commit("first local commit", base))
	upstream := commit("upstream commit", base)
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(head.Name(), local)); err != nil {
		t.Fatal(err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Branches[head.Name().Short()] = &config.Branch{
		Name: head.Name().Short(), Remote: "origin", Merge: plumbing.NewBranchReferenceName("main"),
	}
	cfg.Remotes["origin"] = &config.RemoteConfig{
		Name: "origin", URLs: []string{"offline://invalid/repo"},
		Fetch: []config.RefSpec{"+refs/heads/*:refs/remotes/cached/*"},
	}

	status, err := UpstreamStatus(t.Context(), repo, cfg)
	if err != nil || status != (TrackingStatus{}) {
		t.Fatalf("before caching upstream: got %+v, %v; want unknown status", status, err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/remotes/cached/main", upstream)); err != nil {
		t.Fatal(err)
	}
	status, err = UpstreamStatus(t.Context(), repo, cfg)
	want := TrackingStatus{Ahead: 2, Behind: 1, Known: true}
	if err != nil || status != want {
		t.Fatalf("after caching upstream: got %+v, %v; want %+v", status, err, want)
	}
}
