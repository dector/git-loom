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

## What’s left

1. **Next: move commit actions behind an optional backend operation.** Keep commit prompts and draft handling in the UI. Move Git-specific commit data and operations out of the model, then do the same for stashes so the snapshot can drop `LocalRepo`. Explicit push and pull still need capability checks too. Keep standalone behavior intact and hide unavailable actions in keybindings and help.
2. **Separate terminal ownership before embedding.** Gitloom still requests the alternate screen and sends `tea.Quit`. An embedded view should let its host own the terminal, signal close without quitting the parent, and cancel outstanding reads when it closes.
3. **Design the remote read API later.** Start with a huddle-scoped changed-files and diff flow. Git’s wire protocol doesn’t expose the worktree or index. History pagination, a server-side diff limit, and a resolvable Go module path still need decisions before publishing or wiring up the integration.

## Verification

The opener refactor is committed as `3cfedad` and the fetch refactor as `d453924`. After the staging change, `go test -race ./... -skip '^TestPanelFrameFullPanelBaseline$'` passed. The skipped terminal-cell baseline is a known pre-existing failure. A CLI check in a temporary repo confirmed that the Files help lists Space, and that Space stages and unstages a modified file without changing its worktree contents.
