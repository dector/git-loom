package gitbackend

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-git/gcfg"
	"github.com/go-git/go-billy/v5"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	format "github.com/go-git/go-git/v5/plumbing/format/config"
	"github.com/go-git/go-git/v5/storage"
)

// networkConfigStorage keeps effective configuration strictly in memory. All
// object/reference operations still use the real repository storage.
type networkConfigStorage struct {
	storage.Storer
	effective *config.Config
}

func (s *networkConfigStorage) Config() (*config.Config, error) {
	data, err := s.effective.Marshal()
	if err != nil {
		return nil, err
	}
	return config.ReadConfig(bytes.NewReader(data))
}

func (s *networkConfigStorage) SetConfig(c *config.Config) error {
	data, err := c.Marshal()
	if err != nil {
		return err
	}
	copy, err := config.ReadConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	s.effective = copy
	return nil
}

// openNetworkRepository discovers .git and overlays system, XDG, global and
// local configuration, expanding includes in their original order.
func openNetworkRepository(directory string) (*git.Repository, error) {
	repo, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true})
	if err != nil {
		return nil, err
	}
	fs, err := repositoryFilesystem(repo)
	if err != nil {
		return nil, err
	}
	effective, err := effectiveGitConfig(repo, fs)
	if err != nil {
		return nil, err
	}
	repo.Storer = &networkConfigStorage{Storer: repo.Storer, effective: effective}
	return repo, nil
}

func commonGitDir(gitdir string) (string, error) {
	common, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if os.IsNotExist(err) {
		return gitdir, nil
	}
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(common))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(gitdir, dir)
	}
	return dir, nil
}

func effectiveGitConfig(repo *git.Repository, fs billy.Filesystem) (*config.Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	loader := networkConfigLoader{raw: &format.Config{}, home: home, gitdir: filepath.ToSlash(fs.Root())}
	if real, e := filepath.EvalSymlinks(fs.Root()); e == nil {
		loader.realGitdir = filepath.ToSlash(real)
	}
	if head, e := repo.Reference(plumbing.HEAD, false); e == nil && head.Type() == plumbing.SymbolicReference && head.Target().IsBranch() {
		loader.branch = head.Target().Short()
	}
	if value := os.Getenv("GIT_CONFIG_NOSYSTEM"); value == "" || value == "0" || strings.EqualFold(value, "false") {
		name := os.Getenv("GIT_CONFIG_SYSTEM")
		if name == "" {
			name = "/etc/gitconfig"
		}
		if err := loader.file(name, 0); err != nil {
			return nil, err
		}
	}
	if name, ok := os.LookupEnv("GIT_CONFIG_GLOBAL"); ok {
		if name != "" {
			if err := loader.file(name, 0); err != nil {
				return nil, err
			}
		}
	} else {
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		for _, name := range []string{filepath.Join(xdg, "git", "config"), filepath.Join(home, ".gitconfig")} {
			if err := loader.file(name, 0); err != nil {
				return nil, err
			}
		}
	}
	// In a linked worktree, config lives in the common directory; relative
	// includes must be resolved from there, not the worktree's git directory.
	common, err := commonGitDir(fs.Root())
	if err != nil {
		return nil, err
	}
	localName := filepath.Join(common, "config")
	local, err := fs.Open("config")
	if err != nil {
		return nil, err
	}
	err = loader.read(local, localName, 0)
	local.Close()
	if err != nil {
		return nil, err
	}
	if v := loader.raw.Section("extensions").Option("worktreeConfig"); strings.EqualFold(v, "true") || v == "1" {
		if err := loader.file(filepath.Join(fs.Root(), "config.worktree"), 0); err != nil {
			return nil, err
		}
	}
	if os.Getenv("GIT_CONFIG_PARAMETERS") != "" {
		return nil, fmt.Errorf("GIT_CONFIG_PARAMETERS is unsupported; use GIT_CONFIG_COUNT/KEY/VALUE instead")
	}
	if count := os.Getenv("GIT_CONFIG_COUNT"); count != "" {
		n, err := strconv.Atoi(count)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid GIT_CONFIG_COUNT %q", count)
		}
		for i := 0; i < n; i++ {
			key, ok := os.LookupEnv(fmt.Sprintf("GIT_CONFIG_KEY_%d", i))
			value, vok := os.LookupEnv(fmt.Sprintf("GIT_CONFIG_VALUE_%d", i))
			first, last := strings.IndexByte(key, '.'), strings.LastIndexByte(key, '.')
			if !ok || !vok || first <= 0 || last == len(key)-1 {
				return nil, fmt.Errorf("invalid GIT_CONFIG_KEY/VALUE_%d", i)
			}
			section, subsection, option := key[:first], "", key[last+1:]
			if first != last {
				subsection = key[first+1 : last]
			}
			if strings.EqualFold(section, "include") || strings.EqualFold(section, "includeIf") {
				return nil, fmt.Errorf("environment config includes are unsupported")
			}
			loader.raw.AddOption(section, subsection, option, value)
		}
	}
	var encoded bytes.Buffer
	if err := format.NewEncoder(&encoded).Encode(loader.raw); err != nil {
		return nil, err
	}
	effective, err := config.ReadConfig(&encoded)
	if err != nil {
		return nil, fmt.Errorf("effective git config: %w", err)
	}
	return effective, nil
}

