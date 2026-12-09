package vcp

import "context"

// FileReader reads changed files and their diffs in an open repository.
type FileReader interface {
	// ChangedFiles lists working-tree changes against HEAD when revision is
	// empty. For a full commit ID, it compares against the first parent or
	// an empty tree for a root commit.
	ChangedFiles(ctx context.Context, revision string) ([]FileChange, error)

	// DiffFile returns a diff for a repository-relative path using the same
	// revision rules as ChangedFiles.
	DiffFile(ctx context.Context, revision, path string) (FileDiff, error)
}

// FileDiff contains a unified patch and its line counts. An empty Patch
// means there is no patch to display.
type FileDiff struct {
	Patch   string
	Added   int
	Removed int
	Binary  bool
}

type ChangeKind string

const (
	Added    ChangeKind = "A"
	Modified ChangeKind = "M"
	Deleted  ChangeKind = "D"
)

type FileChange struct {
	Path   string // Relative to the repository root.
	Kind   ChangeKind
	Staged bool // Whether a working-tree change has a staged component.
}
