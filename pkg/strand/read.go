package strand

import "time"

// RepositoryInfoResult describes the current worktree without exposing its
// filesystem location. Branch is the short branch name, empty for detached
// HEAD. Head is the full commit ID, empty for an unborn branch.
type RepositoryInfoResult struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
}

// HistoryParams starts a history walk or continues it. A cursor is opaque to
// the client and scoped to the caller, worktree, and original walk. A host that
// can no longer continue the same walk returns CodeConflict.
type HistoryParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// HistoryResult is a page in display order. An empty NextCursor ends the walk.
type HistoryResult struct {
	Commits    []HistoryCommit `json:"commits"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

type HistoryCommit struct {
	ID          string    `json:"id"` // Full commit ID.
	Message     string    `json:"message"`
	Refs        []string  `json:"refs"`
	When        time.Time `json:"when"` // Committer time, encoded as RFC 3339.
	IsHead      bool      `json:"is_head"`
	LocalOnly   bool      `json:"local_only"` // Not reachable from cached remote-tracking refs.
	IsBranchTip bool      `json:"is_branch_tip"`

	// Optional plain-text graph rows, without ANSI escapes. Graph marks the
	// commit's lane; Links connects its lanes to the next commit's lanes.
	Graph string `json:"graph,omitempty"`
	Links string `json:"links,omitempty"`
}

// ChangesParams selects the tree to compare. An empty revision compares the
// working tree to HEAD (or an empty tree for an unborn branch). A full commit
// ID compares that commit to its first parent, or to an empty tree for a root.
type ChangesParams struct {
	Revision string `json:"revision,omitempty"`
}

type ChangesResult struct {
	Files []FileChange `json:"files"`
}

type ChangeKind string

const (
	Added    ChangeKind = "A"
	Modified ChangeKind = "M"
	Deleted  ChangeKind = "D"
)

// Paths in Strand are literal UTF-8 filenames relative to the worktree root,
// with slash separators. They are not absolute paths, globs, or Git pathspecs.
type FileChange struct {
	Path   string     `json:"path"`
	Kind   ChangeKind `json:"kind"`
	Staged bool       `json:"staged"` // Whether a working-tree change has a staged component.
}

// DiffParams uses the same revision rules as ChangesParams.
type DiffParams struct {
	Revision string `json:"revision,omitempty"`
	Path     string `json:"path"`
}

type DiffResult struct {
	Patch   string `json:"patch"` // Unified diff; empty when there is no patch to display.
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary"`
}

// CommitPreviewResult describes what a commit would include without changing
// the index or running hooks. An omitted HookCount means it is unavailable.
type CommitPreviewResult struct {
	Files     []CommitFile `json:"files"`
	HookCount *int         `json:"hook_count,omitempty"`
}

type CommitFile struct {
	Path      string `json:"path"`
	Staged    bool   `json:"staged"`
	Unstaged  bool   `json:"unstaged"`
	AutoStage bool   `json:"auto_stage"` // Included when committing all tracked changes.
}

// UpstreamResult gives the current branch's ahead/behind counts. The status
// method uses cached refs only; fetch may update them before counting. Fetch
// can report individual remote outcomes even when some remotes failed.
type UpstreamResult struct {
	Ahead      int                `json:"ahead"`
	Behind     int                `json:"behind"`
	Operations []UpstreamActivity `json:"operations,omitempty"`
}

type UpstreamActivity struct {
	Started time.Time `json:"started"`
	Action  string    `json:"action"`
	Output  string    `json:"output,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}
