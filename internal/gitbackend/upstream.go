package gitbackend

import (
	"context"
	"fmt"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
)

type TrackingStatus struct {
	Ahead, Behind int
	Known         bool // A configured upstream was resolved and counted.
}

// UpstreamStatus compares HEAD with its cached upstream ref. It never fetches.
// A detached HEAD or an upstream that cannot be resolved has unknown status.
func UpstreamStatus(ctx context.Context, repo *git.Repository, cfg *config.Config) (TrackingStatus, error) {
	if err := ctx.Err(); err != nil {
		return TrackingStatus{}, err
	}
	head, err := repo.Head()
	if err != nil || !head.Name().IsBranch() {
		return TrackingStatus{}, nil
	}
	branch := cfg.Branches[head.Name().Short()]
	if branch == nil || branch.Remote == "" || branch.Merge == "" {
		return TrackingStatus{}, nil
	}
	upstream, err := UpstreamReference(repo, cfg, branch)
	if err != nil {
		return TrackingStatus{}, nil
	}
	ahead, behind, err := aheadBehind(ctx, repo, head.Hash(), upstream.Hash())
	if err != nil {
		return TrackingStatus{}, err
	}
	return TrackingStatus{Ahead: ahead, Behind: behind, Known: true}, nil
}

// UpstreamReference resolves the configured upstream using local refs only.
func UpstreamReference(repo *git.Repository, cfg *config.Config, branch *config.Branch) (*plumbing.Reference, error) {
	if branch.Remote == "." {
		return repo.Reference(branch.Merge, true)
	}
	remote := cfg.Remotes[branch.Remote]
	if remote == nil {
		return nil, fmt.Errorf("upstream remote %s is not configured", branch.Remote)
	}
	for _, spec := range remote.Fetch {
		if err := spec.Validate(); err != nil {
			return nil, err
		}
		if spec.Match(branch.Merge) {
			return repo.Reference(spec.Dst(branch.Merge), true)
		}
	}
	return nil, fmt.Errorf("no fetch refspec maps upstream %s", branch.Merge)
}

func aheadBehind(ctx context.Context, repo *git.Repository, local, upstream plumbing.Hash) (ahead, behind int, err error) {
	if local == upstream {
		return 0, 0, nil
	}
	shallow, err := repo.Storer.Shallow()
	if err != nil {
		return 0, 0, err
	}
	boundaries := make(map[plumbing.Hash]bool, len(shallow))
	for _, hash := range shallow {
		boundaries[hash] = true
	}
	reachable := func(tip plumbing.Hash) (map[plumbing.Hash]bool, error) {
		seen := make(map[plumbing.Hash]bool)
		queue := []plumbing.Hash{tip}
		for len(queue) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			hash := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if seen[hash] {
				continue
			}
			seen[hash] = true
			if boundaries[hash] {
				continue
			}
			commit, err := repo.CommitObject(hash)
			if err != nil {
				return nil, err
			}
			queue = append(queue, commit.ParentHashes...)
		}
		return seen, nil
	}
	left, err := reachable(local)
	if err != nil {
		return 0, 0, err
	}
	right, err := reachable(upstream)
	if err != nil {
		return 0, 0, err
	}
	for hash := range left {
		if !right[hash] {
			ahead++
		}
	}
	for hash := range right {
		if !left[hash] {
			behind++
		}
	}
	return ahead, behind, nil
}
