// Package sidebar is the dashboard's repo picker: a list of the configured
// repos. Picking one writes it to the dashboard's scope file (internal/scope),
// which the four panes watch and refetch for. It makes no API calls.
package sidebar

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/bshelling/ghctrl/internal/scope"
	"github.com/bshelling/ghctrl/internal/ui"
)

var (
	activeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

// Model is the sidebar's Bubble Tea model.
type Model struct {
	group  string
	repos  []string
	active string
	list   list.Model
	err    error

	width, height int
}

// New builds the sidebar for repos, starting on group's current selection
// (or the first repo).
func New(group string, repos []string) Model {
	l := list.New(nil, ui.ItemDelegate(), 0, 0)
	l.Title = "Repos"
	l.Styles.Title = ui.TitleStyle
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.KeyMap.Quit = key.NewBinding(key.WithKeys("q"))
	m := Model{group: group, repos: repos, list: l}
	m.active = scope.Resolve(scope.Read(group), repos)
	m.refresh()
	for i, r := range repos {
		if r == m.active {
			m.list.Select(i)
		}
	}
	return m
}

// Init records the starting selection, so panes started alongside the
// sidebar agree with what it shows (a stale or missing file resolves to
// the first repo).
func (m Model) Init() tea.Cmd {
	if m.active == "" || scope.Read(m.group) == m.active {
		return nil
	}
	group, repo := m.group, m.active
	return func() tea.Msg { return writtenMsg{repo: repo, err: scope.Write(group, repo)} }
}

type writtenMsg struct {
	repo string
	err  error
}

// refresh rebuilds the items so the active repo carries the ● mark.
func (m *Model) refresh() {
	items := make([]list.Item, len(m.repos))
	for i, r := range m.repos {
		owner, name, ok := strings.Cut(r, "/")
		if !ok {
			owner, name = "", r
		}
		it := ui.Item{Key: r, Icon: " ", Head: name, Sub: owner}
		if r == m.active {
			it.Icon = activeStyle.Render("●")
		}
		items[i] = it
	}
	m.list.SetItems(items)
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width, max(msg.Height-1, 1))
		return m, nil
	case writtenMsg:
		m.err = msg.err
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.list.FilterState() != list.Filtering {
			switch msg.String() {
			case "enter", " ":
				it, ok := m.list.SelectedItem().(ui.Item)
				if !ok {
					return m, nil
				}
				m.active = it.Key
				m.refresh()
				m.list.ResetFilter()
				group, repo := m.group, it.Key
				return m, func() tea.Msg { return writtenMsg{repo: repo, err: scope.Write(group, repo)} }
			}
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

// View renders the sidebar.
func (m Model) View() string {
	h := max(m.height-1, 1)
	var body string
	if len(m.repos) == 0 {
		body = ui.TitleStyle.Render("Repos") + "\n\n  " + mutedStyle.Render("No repos configured.\n\n  Add them under repos:\n  in ~/.config/ghctrl/config.yaml")
	} else {
		body = m.list.View()
	}
	body = lipgloss.NewStyle().Height(h).MaxHeight(h).Render(body)
	foot := mutedStyle.Render("enter select · / filter")
	if m.err != nil {
		foot = errStyle.Render("⚠ " + m.err.Error())
	}
	return lipgloss.JoinVertical(lipgloss.Left, body, lipgloss.NewStyle().MaxWidth(max(m.width, 1)).Render(foot))
}
