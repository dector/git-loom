package gitbackend

import (
	"errors"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func stageFiles(repo *git.Repository, paths []string, stage bool) (map[string]bool, error) {
	stageErr := setStaging(repo, paths, stage)
	// Refresh staged flags even after a partial failure. The UI can keep its
	// existing HEAD-to-worktree diffs because staging only changes the index.
	worktree, err := repo.Worktree()
	if err != nil {
		return nil, errors.Join(stageErr, err)
	}
	status, err := worktree.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
	if status == nil {
		return nil, errors.Join(stageErr, err)
	}
	staged := make(map[string]bool)
	for path, state := range status {
		if state != nil && isStaged(state.Staging) {
			staged[path] = true
		}
	}
	return staged, errors.Join(stageErr, err)
}

func isStaged(code git.StatusCode) bool {
	return code != git.Unmodified && code != git.Untracked
}

func setStaging(repo *git.Repository, paths []string, stage bool) error {
	if stage {
		worktree, err := repo.Worktree()
		if err != nil {
			return err
		}
		for _, path := range paths {
			if _, err := worktree.Add(path); err != nil {
				return err
			}
		}
		return nil
	}
	var tree *object.Tree
	head, err := repo.Head()
	if err == nil {
		commit, err := repo.CommitObject(head.Hash())
		if err != nil {
			return err
		}
		tree, err = commit.Tree()
		if err != nil {
			return err
		}
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	for _, path := range paths {
		// Remove all conflict stages too. Only the index is changed, never files.
		entries := idx.Entries[:0]
		for _, entry := range idx.Entries {
			if entry.Name != path {
				entries = append(entries, entry)
			}
		}
		idx.Entries = entries
		if tree == nil {
			continue
		}
		entry, err := tree.FindEntry(path)
		if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		restored := idx.Add(path)
		restored.Hash, restored.Mode = entry.Hash, entry.Mode
	}
	return repo.Storer.SetIndex(idx)
}
