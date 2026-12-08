package review

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/ui"
)

// API is the subset of *github.Client the review view needs.
type API interface {
	PRDetail(ctx context.Context, repo string, number int) (github.PRDetail, error)
	PRFiles(ctx context.Context, repo string, number int) ([]github.PRFile, error)
	SetFileViewed(ctx context.Context, prID, path string, viewed bool) error
	SubmitReview(ctx context.Context, repo string, number int, ev github.ReviewEvent, body string) error
}

type tab int

const (
	tabUpdates tab = iota
	tabFiles
)

type focus int

const (
	focusTree focus = iota
	focusDiff
)

// wideMin is the width at which tree and diff sit side by side.
const wideMin = 100

const apiTimeout = 45 * time.Second

type (
	loadedMsg struct {
		detail github.PRDetail
		files  []github.PRFile
		err    error
	}
	reviewedMsg struct {
		text string
		err  error
	}
	viewedMsg struct {
		path   string
		viewed bool
		err    error
	}
	flashDoneMsg struct{ id int }
)

// Model is the full-screen PR review view.
type Model struct {
	api    API
	repo   string
	number int
	open   func(url string) error

	width, height int

	loading bool
	loaded  bool
	err     error
	detail  github.PRDetail
	files   []github.PRFile
	viewed  map[string]bool

	tab        tab
	focus      focus
	narrowDiff bool // narrow layout: diff shown full-width
	wrap       bool

	root    *Node
	rows    []Row
	sel     int
	treeTop int
	parsed  map[string][]DiffLine

	diff    viewport.Model
	updates viewport.Model

	// review modal
	modalEv  github.ReviewEvent // "" = closed
	input    textarea.Model
	modalErr string

	flash    string
	flashErr bool
	flashID  int
}

// New builds the review view. open opens URLs (sys.OpenURL in production).
func New(api API, repo string, number int, open func(string) error) Model {
	return Model{
		api: api, repo: repo, number: number, open: open,
		loading: true, tab: tabFiles,
		viewed: map[string]bool{}, parsed: map[string][]DiffLine{},
		input: ui.NewMessageBox(),
	}
}

// Init fetches the PR.
func (m Model) Init() tea.Cmd { return m.load() }

func (m Model) load() tea.Cmd {
	api, repo, n := m.api, m.repo, m.number
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
		defer cancel()
		var (
			files    []github.PRFile
			filesErr error
			done     = make(chan struct{})
		)
		go func() {
			defer close(done)
			files, filesErr = api.PRFiles(ctx, repo, n)
		}()
		detail, err := api.PRDetail(ctx, repo, n)
		<-done
		return loadedMsg{detail: detail, files: files, err: errors.Join(err, filesErr)}
	}
}

func (m *Model) setFlash(text string, isErr bool) tea.Cmd {
	m.flash, m.flashErr = text, isErr
	m.flashID++
	id := m.flashID
	return tea.Tick(6*time.Second, func(time.Time) tea.Msg { return flashDoneMsg{id: id} })
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(ui.ModalWidth(m.width) - 4)
		m.input.SetHeight(min(5, max(m.height-12, 1)))
		m.layout()
		return m, nil

	case loadedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			if !m.loaded {
				return m, nil
			}
			return m, m.setFlash("Refresh failed: "+msg.err.Error(), true)
		}
		m.err, m.loaded = nil, true
		m.detail, m.files = msg.detail, msg.files
		m.viewed = map[string]bool{}
		for p, v := range msg.detail.Viewed {
			m.viewed[p] = v
		}
		m.parsed = map[string][]DiffLine{}
		prevPath := m.selectedPath()
		m.root = BuildTree(m.files)
		m.rows = Flatten(m.root)
		m.sel = m.indexOfPath(prevPath)
		if prevPath == "" {
			if fr := FileRows(m.rows); len(fr) > 0 {
				m.sel = fr[0]
			}
		}
		m.layout()
		return m, nil

	case reviewedMsg:
		if msg.err != nil {
			return m, m.setFlash(msg.err.Error(), true)
		}
		m.loading = true
		return m, tea.Batch(m.setFlash(msg.text, false), m.load())

	case viewedMsg:
		if msg.err != nil {
			m.viewed[msg.path] = !msg.viewed // revert optimistic toggle
			return m, m.setFlash("Couldn't update viewed state: "+msg.err.Error(), true)
		}
		return m, nil

	case flashDoneMsg:
		if msg.id == m.flashID {
			m.flash = ""
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "ctrl+r":
			return m.refresh()
		}
		if m.modalEv != "" {
			return m.updateModal(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m Model) refresh() (tea.Model, tea.Cmd) {
	if m.loading {
		return m, nil
	}
	m.loading = true
	return m, m.load()
}

func (m Model) updateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch k {
	case "q":
		return m, tea.Quit
	case "g":
		return m.refresh()
	case "1":
		m.tab = tabUpdates
		m.layout()
		return m, nil
	case "2":
		m.tab = tabFiles
		m.layout()
		return m, nil
	case "o":
		return m, m.openURL()
	case "a":
		return m.openModal(github.Approve)
	case "c":
		return m.openModal(github.RequestChanges)
	case "r":
		return m.openModal(github.Comment)
	}
	if !m.loaded {
		if k == "esc" {
			return m, tea.Quit
		}
		return m, nil
	}
	if m.tab == tabUpdates {
		if k == "esc" {
			return m, tea.Quit
		}
		var cmd tea.Cmd
		m.updates, cmd = m.updates.Update(msg)
		return m, cmd
	}
	return m.updateFiles(msg)
}

