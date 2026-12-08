package ui

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/bshelling/ghctrl/internal/rexstatus"
)

const (
	fetchTimeout  = 45 * time.Second
	actionTimeout = 30 * time.Second
	maxBackoff    = 10 * time.Minute
	scopePoll     = time.Second
)

type mode int

const (
	modeList mode = iota
	modeConfirm
	modeInput
	modeDetail
)

type (
	fetchedMsg struct {
		items []Item
		err   error
		at    time.Time
		scope string // Env.Scope value the fetch ran for
	}
	tickMsg       struct{ id int }
	scopeTickMsg  struct{}
	clearFlashMsg struct{ id int }
	actionMsg     struct {
		text    string
		err     error
		refresh bool
	}
)

// Model is the Bubble Tea model for one pane.
type Model struct {
	sec   Section
	env   Env
	scope string // last value of Env.Scope; fetches run for this

	list    list.Model
	input   textarea.Model // message box in the input modal
	view    viewport.Model
	spin    spinner.Model
	mode    mode
	pending *pendingAction

	items    []Item // displayed items (capped at env.MaxItems)
	total    int    // items returned by the last fetch, before capping
	loading  bool
	loaded   bool
	unconfig bool // last fetch returned ErrNotConfigured

	progressOn bool // delegate currently draws the progress-bar line
	lastAt     time.Time
	lastErr    error
	failures   int
	tickID     int
	flash      string
	flashErr   bool
	flashID    int
	modalErr   string // validation message shown inside the modal

	width, height int
}

type pendingAction struct {
	action   Action
	item     Item
	question string // from Action.Confirm; "" if none
}

var (
	footerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	promptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("231")).Background(lipgloss.Color("62")).Padding(0, 1)
)

// styledDelegate is the item delegate with ghctrl's selection colors.
func styledDelegate(showProgress bool) dividerDelegate {
	d := newDividerDelegate(showProgress)
	d.Styles.SelectedTitle = d.Styles.SelectedTitle.Foreground(lipgloss.Color("231")).BorderForeground(lipgloss.Color("62"))
	d.Styles.SelectedDesc = d.Styles.SelectedDesc.Foreground(lipgloss.Color("250")).BorderForeground(lipgloss.Color("62"))
	return d
}

// New builds a pane model.
func New(sec Section, env Env) Model {
	l := list.New(nil, styledDelegate(false), 0, 0)
	l.Title = sec.Title
	l.Styles.Title = titleStyle
	l.SetShowStatusBar(false)
	l.DisableQuitKeybindings() // we own q / ctrl+c so we can clear Rex status
	// Free letters for section actions: list defaults bind g/G and h/l/b/u/f/d.
	l.KeyMap.GoToStart = key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "top"))
	l.KeyMap.GoToEnd = key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "bottom"))
	l.KeyMap.PrevPage = key.NewBinding(key.WithKeys("left", "pgup"), key.WithHelp("←/pgup", "prev page"))
	l.KeyMap.NextPage = key.NewBinding(key.WithKeys("right", "pgdown"), key.WithHelp("→/pgdn", "next page"))

	m := Model{sec: sec, env: env, list: l, input: newMessageBox(), spin: spinner.New(), loading: true}
	m.spin.Spinner = spinner.MiniDot
	m.list.AdditionalShortHelpKeys = m.shortHelp
	m.list.AdditionalFullHelpKeys = m.fullHelp
	if env.Scope != nil {
		m.scope = env.Scope()
	}
	m.list.Title = m.title()
	return m
}

func (m Model) builtinKeys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "details")),
		key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open")),
		key.NewBinding(key.WithKeys("g", "ctrl+r"), key.WithHelp("g/^r", "refresh")),
		key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
	}
}

func (m Model) actionKeys() []key.Binding {
	ks := make([]key.Binding, 0, len(m.sec.Actions))
	for _, a := range m.sec.Actions {
		ks = append(ks, key.NewBinding(key.WithKeys(a.Key), key.WithHelp(a.Key, a.Help)))
	}
	return ks
}

