package gitbackend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	git "github.com/go-git/go-git/v5"
)

// stashPaths takes literal paths relative to the worktree root. Callers must
// expand directories and serialize this operation with other index writes.
func stashPaths(ctx context.Context, directory string, paths []string, message string) (output string, err error) {
	// An empty pathspec would stash the entire worktree.
	if len(paths) == 0 {
		return "", nil
	}
	var pathspec bytes.Buffer
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		if !filepath.IsLocal(path) || strings.ContainsRune(path, '\x00') {
			return "", fmt.Errorf("stash selected paths: invalid worktree-relative path %q", path)
		}
		path = filepath.ToSlash(filepath.Clean(path))
		if path == "." {
			return "", fmt.Errorf("stash selected paths: select individual files, not the worktree root")
		}
		wanted[path] = true
		pathspec.WriteString(path)
		pathspec.WriteByte(0)
	}
	// Read NUL-delimited listings and filter here, rather than passing all
	// selected filenames as argv (which could exceed the OS argument limit).
	filter := func(listing []byte, staged bool) ([]byte, error) {
		var selected bytes.Buffer
		for entry := range bytes.SplitSeq(listing, []byte{0}) {
			path := entry
			if staged {
				_, path, _ = bytes.Cut(entry, []byte{'\t'})
			}
			name := string(path)
			for parent := name; strings.Contains(parent, "/"); {
				parent = parent[:strings.LastIndexByte(parent, '/')]
				if wanted[parent] {
					return nil, fmt.Errorf("stash selected paths: %q is a directory path; select individual files", parent)
				}
			}
			if len(path) != 0 && wanted[name] {
				selected.Write(entry)
				selected.WriteByte(0)
			}
		}
		return selected.Bytes(), nil
	}
	repo, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	})
	if err != nil {
		return "", fmt.Errorf("find repository for stash: %w", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return "", fmt.Errorf("find worktree for stash: %w", err)
	}
	root := worktree.Filesystem.Root()
	for path := range wanted {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("check selected stash path %q: %w", path, err)
		}
		if err == nil && info.IsDir() {
			return "", fmt.Errorf("stash selected paths: %q is a directory; select individual files", path)
		}
	}

	// Use the same on-disk repository/index as go-git, not an index or repository
	// inherited from the launching shell. Also disallow inherited pathspec magic.
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "GIT_INDEX_FILE", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR",
			"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_SHALLOW_FILE",
			"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS":
			continue
		}
		env = append(env, entry)
	}
	run := func(index string, input []byte, args ...string) ([]byte, error) {
		options := []string{"--literal-pathspecs", "-C", root}
		if index != "" {
			// Keep all temporary-index files self-contained, even when the real
			// index uses sharedindex files stored in the repository's gitdir.
			options = append(options, "-c", "core.splitIndex=false")
		}
		cmd := exec.CommandContext(ctx, "git", append(options, args...)...)
		cmd.Env = append([]string(nil), env...)
		if index != "" {
			cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
		}
		cmd.Stdin = bytes.NewReader(input)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			err = errors.Join(err, ctx.Err())
			if detail := strings.TrimSpace(stderr.String()); detail != "" {
				err = fmt.Errorf("%w: %s", err, detail)
			}
			return stdout.Bytes(), err
		}
		return stdout.Bytes(), nil
	}

	unmerged, err := run("", nil, "ls-files", "--unmerged", "-z")
	if err != nil {
		return "", fmt.Errorf("check index before stash: %w", err)
	}
	if len(unmerged) != 0 {
		return "", fmt.Errorf("cannot stash with unmerged index entries; resolve conflicts first")
	}
	entries, err := run("", nil, "ls-files", "--stage", "-z")
	if err != nil {
		return "", fmt.Errorf("read index entries for stash: %w", err)
	}
	selected, err := filter(entries, true)
	if err != nil {
		return "", err
	}

	// Start from HEAD rather than copying the real index: ordinary pathspec
	// stashing otherwise includes ALL staged changes in its index snapshot.
	temporary, err := os.MkdirTemp("", "gitloom-stash-")
	if err != nil {
		return "", fmt.Errorf("create temporary stash index directory: %w", err)
	}
	defer func() {
		// Includes the alternate index's lock if Git was interrupted.
		if cleanupErr := os.RemoveAll(temporary); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary stash index: %w", cleanupErr))
		}
	}()
	index := filepath.Join(temporary, "index")
	if _, err := run(index, nil, "read-tree", "HEAD"); err != nil {
		return "", fmt.Errorf("initialize stash index (an existing HEAD is required): %w", err)
	}
	headEntries, err := run(index, nil, "ls-files", "-z")
	if err != nil {
		return "", fmt.Errorf("read HEAD paths for stash: %w", err)
	}
	headPaths, err := filter(headEntries, false)
	if err != nil {
		return "", err
	}

	indexed := make(map[string]bool)
	for entry := range bytes.SplitSeq(selected, []byte{0}) {
		if tab := bytes.IndexByte(entry, '\t'); tab >= 0 {
			indexed[string(entry[tab+1:])] = true
		}
	}
	// Native stash with an explicit staged-deletion path either rejects it,
	// or (-u) saves a stash then fails cleanup because it no longer matches
	// the index. Reject before mutation; a root-minus-exclusions workaround
	// could also stash unselected files created after enumeration.
	for path := range bytes.SplitSeq(headPaths, []byte{0}) {
		if len(path) != 0 && !indexed[string(path)] {
			return "", fmt.Errorf("cannot stash selected staged deletion %q safely with native Git; unstage it first", path)
		}
	}
	if len(headPaths) != 0 {
		if _, err := run(index, headPaths, "update-index", "--force-remove", "-z", "--stdin"); err != nil {
			return "", fmt.Errorf("clear selected HEAD entries from stash index: %w", err)
		}
	}
	if len(selected) != 0 {
		if _, err := run(index, selected, "update-index", "-z", "--index-info"); err != nil {
			return "", fmt.Errorf("populate selected stash index entries: %w", err)
		}
	}

	args := []string{"stash", "push", "--include-untracked"}
	if strings.TrimSpace(message) != "" {
		args = append(args, "--message", message)
	}
	args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
	stdout, err := run(index, pathspec.Bytes(), args...)
	output = string(stdout)
	if err != nil {
		// Never touch the real index on failure. Native Git may already have
		// saved a stash before a cleanup error; keep its stdout for the caller.
		return output, fmt.Errorf("stash selected paths: %w", err)
	}
	if _, err := run("", pathspec.Bytes(), "reset", "--quiet", "HEAD", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return output, fmt.Errorf("stash finished but resetting selected paths in the original index failed; the saved stash is retained: %w", err)
	}
	return output, nil
}