func (m Model) updateFiles(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	// Keys that work from either focus.
	switch k {
	case "n":
		m.stepFile(1)
		return m, nil
	case "p":
		m.stepFile(-1)
		return m, nil
	case "x":
		return m.toggleViewed()
	case "w":
		m.wrap = !m.wrap
		m.loadDiff(false)
		return m, nil
	}

	if m.focus == focusDiff {
		switch k {
		case "tab", "shift+tab":
			m.focus, m.narrowDiff = focusTree, false
			m.layout()
			return m, nil
		case "esc", "backspace":
			m.focus, m.narrowDiff = focusTree, false
			m.layout()
			return m, nil
		case "]":
			m.jumpHunk(1)
			return m, nil
		case "[":
			m.jumpHunk(-1)
			return m, nil
		}
		var cmd tea.Cmd
		m.diff, cmd = m.diff.Update(msg)
		return m, cmd
	}

	switch k {
	case "esc":
		return m, tea.Quit
	case "up", "k":
		m.moveSel(-1)
	case "down", "j":
		m.moveSel(1)
	case "pgup":
		m.moveSel(-m.bodyHeight())
	case "pgdown":
		m.moveSel(m.bodyHeight())
	case "home":
		m.moveSel(-len(m.rows))
	case "end":
		m.moveSel(len(m.rows))
	case "left", "h":
		if n := m.selectedNode(); n != nil && n.Dir && n.Expanded {
			m.setExpanded(n, false)
		}
	case "right", "l":
		if n := m.selectedNode(); n != nil && n.Dir && !n.Expanded {
			m.setExpanded(n, true)
		}
	case "enter", " ":
		n := m.selectedNode()
		switch {
		case n == nil:
		case n.Dir:
			m.setExpanded(n, !n.Expanded)
		default:
			m.focus = focusDiff
			m.narrowDiff = m.width < wideMin
			m.layout()
		}
	case "tab":
		if m.width >= wideMin {
			m.focus = focusDiff
		}
	}
	return m, nil
}

// ---- tree helpers ----

func (m Model) selectedNode() *Node {
	if m.sel < 0 || m.sel >= len(m.rows) {
		return nil
	}
	return m.rows[m.sel].Node
}

func (m Model) selectedFile() *github.PRFile {
	if n := m.selectedNode(); n != nil && !n.Dir {
		return n.File
	}
	return nil
}

func (m Model) selectedPath() string {
	if n := m.selectedNode(); n != nil {
		return n.Path
	}
	return ""
}

func (m Model) indexOfPath(path string) int {
	for i, r := range m.rows {
		if r.Node.Path == path {
			return i
		}
	}
	return 0
}

func (m *Model) moveSel(d int) {
	if len(m.rows) == 0 {
		return
	}
	prev := m.sel
	m.sel = min(max(m.sel+d, 0), len(m.rows)-1)
	if m.sel != prev {
		m.loadDiff(true)
	}
	m.scrollTree()
}

func (m *Model) stepFile(d int) {
	fr := FileRows(m.rows)
	if len(fr) == 0 {
		return
	}
	idx := -1
	for i, r := range fr {
		if r == m.sel {
			idx = i
		}
	}
	switch {
	case idx < 0 && d > 0:
		// first file after the current row
		idx = 0
		for i, r := range fr {
			if r > m.sel {
				idx = i
				break
			}
		}
	case idx < 0:
		idx = len(fr) - 1
		for i := len(fr) - 1; i >= 0; i-- {
			if fr[i] < m.sel {
				idx = i
				break
			}
		}
	default:
		idx = min(max(idx+d, 0), len(fr)-1)
	}
	m.sel = fr[idx]
	m.loadDiff(true)
	m.scrollTree()
}

