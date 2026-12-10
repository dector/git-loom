package strand

// StageParams selects literal worktree-relative paths to stage or unstage.
// Unstaging changes only the index, not working-tree files.
type StageParams struct {
	Paths []string `json:"paths"`
}

// StageResult reports staged flags for the whole worktree after the operation.
// A missing path in a non-null map is not staged. A null map means the state
// could not be read; an empty object means nothing is staged.
type StageResult struct {
	Staged map[string]bool `json:"staged"`
}

// CommitParams commits the index. AllTracked also stages modifications and
// deletions of tracked files before committing, without adding untracked files.
type CommitParams struct {
	Message    string `json:"message"`
	AllTracked bool   `json:"all_tracked"`
}

type CommitResult struct {
	ID     string `json:"id,omitempty"` // Full ID of the created commit.
	Output string `json:"output,omitempty"`
}

// StashParams stashes only the selected paths, including untracked files at
// those paths. An empty path list does not mean stash the entire worktree.
type StashParams struct {
	Paths   []string `json:"paths"`
	Message string   `json:"message"`
}

// OperationResult carries output from stash, or from pulling or pushing the
// current branch using the host's Git configuration.
type OperationResult struct {
	Output string `json:"output,omitempty"`
}