func (m Model) shortHelp() []key.Binding {
	return append(m.builtinKeys()[1:3], m.actionKeys()...)
}

func (m Model) fullHelp() []key.Binding {
	return append(m.builtinKeys(), m.actionKeys()...)
}

// Init starts the first fetch (New sets loading=true).
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetch(), m.spin.Tick, m.watchScope())
}

// watchScope polls Env.Scope; nil when the pane has no scope.
func (m Model) watchScope() tea.Cmd {
	if m.env.Scope == nil {
		return nil
	}
	return tea.Tick(scopePoll, func(time.Time) tea.Msg { return scopeTickMsg{} })
}

// title is the section title, plus the scope's last path element
// ("owner/name" -> "name") when the pane is scoped.
func (m Model) title() string {
	if m.scope == "" {
		return m.sec.Title
	}
	return m.sec.Title + " · " + m.scope[strings.LastIndex(m.scope, "/")+1:]
}

const flashTTL = 6 * time.Second

// setFlash shows a transient footer message and schedules its removal.
func (m *Model) setFlash(text string, isErr bool) tea.Cmd {
	m.flash, m.flashErr = text, isErr
	m.flashID++
	id := m.flashID
	return tea.Tick(flashTTL, func(time.Time) tea.Msg { return clearFlashMsg{id: id} })
}

func (m Model) fetch() tea.Cmd {
	fetch, scope := m.sec.Fetch, m.scope
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(WithScope(context.Background(), scope), fetchTimeout)
		defer cancel()
		items, err := fetch(ctx)
		return fetchedMsg{items: items, err: err, at: time.Now(), scope: scope}
	}
}

func (m *Model) scheduleTick() tea.Cmd {
	m.tickID++
	id := m.tickID
	d := m.env.Interval
	if m.failures > 0 {
		d = min(d<<min(m.failures, 6), maxBackoff)
	}
	jitter := time.Duration(rand.Int63n(int64(d)/5+1)) - d/10 // ±10%
	return tea.Tick(d+jitter, func(time.Time) tea.Msg { return tickMsg{id: id} })
}

func (m *Model) startFetch() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	return tea.Batch(m.fetch(), m.spin.Tick)
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width, max(msg.Height-1, 1))
		m.view.Width, m.view.Height = msg.Width, max(msg.Height-1, 1)
		m.sizeInput()
		return m, nil

	case spinner.TickMsg:
		if !m.loading {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		if msg.id != m.tickID {
			return m, nil
		}
		return m, m.startFetch()

	case scopeTickMsg:
		s := m.env.Scope()
		if s == m.scope {
			return m, m.watchScope()
		}
		// New scope: drop everything about the old one (including a
		// pending action or detail view on one of its items) and fetch
		// now, even if an old-scope fetch is still in flight; its result
		// is discarded below.
		m.scope = s
		m.mode, m.pending, m.flash = modeList, nil, ""
		m.loaded, m.lastErr, m.failures, m.unconfig = false, nil, 0, false
		m.list.ResetFilter()
		m.setItems(nil)
		m.loading = true
		return m, tea.Batch(m.fetch(), m.spin.Tick, m.watchScope())

	case fetchedMsg:
		if msg.scope != m.scope {
			return m, nil // stale: fetched for a previous scope
		}
		m.loading = false
		m.lastAt = msg.at
		if msg.err != nil {
			if errors.Is(msg.err, ErrNotConfigured) {
				m.unconfig, m.loaded, m.lastErr, m.failures = true, true, nil, 0
				m.setItems(nil)
				m.env.Emitter.Emit(rexstatus.Report{State: rexstatus.Idle, Title: m.sec.Title, Msg: "No repos configured"})
				return m, m.scheduleTick()
			}
			m.lastErr = msg.err
			m.failures++
			m.env.Emitter.Emit(errorReport(m.sec, msg.err))
		} else {
			m.lastErr, m.failures, m.loaded, m.unconfig = nil, 0, true, false
			m.setItems(msg.items)
			if m.sec.Status != nil {
				m.env.Emitter.Emit(m.sec.Status(msg.items))
			}
		}
		return m, m.scheduleTick()

	case clearFlashMsg:
		if msg.id == m.flashID && m.mode == modeList {
			m.flash = ""
		}
		return m, nil

	case actionMsg:
		if msg.err != nil {
			return m, m.setFlash(msg.err.Error(), true)
		}
		cmd := m.setFlash(msg.text, false)
		if msg.refresh {
			return m, tea.Batch(cmd, m.startFetch())
		}
		return m, cmd

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m.quit()
		case "ctrl+r":
			// Works in every mode without leaving it; this is also the byte
			// the Rex gh_refresh action types into each pane.
			return m, m.startFetch()
		}
		switch m.mode {
		case modeConfirm:
			return m.updateConfirm(msg)
		case modeInput:
			return m.updateInput(msg)
		case modeDetail:
			return m.updateDetail(msg)
		}
		if m.list.FilterState() == list.Filtering {
			break
		}
		if nm, cmd, ok := m.handleListKey(msg); ok {
			return nm, cmd
		}
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	m.env.Emitter.Clear()
	return m, tea.Quit
}