func (m *Model) setExpanded(n *Node, open bool) {
	path := n.Path
	n.Expanded = open
	m.rows = Flatten(m.root)
	m.sel = m.indexOfPath(path)
	m.scrollTree()
}

func (m *Model) scrollTree() {
	h := m.bodyHeight()
	if m.sel < m.treeTop {
		m.treeTop = m.sel
	}
	if m.sel >= m.treeTop+h {
		m.treeTop = m.sel - h + 1
	}
	m.treeTop = max(m.treeTop, 0)
}

func (m Model) toggleViewed() (tea.Model, tea.Cmd) {
	f := m.selectedFile()
	if f == nil || m.detail.ID == "" {
		return m, nil
	}
	v := !m.viewed[f.Path]
	m.viewed[f.Path] = v
	api, id, path := m.api, m.detail.ID, f.Path
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
		defer cancel()
		return viewedMsg{path: path, viewed: v, err: api.SetFileViewed(ctx, id, path, v)}
	}
}

// ---- diff ----

func (m *Model) diffWidth() int {
	if m.width < wideMin {
		return max(m.width, 10)
	}
	return max(m.width-m.treeWidth()-1, 10)
}

func (m Model) treeWidth() int {
	if m.width < wideMin {
		return m.width
	}
	return min(max(m.width*32/100, 28), 48)
}

func (m Model) bodyHeight() int { return max(m.height-5, 1) } // header 2, tabs 1, footer 1, pane title 1

func (m *Model) loadDiff(top bool) {
	f := m.selectedFile()
	w := m.diffWidth()
	switch {
	case f == nil:
		m.diff.SetContent(ui.ModalSubtle.Render("Select a file to see its changes."))
	case f.Patch == "":
		msg := "No inline diff (binary or too large). Press o to open on GitHub."
		if f.Status == "removed" {
			msg = "File removed. " + msg
		}
		m.diff.SetContent(ui.ModalSubtle.Render(msg))
	default:
		lines, ok := m.parsed[f.Path]
		if !ok {
			lines = ParsePatch(f.Patch)
			m.parsed[f.Path] = lines
		}
		m.diff.SetContent(RenderDiff(lines, w, m.wrap))
	}
	if top {
		m.diff.GotoTop()
	}
}

// jumpHunk scrolls to the next/previous "@@" line in the rendered diff.
func (m *Model) jumpHunk(d int) {
	lines := strings.Split(ansi.Strip(m.renderedDiff()), "\n")
	var starts []int
	for i, l := range lines {
		if strings.Contains(l, "@@ ") {
			starts = append(starts, i)
		}
	}
	cur := m.diff.YOffset
	target := -1
	if d > 0 {
		for _, s := range starts {
			if s > cur {
				target = s
				break
			}
		}
	} else {
		for i := len(starts) - 1; i >= 0; i-- {
			if starts[i] < cur {
				target = starts[i]
				break
			}
		}
	}
	if target >= 0 {
		m.diff.SetYOffset(target)
	}
}

func (m Model) renderedDiff() string {
	f := m.selectedFile()
	if f == nil || f.Patch == "" {
		return ""
	}
	return RenderDiff(m.parsed[f.Path], m.diffWidth(), m.wrap)
}

// ---- layout & rendering ----

func (m *Model) layout() {
	h := m.bodyHeight()
	m.diff.Width, m.diff.Height = m.diffWidth(), h
	m.updates.Width, m.updates.Height = max(m.width, 10), h+1
	if m.loaded {
		m.updates.SetContent(m.renderUpdates())
		m.loadDiff(false)
	}
	m.scrollTree()
}

var (
	headTitle   = lipgloss.NewStyle().Bold(true)
	subtle      = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	teal        = lipgloss.AdaptiveColor{Light: "#2f7f7f", Dark: "#5fb3b3"}
	tabActive   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("231")).Background(lipgloss.Color("62")).Padding(0, 1)
	tabInactive = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Padding(0, 1)
	paneTitle   = lipgloss.NewStyle().Foreground(teal).Bold(true)
	sepStyle    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9fb2a6", Dark: "#3d4f46"})
	newBadge    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("16")).Background(teal).Padding(0, 1)
	okText      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#23a04a", Dark: "#9ff0b6"})
	badText     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#c94040", Dark: "#ff9f9f"})
	warnText    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	errLine     = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

