package vcp

import "net/http"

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
	// ReadOnly disables write actions and automatic fetching, even when
	// Operations is set.
	ReadOnly bool
	// Operations is an allowlist. Nil keeps the default of enabling every
	// operation; an empty allowlist enables none.
	Operations *GitOperations
}

func (Local) isGitBackend() {}

// GitOperations controls which actions are available in a local Git view.
type GitOperations struct {
	Stage     bool
	Commit    bool
	Stash     bool
	Push      bool
	Pull      bool
	AutoFetch bool
}

// Remote opens a worktree via a Strand RPC endpoint. The SDK starts read-only
// and enables writes after asynchronous capability discovery.
type Remote struct {
	Endpoint   string
	Worktree   string
	HTTPClient *http.Client // Optional; lets the embedding app provide auth and transport.
	ReadOnly   bool         // Keep all writes disabled, even if the host offers them.
	AutoFetch  bool         // Opt in to automatic fetch if the host permits it.
}

func (Remote) isGitBackend() {}