type networkConfigLoader struct {
	raw                              *format.Config
	home, gitdir, realGitdir, branch string
}

func (l *networkConfigLoader) file(name string, depth int) error {
	f, err := os.Open(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("git config %s: %w", name, err)
	}
	defer f.Close()
	return l.read(f, name, depth)
}

func (l *networkConfigLoader) read(r io.Reader, name string, depth int) error {
	if depth > 10 {
		return fmt.Errorf("git config include depth exceeded at %s", name)
	}
	err := gcfg.ReadWithCallback(r, func(section, subsection, key, value string, _ bool) error {
		if key == "" {
			return nil
		}
		if strings.EqualFold(section, "include") || strings.EqualFold(section, "includeIf") {
			if !strings.EqualFold(key, "path") {
				return nil
			}
			if strings.EqualFold(section, "includeIf") {
				match, err := l.condition(subsection, name)
				if err != nil {
					return err
				}
				if !match {
					return nil
				}
			}
			filename, err := networkExpandHome(value, l.home)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(filename) {
				filename = filepath.Join(filepath.Dir(name), filename)
			}
			return l.file(filename, depth+1)
		}
		l.raw.AddOption(section, subsection, key, value)
		return nil
	})
	if err != nil {
		return fmt.Errorf("git config %s: %w", name, err)
	}
	return nil
}

func networkExpandHome(value, home string) (string, error) {
	if value == "~" {
		return home, nil
	}
	if strings.HasPrefix(value, "~/") {
		return filepath.Join(home, value[2:]), nil
	}
	if strings.HasPrefix(value, "~") {
		return "", fmt.Errorf("unsupported home expansion %q", value)
	}
	return value, nil
}

func (l *networkConfigLoader) condition(condition, filename string) (bool, error) {
	kind, pattern, ok := strings.Cut(condition, ":")
	if !ok {
		return false, fmt.Errorf("unsupported git includeIf condition %q", condition)
	}
	switch kind {
	case "gitdir", "gitdir/i":
		var err error
		pattern, err = networkExpandHome(pattern, l.home)
		if err != nil {
			return false, err
		}
		if strings.HasPrefix(pattern, "./") {
			pattern = filepath.ToSlash(filepath.Join(filepath.Dir(filename), pattern[2:]))
		}
		if !strings.HasPrefix(pattern, "/") {
			pattern = "**/" + pattern
		}
		if strings.HasSuffix(pattern, "/") {
			pattern += "**"
		}
		candidates := []string{l.gitdir, l.realGitdir}
		for _, candidate := range candidates {
			p := pattern
			if kind == "gitdir/i" {
				p, candidate = strings.ToLower(p), strings.ToLower(candidate)
			}
			match, err := networkWildmatch(p, candidate)
			if err != nil {
				return false, err
			}
			if candidate != "" && match {
				return true, nil
			}
		}
		return false, nil
	case "onbranch":
		if strings.HasSuffix(pattern, "/") {
			pattern += "**"
		}
		match, err := networkWildmatch(pattern, l.branch)
		return l.branch != "" && match, err
	default:
		return false, fmt.Errorf("unsupported git includeIf condition %q", condition)
	}
}

// Git's ** matches entire directory components, unlike path.Match's *.
func networkWildmatch(pattern, value string) (bool, error) {
	patterns, values := strings.Split(pattern, "/"), strings.Split(value, "/")
	for _, p := range patterns {
		if p != "**" {
			if _, err := path.Match(p, ""); err != nil {
				return false, fmt.Errorf("invalid includeIf pattern %q: %w", pattern, err)
			}
		}
	}
	var match func(int, int) bool
	match = func(p, v int) bool {
		if p == len(patterns) {
			return v == len(values)
		}
		if patterns[p] == "**" {
			for i := v; i <= len(values); i++ {
				if match(p+1, i) {
					return true
				}
			}
			return false
		}
		if v == len(values) {
			return false
		}
		yes, _ := path.Match(patterns[p], values[v])
		return yes && match(p+1, v+1)
	}
	return match(0, 0), nil
}
