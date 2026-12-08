package sidebar

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/bshelling/ghctrl/internal/scope"
	"github.com/bshelling/ghctrl/internal/ui"
)

var repos = []string{"o/app", "o/lib", "p/site"}

func run(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	nm, cmd := m.Update(msg)
	m = nm.(Model)
	if cmd != nil {
		if out := cmd(); out != nil {
			if w, ok := out.(writtenMsg); ok {
				nm, _ = m.Update(w)
				m = nm.(Model)
			}
		}
	}
	return m
}

func selected(m Model) string { return m.list.SelectedItem().(ui.Item).Key }

func TestStartsOnFirstRepoAndRecordsIt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New("g", repos)
	if m.active != "o/app" || selected(m) != "o/app" {
		t.Fatalf("active=%q selected=%q, want o/app", m.active, selected(m))
	}
	if cmd := m.Init(); cmd != nil {
		cmd()
	}
	if got := scope.Read("g"); got != "o/app" {
		t.Errorf("scope file = %q, want o/app", got)
	}
}

func TestStartsOnSavedSelection(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	scope.Write("g", "O/LIB") // resolves case-insensitively
	m := New("g", repos)
	if m.active != "o/lib" || selected(m) != "o/lib" {
		t.Fatalf("active=%q selected=%q, want o/lib", m.active, selected(m))
	}
	if cmd := m.Init(); cmd != nil {
		cmd()
	}
	if got := scope.Read("g"); got != "o/lib" {
		t.Errorf("scope file = %q, want normalized o/lib", got)
	}
}

func TestEnterSelects(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New("g", repos)
	m = run(t, m, tea.WindowSizeMsg{Width: 30, Height: 20})
	m = run(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = run(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = run(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.active != "p/site" {
		t.Fatalf("active = %q, want p/site", m.active)
	}
	if got := scope.Read("g"); got != "p/site" {
		t.Errorf("scope file = %q", got)
	}
	if got := scope.Read("other"); got != "" {
		t.Errorf("other group changed: %q", got)
	}
	if m.err != nil {
		t.Errorf("err = %v", m.err)
	}
	view := m.View()
	if !strings.Contains(view, "site") || !strings.Contains(view, "●") {
		t.Errorf("view lacks active mark:\n%s", view)
	}
}

func TestNoRepos(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New("g", nil)
	if m.Init() != nil {
		t.Error("Init should write nothing without repos")
	}
	m = run(t, m, tea.WindowSizeMsg{Width: 40, Height: 20})
	m = run(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "No repos configured") {
		t.Errorf("missing hint:\n%s", m.View())
	}
}