// View renders the review view.
func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	if !m.loaded {
		body := fmt.Sprintf("Loading %s#%d…", m.repo, m.number)
		if m.err != nil {
			body = errLine.Render(m.err.Error()) + "\n\n" + subtle.Render("g retry · q close")
		}
		return lipgloss.NewStyle().Padding(1, 2).Render(body)
	}
	header := m.renderHeader()
	tabs := m.renderTabs()
	var body string
	if m.tab == tabUpdates {
		body = m.updates.View()
	} else {
		body = m.renderFiles()
	}
	h := max(m.height-4, 1)
	body = lipgloss.NewStyle().Height(h).MaxHeight(h).Render(body)
	if m.modalEv != "" {
		body = ui.Overlay(body, m.modalView(), m.width, h)
	}
	return strings.Join([]string{header, tabs, body, m.footer()}, "\n")
}

func (m Model) renderHeader() string {
	d := m.detail
	right := checksBadge(d) + "  " + decisionLabel(d.ReviewDecision)
	left := headTitle.Render(fmt.Sprintf("#%d %s", d.Number, d.Title))
	gap := m.width - ansi.StringWidth(right) - 1
	line1 := ansi.Truncate(left, max(gap-1, 10), "…")
	line1 += strings.Repeat(" ", max(m.width-ansi.StringWidth(line1)-ansi.StringWidth(right), 1)) + right
	parts := []string{"@" + d.Author, d.HeadRef + " → " + d.BaseRef,
		fmt.Sprintf("%d files", d.ChangedFiles),
		okText.Render(fmt.Sprintf("+%d", d.Additions)) + " " + badText.Render(fmt.Sprintf("−%d", d.Deletions))}
	if d.IsDraft {
		parts = append(parts, warnText.Render("draft"))
	}
	if m.loading {
		parts = append(parts, subtle.Render("refreshing…"))
	}
	line2 := ansi.Truncate(subtle.Render(strings.Join(parts, " · ")), m.width, "…")
	return ansi.Truncate(line1, m.width, "") + "\n" + line2
}

func checksBadge(d github.PRDetail) string {
	pass, fail, pend := 0, 0, 0
	for _, c := range d.CheckRuns {
		switch c.State {
		case "SUCCESS":
			pass++
		case "FAILURE":
			fail++
		case "PENDING":
			pend++
		}
	}
	switch {
	case fail > 0:
		return badText.Render(fmt.Sprintf("✗ %d failing", fail))
	case pend > 0:
		return warnText.Render(fmt.Sprintf("● %d pending", pend))
	case pass > 0:
		return okText.Render("✓ checks")
	}
	return subtle.Render("no checks")
}

func decisionLabel(s string) string {
	switch s {
	case "APPROVED":
		return okText.Render("approved")
	case "CHANGES_REQUESTED":
		return badText.Render("changes requested")
	case "REVIEW_REQUIRED":
		return warnText.Render("review required")
	}
	return ""
}

func (m Model) renderTabs() string {
	newCount := 0
	for _, it := range m.detail.Timeline {
		if m.isNew(it) {
			newCount++
		}
	}
	upd := "1 Updates"
	if newCount > 0 {
		upd += fmt.Sprintf(" (%d new)", newCount)
	}
	files := fmt.Sprintf("2 Files (%d)", len(m.files))
	render := func(label string, active bool) string {
		if active {
			return tabActive.Render(label)
		}
		return tabInactive.Render(label)
	}
	return render(upd, m.tab == tabUpdates) + " " + render(files, m.tab == tabFiles)
}

func (m Model) isNew(it github.TimelineItem) bool {
	return m.detail.ViewerLastReview.IsZero() || it.At.After(m.detail.ViewerLastReview)
}

