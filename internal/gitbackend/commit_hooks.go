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
	"syscall"
	"time"

	"github.com/go-git/go-billy/v5"
)

var commitHookNames = [...]string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit"}

type commitHooks struct {
	paths        map[string]string
	root, gitdir string
}

func (c localCommitter) hookCount() (int, error) {
	worktree, err := c.repo.Worktree()
	if err != nil {
		return 0, err
	}
	fs, err := repositoryFilesystem(c.repo)
	if err != nil {
		return 0, err
	}
	hooks, err := c.findCommitHooks(worktree.Filesystem.Root(), fs)
	return len(hooks.paths), err
}

func (c localCommitter) findCommitHooks(root string, fs billy.Filesystem) (commitHooks, error) {
	hooks := commitHooks{root: root, gitdir: fs.Root(), paths: make(map[string]string)}
	cfg, err := effectiveGitConfig(c.repo, fs)
	if err != nil {
		return hooks, err
	}
	var dir string
	core := cfg.Raw.Section("core")
	if core.HasOption("hooksPath") {
		dir = core.Option("hooksPath")
		if strings.HasPrefix(dir, "~") {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return hooks, homeErr
			}
			dir, err = networkExpandHome(dir, home)
			if err != nil {
				return hooks, err
			}
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
	} else {
		common, err := commonGitDir(fs.Root())
		if err != nil {
			return hooks, err
		}
		dir = filepath.Join(common, "hooks")
	}
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		// Git allows a non-directory such as /dev/null to disable hooks.
		return hooks, nil
	}
	if err != nil {
		return hooks, err
	}
	for _, name := range commitHookNames {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return hooks, err
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			hooks.paths[name] = path
		}
	}
	return hooks, nil
}

func (h commitHooks) run(ctx context.Context, output *bytes.Buffer, name string, args ...string) error {
	path := h.paths[name]
	if path == "" {
		return nil
	}
	run := func(program string, args ...string) error {
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Dir = h.root
		cmd.Env = h.environment()
		cmd.Stdout, cmd.Stderr = output, output
		cmd.WaitDelay = time.Second // Don't hang on output pipes held open by children after cancellation.
		return cmd.Run()
	}
	err := run(path, args...)
	if errors.Is(err, syscall.ENOEXEC) {
		// Like Git, allow executable shell scripts without a shebang.
		err = run("/bin/sh", append([]string{path}, args...)...)
	}
	if err != nil {
		return fmt.Errorf("%s hook: %w", name, errors.Join(err, ctx.Err()))
	}
	return nil
}

func (h commitHooks) environment() []string {
	env := os.Environ()
	kept := env[:0]
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_EDITOR",
			"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_SHALLOW_FILE":
			continue
		}
		kept = append(kept, entry)
	}
	return append(kept, "GIT_DIR="+h.gitdir, "GIT_WORK_TREE="+h.root,
		"GIT_INDEX_FILE="+filepath.Join(h.gitdir, "index"), "GIT_EDITOR=:")
}

func (h commitHooks) prepareMessage(ctx context.Context, output *bytes.Buffer, text string) (string, error) {
	if h.paths["prepare-commit-msg"] == "" && h.paths["commit-msg"] == "" {
		return text, nil
	}
	// Use a separate file so hook edits can't overwrite the saved TUI draft.
	file, err := os.CreateTemp(h.gitdir, "gitloom-commit-message-")
	if err != nil {
		return "", err
	}
	path := file.Name()
	defer os.Remove(path)
	_, err = file.WriteString(text + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if err := h.run(ctx, output, "prepare-commit-msg", path, "message"); err != nil {
		return "", err
	}
	if err := h.run(ctx, output, "commit-msg", path); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text = strings.TrimRight(string(data), "\r\n")
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, '\x00') {
		return "", errors.New("commit hooks left an empty or invalid message")
	}
	return text, nil
}
