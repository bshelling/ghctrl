package review

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/bshelling/ghctrl/internal/github"
)

type fakeAPI struct {
	mu       sync.Mutex
	detail   github.PRDetail
	files    []github.PRFile
	viewed   []string
	reviews  []string
	viewErr  error
	loadErr  error
	reviewEv github.ReviewEvent
}

func (f *fakeAPI) PRDetail(context.Context, string, int) (github.PRDetail, error) {
	return f.detail, f.loadErr
}
func (f *fakeAPI) PRFiles(context.Context, string, int) ([]github.PRFile, error) { return f.files, nil }
func (f *fakeAPI) SetFileViewed(_ context.Context, _, path string, v bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v {
		f.viewed = append(f.viewed, "+"+path)
	} else {
		f.viewed = append(f.viewed, "-"+path)
	}
	return f.viewErr
}
func (f *fakeAPI) SubmitReview(_ context.Context, _ string, _ int, ev github.ReviewEvent, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reviewEv = ev
	f.reviews = append(f.reviews, body)
	return nil
}

var patchA = "@@ -1,3 +1,4 @@ func a()\n line1\n-old\n+new\n+added\n line3"

func fixture() *fakeAPI {
	last := time.Now().Add(-2 * time.Hour)
	return &fakeAPI{
		detail: github.PRDetail{
			ID: "PR_1", Number: 1248, Title: "fix(memory): QA findings", URL: "https://github.com/o/r/pull/1248",
			Author: "klangst", HeadRef: "fix/memory", BaseRef: "main", ChangedFiles: 3, Additions: 5, Deletions: 1,
			ReviewDecision: "REVIEW_REQUIRED",
			CheckRuns:      []github.CheckRun{{Name: "lint", State: "SUCCESS"}, {Name: "unit", State: "FAILURE"}},
			Timeline: []github.TimelineItem{
				{Kind: github.TimelineComment, Actor: "sruth", Body: "Can you add a test?", At: time.Now().Add(-time.Hour)},
				{Kind: github.TimelineCommit, Actor: "klangst", SHA: "abcdef1234567", Headline: "fix cap", At: time.Now().Add(-3 * time.Hour)},
			},
			ViewerLastReview: last,
			Viewed:           map[string]bool{"apps/core/b.py": true},
		},
		files: []github.PRFile{
			{Path: "apps/core/a.py", Status: "modified", Additions: 2, Deletions: 1, Patch: patchA},
			{Path: "apps/core/b.py", Status: "added", Additions: 3},
			{Path: "img/logo.png", Status: "modified"}, // binary: no patch
		},
	}
}

// run delivers msg and executes the returned command once (synchronously),
// feeding back load/review/viewed results.
func run(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	nm, cmd := m.Update(msg)
	m = nm.(Model)
	for i := 0; cmd != nil && i < 3; i++ {
		out := execCmd(cmd)
		switch out.(type) {
		case loadedMsg, reviewedMsg, viewedMsg:
			nm, cmd = m.Update(out)
			m = nm.(Model)
		default:
			cmd = nil
		}
	}
	return m
}

// execCmd runs cmd, unwrapping tea.Batch, and returns the first
// interesting message (ticks are skipped via a short timeout).
func execCmd(cmd tea.Cmd) tea.Msg {
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if c == nil {
					continue
				}
				if out := execCmd(c); out != nil {
					switch out.(type) {
					case loadedMsg, reviewedMsg, viewedMsg:
						return out
					}
				}
			}
			return nil
		}
		return msg
	case <-time.After(300 * time.Millisecond):
		return nil
	}
}

func loaded(t *testing.T, api *fakeAPI, w, h int) Model {
	t.Helper()
	m := New(api, "o/r", 1248, nil)
	m = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m = run(t, m, m.load()())
	if !m.loaded {
		t.Fatalf("not loaded: %v", m.err)
	}
	return m
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestWideLayoutShowsTreeAndDiff(t *testing.T) {
	m := loaded(t, fixture(), 140, 30)
	v := ansi.Strip(m.View())
	for _, want := range []string{"#1248 fix(memory): QA findings", "@klangst", "fix/memory → main",
		"1 Updates", "2 Files (3)", "apps/core", "a.py", "b.py", "+ new", "- old"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q\n%s", want, v)
		}
	}
	for i, l := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(l); w > 140 {
			t.Errorf("line %d is %d cols, want <= 140", i, w)
		}
	}
	if got := len(strings.Split(m.View(), "\n")); got > 30 {
		t.Errorf("view has %d lines, terminal is 30", got)
	}
}