func (m *Model) setItems(items []Item) {
	var selKey string
	if sel, ok := m.list.SelectedItem().(Item); ok {
		selKey = sel.Key
	}
	m.total = len(items)
	if n := m.env.MaxItems; n > 0 && len(items) > n {
		items = items[:n]
	}
	m.items = items
	// The bar line costs a row per item, so it is only drawn while some
	// displayed item has progress (e.g. Approvals with no deployment gates
	// keeps compact PR rows).
	if want := m.sec.ShowProgress && anyProgress(items); want != m.progressOn {
		m.progressOn = want
		m.list.SetDelegate(styledDelegate(want))
	}
	li := make([]list.Item, len(items))
	for i, it := range items {
		li[i] = it
	}
	m.list.SetItems(li)
	m.list.Title = m.countTitle()
	for i, it := range m.list.VisibleItems() {
		if it.(Item).Key == selKey {
			m.list.Select(i)
			break
		}
	}
}

func anyProgress(items []Item) bool {
	for _, it := range items {
		if it.Progress >= 0 {
			return true
		}
	}
	return false
}

// countTitle is "Title (n)", or "Title (n of total)" when capped.
func (m Model) countTitle() string {
	if m.total > len(m.items) {
		return fmt.Sprintf("%s (%d of %d)", m.title(), len(m.items), m.total)
	}
	return fmt.Sprintf("%s (%d)", m.title(), len(m.items))
}

func (m Model) selected() (Item, bool) {
	it, ok := m.list.SelectedItem().(Item)
	return it, ok
}

func (m Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	k := msg.String()
	switch k {
	case "q":
		nm, cmd := m.quit()
		return nm, cmd, true
	case "g":
		m.flash = ""
		return m, m.startFetch(), true
	case "o":
		it, ok := m.selected()
		if !ok || it.URL == "" {
			return m, nil, true
		}
		open, u := m.env.Open, it.URL
		return m, func() tea.Msg {
			if err := open(u); err != nil {
				return actionMsg{err: fmt.Errorf("open: %w", err)}
			}
			return actionMsg{text: "Opened " + u}
		}, true
	case "enter":
		it, ok := m.selected()
		if !ok {
			return m, nil, true
		}
		m.mode = modeDetail
		m.view.SetContent(lipgloss.NewStyle().Width(max(m.width-1, 20)).Render(detailText(it)))
		m.view.GotoTop()
		return m, nil, true
	}
	for _, a := range m.sec.Actions {
		if a.Key != k {
			continue
		}
		it, ok := m.selected()
		if !ok {
			return m, nil, true
		}
		if !a.applies(it) {
			return m, m.setFlash(fmt.Sprintf("%q doesn't apply to this item", a.Help), true), true
		}
		if a.Exec != nil {
			if c := a.Exec(it); c != nil {
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					if err != nil {
						return actionMsg{err: fmt.Errorf("%s: %w", a.Help, err)}
					}
					return actionMsg{text: "Back from " + a.Help}
				}), true
			}
		}
		p := &pendingAction{action: a, item: it}
		if a.Confirm != nil {
			p.question = a.Confirm(it)
		}
		m.pending, m.modalErr, m.flash = p, "", ""
		switch {
		case a.Input != nil:
			// The message modal doubles as the confirmation: its title is
			// the question, and submitting the message confirms.
			nm, cmd := m.openInput()
			return nm, cmd, true
		case p.question != "":
			m.mode = modeConfirm
			return m, nil, true
		}
		nm, cmd := m.runPending("")
		return nm, cmd, true
	}
	return m, nil, false
}

