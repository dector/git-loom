package gitbackend

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

// networkAuth never invokes ssh or a shell. Explicit identities are exclusive;
// otherwise go-git's default SSH transport may use the agent. Host key checking
// remains go-git's known_hosts checking, with no insecure callback installed.
func networkAuth(repo *git.Repository, remoteURL string) (transport.AuthMethod, error) {
	endpoint, err := transport.NewEndpoint(remoteURL)
	if err != nil {
		return nil, err
	}
	if endpoint.Protocol != "ssh" {
		return nil, nil
	}
	cfg, err := repo.Config()
	if err != nil {
		return nil, err
	}
	command := cfg.Raw.Section("core").Option("sshCommand")
	if override, ok := os.LookupEnv("GIT_SSH_COMMAND"); ok {
		command = override
	} else if override, ok := os.LookupEnv("GIT_SSH"); ok && command == "" {
		// GIT_SSH is a program name, not a command line.
		if filepath.Base(override) != "ssh" {
			return nil, fmt.Errorf("unsupported GIT_SSH program %q", override)
		}
		command = "ssh"
	}
	variant := cfg.Raw.Section("ssh").Option("variant")
	if override, ok := os.LookupEnv("GIT_SSH_VARIANT"); ok {
		variant = override
	}
	if variant != "" && variant != "ssh" && variant != "auto" {
		return nil, fmt.Errorf("unsupported SSH variant %q", variant)
	}
	if command == "" {
		return nil, nil
	}
	words, err := networkSSHWords(command)
	if err != nil {
		return nil, fmt.Errorf("SSH command: %w", err)
	}
	if len(words) == 0 || filepath.Base(words[0]) != "ssh" {
		return nil, fmt.Errorf("unsupported SSH command %q: only ssh is supported", command)
	}
	var identity string
	identitiesOnly := false
	noConfig := false
	for i := 1; i < len(words); i++ {
		word := words[i]
		switch {
		case strings.HasPrefix(word, "-F"):
			value := strings.TrimPrefix(word, "-F")
			if value == "" {
				i++
				if i == len(words) {
					return nil, fmt.Errorf("SSH -F requires a config path")
				}
				value = words[i]
			}
			if value != "/dev/null" {
				return nil, fmt.Errorf("unsupported SSH config path %q: only -F /dev/null is supported", value)
			}
			noConfig = true
		case word == "-i" || strings.HasPrefix(word, "-i"):
			value := strings.TrimPrefix(word, "-i")
			if value == "" {
				i++
				if i == len(words) {
					return nil, fmt.Errorf("SSH -i requires a key path")
				}
				value = words[i]
			}
			if identity != "" {
				return nil, fmt.Errorf("multiple SSH identity files are unsupported")
			}
			if value == "" {
				return nil, fmt.Errorf("SSH identity path is empty")
			}
			identity = value
		case word == "-o" || strings.HasPrefix(word, "-o"):
			value := strings.TrimPrefix(word, "-o")
			if value == "" {
				i++
				if i == len(words) {
					return nil, fmt.Errorf("SSH -o requires an option")
				}
				value = words[i]
			}
			key, val, ok := strings.Cut(value, "=")
			if !ok {
				fields := strings.Fields(value)
				if len(fields) == 2 {
					key, val, ok = fields[0], fields[1], true
				}
			}
			if !ok || !strings.EqualFold(val, "yes") {
				return nil, fmt.Errorf("unsupported SSH option %q: only IdentitiesOnly=yes and BatchMode=yes are supported", value)
			}
			switch strings.ToLower(key) {
			case "identitiesonly":
				identitiesOnly = true
			case "batchmode": // All authentication is already non-interactive.
			default:
				return nil, fmt.Errorf("unsupported SSH option %q", value)
			}
		default:
			return nil, fmt.Errorf("unsupported SSH argument %q", word)
		}
	}
	if identity == "" {
		if identitiesOnly {
			return nil, fmt.Errorf("SSH IdentitiesOnly=yes requires an explicit -i identity file")
		}
		if noConfig {
			return &networkSSHAuth{}, nil
		}
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	identity, err = networkExpandHome(identity, home)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(identity) {
		if wt, e := repo.Worktree(); e == nil {
			identity = filepath.Join(wt.Filesystem.Root(), identity)
		}
	}
	data, err := os.ReadFile(identity)
	if err != nil {
		return nil, fmt.Errorf("SSH identity %s: %w", identity, err)
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		var encrypted *ssh.PassphraseMissingError
		if errors.As(err, &encrypted) {
			return nil, fmt.Errorf("SSH identity %s is encrypted; passphrase prompts are unsupported (use an SSH agent without -i)", identity)
		}
		return nil, fmt.Errorf("SSH identity %s: %w", identity, err)
	}
	user := endpoint.User
	if user == "" {
		user = "git"
	}
	auth := &gitssh.PublicKeys{User: user, Signer: signer}
	if noConfig {
		return &networkSSHAuth{method: auth}, nil
	}
	return auth, nil
}

// networkSSHWords accepts quoting and escaping, but never expands variables,
// substitutions, redirections, pipelines, or other shell expressions.
func networkSSHWords(command string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	escaped, started := false, false
	for _, r := range command {
		if escaped {
			if quote == '"' && r != '"' && r != '\\' && r != '$' && r != '`' {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escaped, started = false, true
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped, started = true, true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
				continue
			}
			if quote == '"' && (r == '$' || r == '`') {
				return nil, fmt.Errorf("shell expansion is unsupported")
			}
			word.WriteRune(r)
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == '\n' || r == '\r':
			return nil, fmt.Errorf("shell command separators are unsupported")
		case unicode.IsSpace(r):
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		case strings.ContainsRune("$`;&|<>()", r):
			return nil, fmt.Errorf("shell expression %q is unsupported", r)
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("unterminated SSH command quote or escape")
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}