func (m Model) renderFiles() string {
	h := m.bodyHeight()
	treeLines := []string{paneTitle.Render("files")}
	for i := m.treeTop; i < len(m.rows) && i < m.treeTop+h; i++ {
		r := m.rows[i]
		viewed := r.Node.File != nil && m.viewed[r.Node.Path]
		treeLines = append(treeLines, RenderTreeRow(r, i == m.sel, viewed, m.treeWidth()))
	}
	diffTitle := "diff"
	if f := m.selectedFile(); f != nil {
		diffTitle = f.Path
		if f.PrevPath != "" && f.PrevPath != f.Path {
			diffTitle = f.PrevPath + " → " + f.Path
		}
	}
	diffFocus := ""
	if m.focus == focusDiff {
		diffFocus = subtle.Render("  (focused)")
	}
	diffLines := append([]string{ansi.Truncate(paneTitle.Render(diffTitle)+diffFocus, m.diffWidth(), "…")},
		strings.Split(m.diff.View(), "\n")...)

	if m.width < wideMin {
		if m.narrowDiff {
			return strings.Join(diffLines, "\n")
		}
		return strings.Join(treeLines, "\n")
	}
	tw := m.treeWidth()
	sep := sepStyle.Render("│")
	n := max(len(treeLines), len(diffLines))
	out := make([]string, 0, n)
	for i := 0; i < n && i < h+1; i++ {
		var t, d string
		if i < len(treeLines) {
			t = treeLines[i]
		}
		if i < len(diffLines) {
			d = diffLines[i]
		}
		if pad := tw - ansi.StringWidth(t); pad > 0 {
			t += strings.Repeat(" ", pad)
		}
		out = append(out, ansi.Truncate(t, tw, "")+sep+d)
	}
	return strings.Join(out, "\n")
}