func (m Model) openInput() (tea.Model, tea.Cmd) {
	in := m.pending.action.Input
	m.mode = modeInput
	m.input.Reset()
	m.input.Placeholder = in.Placeholder
	m.input.SetValue(in.Default)
	m.input.CursorEnd()
	m.sizeInput()
	return m, m.input.Focus()
}

// sizeInput fits the message box inside the modal for the current pane width.
func (m *Model) sizeInput() {
	m.input.SetWidth(modalWidth(m.width) - 4)
	m.input.SetHeight(min(4, max(m.height-12, 1)))
}

// modalTitle is the confirmation question, or "<Action> <target>" when the
// action has none.
func (m Model) modalTitleText() string {
	p := m.pending
	if p.question != "" {
		return p.question
	}
	return strings.ToUpper(p.action.Help[:1]) + p.action.Help[1:] + ": " + ansi.Strip(p.item.Head)
}

// selectedLabel is the pending item's subtitle, for the footer under a modal.
func (m Model) selectedLabel() string {
	return ansi.Strip(m.pending.item.Sub)
}

// modalView renders the confirm or message modal for the pending action.
func (m Model) modalView() string {
	switch m.mode {
	case modeConfirm:
		return renderModal(m.width, m.modalTitleText(), "", m.modalErr,
			keyHint("y", "confirm", "n/esc", "cancel"))
	case modeInput:
		in := m.pending.action.Input
		label := in.Prompt
		if in.Required {
			label += modalSubtle.Render(" (required)")
		}
		body := label + "\n" + m.input.View()
		return renderModal(m.width, m.modalTitleText(), body, m.modalErr,
			keyHint("enter", "submit", "alt+enter", "new line", "esc", "cancel"))
	}
	return ""
}

func (m Model) runPending(input string) (tea.Model, tea.Cmd) {
	p := m.pending
	m.pending, m.mode = nil, modeList
	m.flash, m.flashErr = p.action.Help+"…", false
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
		defer cancel()
		text, err := p.action.Run(ctx, p.item, input)
		return actionMsg{text: text, err: err, refresh: err == nil && !p.action.Local}
	}
}

func (m Model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		return m.runPending("")
	case "n", "N", "esc", "q":
		m.mode, m.pending = modeList, nil
		return m, m.setFlash("Cancelled", false)
	}
	return m, nil
}

func (m Model) updateInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode, m.pending = modeList, nil
		m.input.Blur()
		return m, m.setFlash("Cancelled", false)
	case "enter":
		v := strings.TrimSpace(m.input.Value())
		if v == "" && m.pending.action.Input.Required {
			m.modalErr = "A message is required. Type one, or press esc to cancel."
			return m, nil
		}
		m.input.Blur()
		return m.runPending(v)
	}
	m.modalErr = ""
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) updateDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter", "backspace":
		m.mode = modeList
		return m, nil
	case "o":
		return m.handleKeyAsList(msg)
	}
	var cmd tea.Cmd
	m.view, cmd = m.view.Update(msg)
	return m, cmd
}

func (m Model) handleKeyAsList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	nm, cmd, _ := m.handleListKey(msg)
	return nm, cmd
}

