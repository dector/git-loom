package vcp

import "context"

// FileReader lists changes in an open repository.
type FileReader interface {
	// ChangedFiles lists working-tree changes against HEAD when revision is
	// empty. For a full commit ID, it compares against the first parent or
	// an empty tree for a root commit.
	ChangedFiles(ctx context.Context, revision string) ([]FileChange, error)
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