func (m Model) renderUpdates() string {
	d := m.detail
	w := max(m.width-4, 20)
	var b strings.Builder

	// Checks summary
	pass, fail, pend, other := 0, 0, 0, 0
	var failing []string
	for _, c := range d.CheckRuns {
		switch c.State {
		case "SUCCESS":
			pass++
		case "FAILURE":
			fail++
			failing = append(failing, c.Name)
		case "PENDING":
			pend++
		default:
			other++
		}
	}
	b.WriteString(paneTitle.Render("Checks") + "  ")
	if len(d.CheckRuns) == 0 {
		b.WriteString(subtle.Render("none reported"))
	} else {
		parts := []string{okText.Render(fmt.Sprintf("✓ %d passing", pass))}
		if fail > 0 {
			parts = append(parts, badText.Render(fmt.Sprintf("✗ %d failing", fail)))
		}
		if pend > 0 {
			parts = append(parts, warnText.Render(fmt.Sprintf("● %d pending", pend)))
		}
		if other > 0 {
			parts = append(parts, subtle.Render(fmt.Sprintf("%d skipped/neutral", other)))
		}
		b.WriteString(strings.Join(parts, subtle.Render(" · ")))
		for _, n := range failing {
			b.WriteString("\n    " + badText.Render("✗ "+n))
		}
	}
	b.WriteString("\n\n")

	if d.ViewerLastReview.IsZero() {
		b.WriteString(subtle.Render("You haven't reviewed this PR yet, so everything below is new.") + "\n\n")
	} else {
		b.WriteString(subtle.Render("Your last review: "+d.ViewerLastReview.Local().Format("Jan 2 15:04")+". Newer entries are marked NEW.") + "\n\n")
	}
	if len(d.Timeline) == 0 {
		b.WriteString(subtle.Render("No activity yet."))
	}
	for _, it := range d.Timeline {
		b.WriteString(m.renderTimelineItem(it, w) + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderTimelineItem(it github.TimelineItem, w int) string {
	var icon, what string
	switch it.Kind {
	case github.TimelineCommit:
		icon, what = subtle.Render("●"), fmt.Sprintf("pushed %s %s", shortSHA(it.SHA), it.Headline)
	case github.TimelineForcePush:
		icon, what = warnText.Render("⟳"), "force-pushed "+shortSHA(it.SHA)
	case github.TimelineReview:
		switch it.State {
		case "APPROVED":
			icon, what = okText.Render("✓"), "approved"
		case "CHANGES_REQUESTED":
			icon, what = badText.Render("✗"), "requested changes"
		case "DISMISSED":
			icon, what = subtle.Render("⊘"), "review dismissed"
		default:
			icon, what = lipgloss.NewStyle().Foreground(teal).Render("◆"), "reviewed"
		}
	case github.TimelineComment:
		icon, what = lipgloss.NewStyle().Foreground(teal).Render("✎"), "commented"
	case github.TimelineReviewRequested:
		icon, what = subtle.Render("→"), "requested review from "+it.State
	case github.TimelineReadyForReview:
		icon, what = okText.Render("◎"), "marked ready for review"
	default:
		icon, what = subtle.Render("·"), string(it.Kind)
	}
	actor := it.Actor
	if actor == "" {
		actor = "someone"
	}
	line := icon + " " + headTitle.Render("@"+actor) + " " + what + subtle.Render(" · "+ago(it.At))
	if m.isNew(it) {
		line = newBadge.Render("NEW") + " " + line
	}
	line = ansi.Truncate(line, w+4, "…")
	if body := strings.TrimSpace(it.Body); body != "" {
		wrapped := lipgloss.NewStyle().Width(w - 2).Render(body)
		var ind []string
		for _, l := range strings.Split(wrapped, "\n") {
			ind = append(ind, "    "+l)
		}
		line += "\n" + strings.Join(ind, "\n")
	}
	return line
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func (m Model) footer() string {
	if m.flash != "" {
		st := okText
		if m.flashErr {
			st = errLine
		}
		return ansi.Truncate(st.Render(m.flash), m.width, "…")
	}
	var hint string
	switch {
	case m.modalEv != "":
		hint = "enter submit · alt+enter new line · esc cancel"
	case m.tab == tabUpdates:
		hint = "↑/↓ scroll · 2 files · a approve · c request changes · r comment · o open · g refresh · q close"
	case m.focus == focusDiff:
		hint = "↑/↓ scroll · ]/[ hunk · n/p file · w wrap · x viewed · tab/esc tree · a/c/r review · q close"
	default:
		hint = "↑/↓ move · enter open/expand · ←/→ fold · tab diff · n/p file · x viewed · 1 updates · a/c/r review · o open · q close"
	}
	return ansi.Truncate(subtle.Render(hint), m.width, "…")
}

// ---- review modal ----

func (m Model) openModal(ev github.ReviewEvent) (tea.Model, tea.Cmd) {
	if !m.loaded {
		return m, nil
	}
	m.modalEv, m.modalErr = ev, ""
	m.input.Reset()
	m.input.Placeholder = map[github.ReviewEvent]string{
		github.Approve:        "e.g. LGTM: tested locally",
		github.RequestChanges: "what needs to change",
		github.Comment:        "feedback without approving or blocking",
	}[ev]
	return m, m.input.Focus()
}

func (m Model) modalView() string {
	title := map[github.ReviewEvent]string{
		github.Approve:        "Approve",
		github.RequestChanges: "Request changes on",
		github.Comment:        "Comment on",
	}[m.modalEv]
	label := map[github.ReviewEvent]string{
		github.Approve:        "Approval message",
		github.RequestChanges: "Requested changes",
		github.Comment:        "Review comment",
	}[m.modalEv]
	body := label + ui.ModalSubtle.Render(" (required)") + "\n" + m.input.View()
	return ui.RenderModal(m.width, fmt.Sprintf("%s %s#%d?", title, m.repo, m.number), body, m.modalErr,
		ui.KeyHint("enter", "submit", "alt+enter", "new line", "esc", "cancel"))
}

func (m Model) updateModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modalEv = ""
		m.input.Blur()
		return m, m.setFlash("Cancelled", false)
	case "enter":
		body := strings.TrimSpace(m.input.Value())
		if body == "" {
			m.modalErr = "A message is required. Type one, or press esc to cancel."
			return m, nil
		}
		ev := m.modalEv
		m.modalEv = ""
		m.input.Blur()
		api, repo, n := m.api, m.repo, m.number
		done := map[github.ReviewEvent]string{
			github.Approve: "Approved", github.RequestChanges: "Requested changes on", github.Comment: "Commented on",
		}[ev]
		return m, tea.Batch(m.setFlash("Submitting…", false), func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
			defer cancel()
			err := api.SubmitReview(ctx, repo, n, ev, body)
			return reviewedMsg{text: fmt.Sprintf("%s #%d", done, n), err: err}
		})
	}
	m.modalErr = ""
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// ---- open ----

func (m Model) openURL() tea.Cmd {
	if m.open == nil || m.detail.URL == "" {
		return nil
	}
	u := m.detail.URL
	if m.tab == tabFiles {
		u += "/files"
		if f := m.selectedFile(); f != nil {
			u += "#diff-" + fileAnchor(f.Path)
		}
	}
	open := m.open
	return func() tea.Msg {
		if err := open(u); err != nil {
			return reviewedMsg{err: fmt.Errorf("open: %w", err)}
		}
		return flashDoneMsg{id: -1}
	}
}

// fileAnchor is GitHub's per-file anchor on the PR "Files changed" page:
// the hex SHA-256 of the path.
func fileAnchor(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}