// View renders the pane.
func (m Model) View() string {
	var body string
	switch {
	case m.mode == modeDetail:
		body = m.view.View()
	case !m.loaded && m.lastErr == nil:
		body = titleStyle.Render(m.title()) + "\n\n  " + m.spin.View() + " Loading…"
	case m.unconfig:
		body = titleStyle.Render(m.title()) + "\n\n  " + promptStyle.Render("No repos configured.") + "\n\n  " +
			footerStyle.Render("Add them to ~/.config/ghctrl/config.yaml:") + "\n\n    repos:\n      - owner/name\n\n  " +
			footerStyle.Render("then restart the pane (q, then shift+cmd+g).")
	case m.loaded && len(m.items) == 0:
		body = titleStyle.Render(m.title()+" (0)") + "\n\n  " + footerStyle.Render(m.emptyText())
	case !m.loaded:
		body = titleStyle.Render(m.title()) + "\n\n  " + errStyle.Render(wrapErr(m.lastErr))
	default:
		body = m.list.View()
	}
	h := max(m.height-1, 1)
	body = lipgloss.NewStyle().Height(h).MaxHeight(h).Render(body)
	if m.pending != nil && (m.mode == modeConfirm || m.mode == modeInput) {
		body = overlay(body, m.modalView(), max(m.width, 1), h)
	}
	return lipgloss.JoinVertical(lipgloss.Left, body, m.footer())
}

func (m Model) emptyText() string {
	if m.sec.Empty != "" {
		return m.sec.Empty
	}
	return "Nothing here."
}

func (m Model) footer() string {
	w := max(m.width, 20)
	switch m.mode {
	case modeConfirm, modeInput:
		return footerStyle.Render(truncate(m.pending.action.Help+" · "+m.selectedLabel(), w))
	case modeDetail:
		return footerStyle.Render(truncate("↑/↓ scroll · o open · esc back", w))
	}
	if m.flash != "" {
		st := okStyle
		if m.flashErr {
			st = errStyle
		}
		return st.Render(truncate(m.flash, w))
	}
	var parts []string
	if m.loading {
		parts = append(parts, m.spin.View()+" refreshing")
	} else if !m.lastAt.IsZero() {
		parts = append(parts, "updated "+m.lastAt.Format("15:04:05"))
	}
	if r := m.env.RateRemaining; r != nil {
		if n := r(); n >= 0 {
			parts = append(parts, fmt.Sprintf("api %d", n))
		}
	}
	line := footerStyle.Render(strings.Join(parts, " · "))
	if m.lastErr != nil && m.loaded {
		line += " " + errStyle.Render(truncate("⚠ "+m.lastErr.Error(), max(w-lipgloss.Width(line)-1, 10)))
	}
	return line
}

func detailText(it Item) string {
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(it.Title()))
	b.WriteString("\n")
	if it.Sub != "" {
		b.WriteString(footerStyle.Render(it.Sub) + "\n")
	}
	if it.URL != "" {
		b.WriteString(footerStyle.Render(it.URL) + "\n")
	}
	if it.Body != "" {
		b.WriteString("\n" + it.Body + "\n")
	}
	return b.String()
}

func errorReport(sec Section, err error) rexstatus.Report {
	r := rexstatus.Report{State: rexstatus.Error, Title: sec.Title, Msg: truncate(err.Error(), 120)}
	if isAuthErr(err) {
		r.State, r.Kind = rexstatus.Blocked, rexstatus.Auth
	}
	return r
}

func isAuthErr(err error) bool {
	var he *api.HTTPError
	if errors.As(err, &he) && he.StatusCode == 401 {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "401") || strings.Contains(s, "Bad credentials") || strings.Contains(s, "gh auth login")
}

func wrapErr(err error) string {
	msg := err.Error()
	if isAuthErr(err) {
		msg += "\n\n  Run: gh auth login"
	}
	return msg + "\n\n  Retrying with backoff · g to retry now · q to quit"
}

func truncate(s string, w int) string {
	if w <= 1 || lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
