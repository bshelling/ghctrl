// Package scope shares the dashboard's selected repo between processes.
//
// Every Zellij pane is its own ghctrl process, so the sidebar writes the
// selection to a small file and the panes watch it. A group names one
// dashboard so two open dashboards don't fight over the selection.
package scope

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultGroup is used when no --group is given (e.g. a lone gh_pane split).
const DefaultGroup = "default"

// Dir is where selection files live: $XDG_STATE_HOME/ghctrl, or
// ~/.local/state/ghctrl.
func Dir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "ghctrl")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "ghctrl")
}

// Path is the selection file for group. The group comes from the command
// line, so anything but [A-Za-z0-9._-] is replaced to keep it a plain
// file name inside Dir.
func Path(group string) string {
	if group == "" {
		group = DefaultGroup
	}
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '_'
	}, group)
	if strings.Trim(safe, ".") == "" {
		safe = DefaultGroup
	}
	return filepath.Join(Dir(), "scope-"+safe)
}

// Write atomically records repo as group's selection.
func Write(group, repo string) error {
	p := Path(group)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".scope-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	if _, err := f.WriteString(repo + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}

// Read returns group's raw selection ("" when unset).
func Read(group string) string {
	b, _ := os.ReadFile(Path(group))
	return strings.TrimSpace(string(b))
}

// Resolve is the selection to use: selected when it is one of repos
// (case-insensitively, matching config's dedup), otherwise the first repo,
// or "" with no repos. The returned value is always spelled as in repos.
func Resolve(selected string, repos []string) string {
	for _, r := range repos {
		if strings.EqualFold(r, selected) {
			return r
		}
	}
	if len(repos) > 0 {
		return repos[0]
	}
	return ""
}

// Watcher reads a group's selection, re-reading the file only when its
// modification time or size changes, so polling it every second is cheap.
type Watcher struct {
	path string

	mu   sync.Mutex
	mod  time.Time
	size int64
	val  string
}

func NewWatcher(group string) *Watcher { return &Watcher{path: Path(group)} }

// Current returns the selection as last written ("" when unset).
func (w *Watcher) Current() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	st, err := os.Stat(w.path)
	if err != nil {
		w.mod, w.size, w.val = time.Time{}, 0, ""
		return ""
	}
	if !st.ModTime().Equal(w.mod) || st.Size() != w.size {
		b, err := os.ReadFile(w.path)
		if err != nil {
			return w.val
		}
		w.mod, w.size, w.val = st.ModTime(), st.Size(), strings.TrimSpace(string(b))
	}
	return w.val
}