func TestSelectingFileChangesDiff(t *testing.T) {
	m := loaded(t, fixture(), 140, 30)
	m = run(t, m, key("n")) // next file: b.py (added, no patch)
	if f := m.selectedFile(); f == nil || f.Path != "apps/core/b.py" {
		t.Fatalf("selected %+v, want b.py", f)
	}
	m = run(t, m, key("n")) // logo.png
	if v := ansi.Strip(m.View()); !strings.Contains(v, "No inline diff") {
		t.Errorf("binary file should explain missing diff:\n%s", v)
	}
	m = run(t, m, key("p"))
	m = run(t, m, key("p"))
	if f := m.selectedFile(); f == nil || f.Path != "apps/core/a.py" {
		t.Fatalf("p should go back to a.py, got %+v", f)
	}
}

func TestViewedToggleSyncs(t *testing.T) {
	api := fixture()
	m := loaded(t, api, 140, 30)
	if !strings.Contains(ansi.Strip(m.View()), "✓") {
		t.Error("b.py is viewed in the fixture; tree should show ✓")
	}
	m = run(t, m, key("x")) // a.py -> viewed
	if !m.viewed["apps/core/a.py"] || len(api.viewed) != 1 || api.viewed[0] != "+apps/core/a.py" {
		t.Errorf("viewed=%v calls=%v", m.viewed, api.viewed)
	}
	api.viewErr = errors.New("nope")
	m = run(t, m, key("x")) // unmark fails -> reverted
	if !m.viewed["apps/core/a.py"] {
		t.Error("failed unmark should revert to viewed")
	}
}

func TestUpdatesTab(t *testing.T) {
	m := loaded(t, fixture(), 120, 40)
	m = run(t, m, key("1"))
	v := ansi.Strip(m.View())
	for _, want := range []string{"Checks", "✓ 1 passing", "✗ 1 failing", "✗ unit", "@sruth", "commented",
		"Can you add a test?", "pushed abcdef1 fix cap", "1 Updates (1 new)"} {
		if !strings.Contains(v, want) {
			t.Errorf("updates missing %q\n%s", want, v)
		}
	}
	// Only the comment (after the viewer's last review) is NEW.
	badges := 0
	for _, l := range strings.Split(v, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "NEW ") {
			badges++
		}
	}
	if badges != 1 {
		t.Errorf("want exactly one NEW badge:\n%s", v)
	}
}

func TestReviewModalRequiresMessage(t *testing.T) {
	api := fixture()
	m := loaded(t, api, 120, 30)
	m = run(t, m, key("a"))
	if m.modalEv != github.Approve || !strings.Contains(ansi.Strip(m.View()), "Approve o/r#1248?") {
		t.Fatalf("approve modal not shown:\n%s", ansi.Strip(m.View()))
	}
	m = run(t, m, key("enter"))
	if m.modalEv == "" || len(api.reviews) != 0 {
		t.Fatal("empty message must not submit")
	}
	m = run(t, m, key("LGTM"))
	m = run(t, m, key("enter"))
	if len(api.reviews) != 1 || api.reviews[0] != "LGTM" || api.reviewEv != github.Approve {
		t.Errorf("submitted %v (%s)", api.reviews, api.reviewEv)
	}
	m = run(t, m, key("r"))
	m = run(t, m, key("esc"))
	if m.modalEv != "" || len(api.reviews) != 1 {
		t.Error("esc should cancel the comment modal")
	}
}

func TestNarrowLayoutDrillsIn(t *testing.T) {
	m := loaded(t, fixture(), 80, 30)
	if v := ansi.Strip(m.View()); strings.Contains(v, "+ new") {
		t.Error("narrow layout should show only the tree at first")
	}
	m = run(t, m, key("enter")) // open a.py
	if v := ansi.Strip(m.View()); !strings.Contains(v, "+ new") || !m.narrowDiff {
		t.Errorf("enter should show the diff full-width:\n%s", v)
	}
	m = run(t, m, key("esc"))
	if m.narrowDiff || m.focus != focusTree {
		t.Error("esc should return to the tree")
	}
}

func TestDirCollapse(t *testing.T) {
	m := loaded(t, fixture(), 140, 30)
	m = run(t, m, key("home"))
	m.sel = 0 // the apps/core directory row
	m = run(t, m, key("left"))
	if strings.Contains(ansi.Strip(m.View()), "a.py") {
		t.Error("collapsed dir should hide its files")
	}
}

func TestLoadErrorShowsRetry(t *testing.T) {
	api := fixture()
	api.loadErr = errors.New("boom")
	m := New(api, "o/r", 1, nil)
	m = run(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})
	m = run(t, m, m.load()())
	if v := ansi.Strip(m.View()); !strings.Contains(v, "boom") || !strings.Contains(v, "g retry") {
		t.Errorf("error view:\n%s", v)
	}
}

func TestFileAnchor(t *testing.T) {
	// GitHub's files-tab anchor is sha256 hex of the path.
	if got := fileAnchor("README.md"); len(got) != 64 {
		t.Errorf("anchor %q", got)
	}
}
