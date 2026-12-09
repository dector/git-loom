# Gitloom backend refactor

## What we’re doing and why

We’re separating Gitloom’s Bubble Tea UI from how it opens and reads a repository. The UI should decide what to show and when to reload; the backend should know how to get that data. The current focus is Gitloom itself: keep the standalone CLI working as before while making its read paths easier to reuse. The longer-term motivation is a read-only view of a server-side worktree, as described in PWK’s `EMBED.md`. No PWK integration is part of this refactor so far.

## What’s done

- **Typed source config.** The CLI calls `gitloom.New(vcp.Git{Backend: vcp.Local{Path: directory}})`. Local Git uses `go-git`; no other VCS or backend is implemented.
- **Repository opening.** `gitloom.New` selects a backend and injects an internal `repository.Opener` into the model. Startup and refresh use the same opener. The local backend resolves the path once and still discovers Git from a subdirectory.
- **Changed files and diffs.** `vcp.FileReader` exposes `ChangedFiles` and `DiffFile`. An empty revision selects the working tree; a commit ID selects the diff against its first parent (or an empty tree for a root commit). The backend returns plain file data, unified patches, and line counts. The UI still owns caching, scheduling, and display text. The existing 2 MiB file limit is unchanged.
- **History.** The `go-git` walker is behind an internal `Next(ctx)` / `Close()` interface. The UI keeps its 200-commit batches and existing graph behavior, and rejects late batches from a replaced walker. A test checks that consecutive batches don’t skip or repeat commits.
- **Upstream status and fetch.** `gitbackend.UpstreamStatus` counts ahead and behind from cached refs without network access. Automatic fetch now lives in `gitbackend` (`d453924`). The local backend supplies it and the CLI still fetches at the same times as before. A backend can omit fetch and return cached status only. A test covers missing and diverging cached refs.
- **File-panel staging.** Space delegates to an optional `repository.Stager`. `gitbackend` updates the index and returns plain staged flags, so the UI can update them without rebuilding diffs. The shortcut is inactive and its help entry is hidden when no stager is available.
- **Commit actions (`0b31647`).** `gitbackend` provides commit file status, creation, and draft storage through an optional `repository.Committer`. The UI keeps prompts and draft editing. Without commit support, `c` and `C` are inactive and hidden from help.
- **Selected-file stashing (`2c49ebe`).** The optional `repository.Stasher` wraps the existing native Git stash behavior. Without it, `Insert` and `Shift+S` are inactive and hidden from help. The model and snapshot no longer carry `LocalRepo`.
- **Explicit push and pull.** `gitbackend` provides each through an optional `repository.BranchSync`. Without the corresponding operation, the shortcut is inactive and hidden from help. Refresh help only mentions fetching when automatic fetch is available. The UI no longer imports `go-git` or `gitbackend`.
- **Terminal ownership (`4e1047a`).** The reusable view emits `gitloom.CloseRequestedMsg` and leaves quit and alternate-screen handling to its host. The standalone CLI still enters the alternate screen and restores it on exit.
- **Read cancellation (`5a41c05`).** Closing the view cancels its reads and closes history readers. An embedded host can use `gitloom.NewWithContext` and cancel that context when removing the pane directly. Explicit Git writes are not canceled. In-flight `go-git` calls without context support, such as local status scans and SSH session setup, may finish after close; their results are ignored.

- **Local read-only mode.** `vcp.Local{Path: directory, ReadOnly: true}` keeps history, changed files, diffs, and cached upstream status, without writes or automatic fetch on startup or refresh. The standalone CLI still uses the default writable mode.

## What’s left

- **Embed Gitloom in the PWK TUI on the agent server.** Open the selected huddle’s worktree in local read-only mode. See PWK’s `EMBED.md` for child model wiring. Gitloom still needs a resolvable Go module path before distributing PWK with this dependency.
- **Defer the remote read API** until the PWK TUI needs to run without filesystem access to the worktree. Start with huddle-scoped changed-files and diffs, then decide history pagination and server-side diff limits.

## Verification

The opener refactor is committed as `3cfedad`, fetch as `d453924`, and staging as `9e6c6f7`. After the push/pull change, `go test -race ./... -skip '^TestPanelFrameFullPanelBaseline$'` passed. The skipped terminal-cell baseline is a known pre-existing failure.

CLI checks in temporary repos covered Space staging and unstaging without changing worktree contents; both commit modes and draft save, reopen, and cleanup; stashing only marked files while preserving unrelated staged and untracked files; and push/pull help, a fast-forward pull, and rejection of a local filesystem push.
