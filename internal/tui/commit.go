package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/go-git/go-billy/v5"
	git "github.com/go-git/go-git/v5"
)

const commitDraftPath = "gitloom/commit-message"

type commitResultMsg struct {
	started       time.Time
	hash          string
	err, draftErr error
}

func draftFilesystem(repo *git.Repository) (billy.Filesystem, error) {
	storage, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil, fmt.Errorf("repository has no draft filesystem")
	}
	return storage.Filesystem(), nil
}

func readCommitDraft(repo *git.Repository) (string, error) {
	fs, err := draftFilesystem(repo)
	if err != nil {
		return "", err
	}
	file, err := fs.Open(commitDraftPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	return string(data), err
}

func saveCommitDraft(repo *git.Repository, text string) error {
	fs, err := draftFilesystem(repo)
	if err != nil {
		return err
	}
	if text == "" {
		err = fs.Remove(commitDraftPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err = fs.MkdirAll("gitloom", 0700); err != nil {
		return err
	}
	// Rename a complete file so an interrupted save cannot truncate the draft.
	file, err := fs.TempFile("gitloom", "commit-message-")
	if err != nil {
		return err
	}
	name := file.Name()
	defer fs.Remove(name)
	_, writeErr := file.Write([]byte(text))
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return fs.Rename(name, commitDraftPath)
}

func (m *Model) openCommit(all bool) tea.Cmd {
	m.commitOpen, m.commitConfirm, m.commitAll = true, all, all
	m.commitError = ""
	m.prefix, m.pendingG = "", [3]bool{}
	if !m.commitDraftLoaded {
		text, err := readCommitDraft(m.history.repo)
		if err != nil {
			m.commitError = "Read draft: " + err.Error()
		} else {
			m.commitDraft = []rune(normalizeCommitText(text))
			m.commitCursor = len(m.commitDraft)
			m.commitDraftLoaded = true
		}
	}
	m.commitFilesOffset = 0
	return m.loadCommitFiles()
}

func normalizeCommitText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (m *Model) insertCommitText(text string) {
	text = normalizeCommitText(text)
	insert := []rune(text)
	draft := make([]rune, 0, len(m.commitDraft)+len(insert))
	draft = append(draft, m.commitDraft[:m.commitCursor]...)
	draft = append(draft, insert...)
	draft = append(draft, m.commitDraft[m.commitCursor:]...)
	m.commitDraft = draft
	m.commitCursor += len(insert)
	m.commitError = ""
}

func (m *Model) handleCommitKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.gitRunning {
		return nil
	}
	if key == "esc" {
		if err := saveCommitDraft(m.history.repo, string(m.commitDraft)); err != nil {
			m.commitError = "Save draft: " + err.Error()
			return nil
		}
		m.commitOpen = false
		return nil
	}
	if m.commitConfirm {
		switch key {
		case "y", "Y", "enter":
			m.commitConfirm = false
		case "n", "N":
			m.commitOpen = false
		}
		return nil
	}
	switch key {
	case "ctrl+c":
		if len(m.commitDraft) > 0 {
			m.commitClearedDraft = append([]rune(nil), m.commitDraft...)
			m.commitClearedCursor = m.commitCursor
			m.commitDraft, m.commitCursor = nil, 0
			m.commitError = ""
		}
	case "ctrl+shift+c", "ctrl+shift+C":
		if m.commitClearedDraft != nil {
			m.commitDraft, m.commitCursor = m.commitClearedDraft, m.commitClearedCursor
			m.commitClearedDraft, m.commitClearedCursor = nil, 0
			m.commitError = ""
		}
	case "ctrl+enter":
		if m.commitFilesLoading || m.commitFilesError != "" {
			m.commitError = "File status is not ready. Close and reopen the dialog to retry."
			return nil
		}
		text := strings.TrimSpace(string(m.commitDraft))
		if text == "" || strings.TrimSpace(strings.SplitN(string(m.commitDraft), "\n", 2)[0]) == "" {
			m.commitError = "Write a commit subject on the first line."
			return nil
		}
		if err := saveCommitDraft(m.history.repo, string(m.commitDraft)); err != nil {
			m.commitError = "Save draft: " + err.Error()
			return nil
		}
		m.gitRunning, m.gitAction, m.commitError = true, "commit", ""
		return m.runCommit(text)
	case "enter", "shift+enter", "ctrl+j":
		m.insertCommitText("\n")
	case "pgdown":
		m.commitFilesOffset = min(max(0, len(m.commitFiles)-1), m.commitFilesOffset+1)
	case "pgup":
		m.commitFilesOffset = max(0, m.commitFilesOffset-1)
	case "left":
		m.commitCursor = max(0, m.commitCursor-1)
	case "right":
		m.commitCursor = min(len(m.commitDraft), m.commitCursor+1)
	case "home", "ctrl+a":
		for m.commitCursor > 0 && m.commitDraft[m.commitCursor-1] != '\n' {
			m.commitCursor--
		}
	case "end", "ctrl+e":
		for m.commitCursor < len(m.commitDraft) && m.commitDraft[m.commitCursor] != '\n' {
			m.commitCursor++
		}
	case "up", "down":
		start := m.commitCursor
		for start > 0 && m.commitDraft[start-1] != '\n' {
			start--
		}
		column := m.commitCursor - start
		if key == "up" && start > 0 {
			end := start - 1
			start = end
			for start > 0 && m.commitDraft[start-1] != '\n' {
				start--
			}
			m.commitCursor = min(start+column, end)
		} else if key == "down" {
			end := m.commitCursor
			for end < len(m.commitDraft) && m.commitDraft[end] != '\n' {
				end++
			}
			if end < len(m.commitDraft) {
				start = end + 1
				end = start
				for end < len(m.commitDraft) && m.commitDraft[end] != '\n' {
					end++
				}
				m.commitCursor = min(start+column, end)
			}
		}
	case "backspace", "ctrl+h":
		if m.commitCursor > 0 {
			m.commitDraft = append(m.commitDraft[:m.commitCursor-1], m.commitDraft[m.commitCursor:]...)
			m.commitCursor--
		}
	case "delete":
		if m.commitCursor < len(m.commitDraft) {
			m.commitDraft = append(m.commitDraft[:m.commitCursor], m.commitDraft[m.commitCursor+1:]...)
		}
	default:
		m.insertCommitText(msg.Text)
	}
	return nil
}

func (m Model) runCommit(text string) tea.Cmd {
	repo, all := m.history.repo, m.commitAll
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		result := commitResultMsg{started: time.Now()}
		worktree, err := repo.Worktree()
		if err == nil {
			// The embedded commit API does not finish multi-step Git operations.
			// Leave their parent/state bookkeeping to Git rather than losing it.
			var fs billy.Filesystem
			fs, err = draftFilesystem(repo)
			if err == nil {
				for _, path := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
					if _, statErr := fs.Stat(path); statErr == nil {
						err = fmt.Errorf("finish the active merge, rebase, or cherry-pick with Git before committing here")
						break
					} else if !errors.Is(statErr, os.ErrNotExist) {
						err = statErr
						break
					}
				}
			}
		}
		if err == nil {
			// Never let an unresolved index turn into an accidental merge commit.
			idx, indexErr := repo.Storer.Index()
			err = indexErr
			if err == nil {
				for _, entry := range idx.Entries {
					if entry.Stage != 0 {
						err = fmt.Errorf("resolve conflicts before committing")
						break
					}
				}
			}
			if err == nil {
				hash, commitErr := worktree.Commit(text, &git.CommitOptions{All: all})
				err = commitErr
				if err == nil {
					result.hash = hash.String()
				}
			}
		}
		result.err = err
		if err == nil {
			result.draftErr = saveCommitDraft(repo, "")
		}
		return result
	}
}
