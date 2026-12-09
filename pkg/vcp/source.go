package vcp

// Source configures which version control system to open.
type Source interface {
	isSource()
}

// Git configures a Git repository.
type Git struct {
	Backend GitBackend
}

func (Git) isSource() {}

// GitBackend configures how to open a Git repository.
type GitBackend interface {
	isGitBackend()
}

// Local opens a Git worktree from a filesystem path. Path may point to a
// subdirectory of the worktree.
type Local struct {
	Path string
	// ReadOnly disables Gitloom's write actions and automatic fetching.
	ReadOnly bool
}

func (Local) isGitBackend() {}
