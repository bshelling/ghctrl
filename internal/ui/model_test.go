package ui

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/bshelling/ghctrl/internal/progstatus"
)

func press(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "ctrl+r":
		return tea.KeyMsg{Type: tea.KeyCtrlR}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

type harness struct {
	m       Model
	status  *bytes.Buffer
	ran     []string
	statusN int // len(items) passed to the last Status call
}

func newHarness(t *testing.T) *harness {
	h := &harness{status: &bytes.Buffer{}}
	sec := Section{
		Name:  "test",
		Title: "Test",
		Fetch: func(context.Context) ([]Item, error) { return nil, nil },
		Actions: []Action{
			{Key: "a", Help: "plain", Run: func(_ context.Context, it Item, in string) (string, error) {
				h.ran = append(h.ran, "a:"+it.Key)
				return "done", nil
			}},
			{Key: "c", Help: "confirmed", Confirm: func(Item) string { return "Sure?" },
				Run: func(_ context.Context, it Item, _ string) (string, error) {
					h.ran = append(h.ran, "c:"+it.Key)
					return "ok", nil
				}},
			{Key: "i", Help: "input", Input: &Input{Prompt: "Say", Required: true},
				Run: func(_ context.Context, it Item, in string) (string, error) {
					h.ran = append(h.ran, "i:"+in)
					return "ok", nil
				}},
			{Key: "n", Help: "never", When: func(Item) bool { return false },
				Run: func(context.Context, Item, string) (string, error) {
					t.Error("ran inapplicable action")
					return "", nil
				}},
		},
		Status: func(items []Item) progstatus.Report {
			h.statusN = len(items)
			return progstatus.Report{State: progstatus.Blocked, Kind: progstatus.Question}
		},
	}
	h.m = New(sec, Env{Interval: time.Minute, MaxItems: 3, Emitter: progstatus.NewEmitterTo(h.status)})
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.send(fetchedMsg{items: []Item{{Key: "one", Head: "First"}, {Key: "two", Head: "Second"}}, at: time.Now()})
	return h
}

// send delivers msg and synchronously runs any returned command once,
// feeding action results back in (ticks/spinners are ignored).
func (h *harness) send(msg tea.Msg) {
	nm, cmd := h.m.Update(msg)
	h.m = nm.(Model)
	if cmd == nil {
		return
	}
	if _, isKey := msg.(tea.KeyMsg); !isKey {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case out := <-done:
		if am, ok := out.(actionMsg); ok {
			nm, _ := h.m.Update(am)
			h.m = nm.(Model)
		}
	case <-time.After(200 * time.Millisecond): // a tick; not an action
	}
}

func TestFetchEmitsStatusAndLists(t *testing.T) {
	h := newHarness(t)
	if !strings.Contains(h.status.String(), "state=blocked") {
		t.Errorf("status not emitted: %q", h.status.String())
	}
	if !strings.Contains(h.m.View(), "Test (2)") {
		t.Errorf("title missing count:\n%s", h.m.View())
	}
}

func TestPlainAction(t *testing.T) {
	h := newHarness(t)
	h.send(press("a"))
	if len(h.ran) != 1 || h.ran[0] != "a:one" {
		t.Fatalf("ran %v", h.ran)
	}
}

func TestConfirmFlow(t *testing.T) {
	h := newHarness(t)
	h.send(press("c"))
	if h.m.mode != modeConfirm || len(h.ran) != 0 {
		t.Fatal("expected confirm prompt before running")
	}
	if v := ansi.Strip(h.m.View()); !strings.Contains(v, "Sure?") || !strings.Contains(v, "y confirm") || !strings.Contains(v, "╭") {
		t.Errorf("confirm modal not shown:\n%s", v)
	}
	h.send(press("n"))
	if h.m.mode != modeList || len(h.ran) != 0 {
		t.Fatal("n should cancel")
	}
	h.send(press("c"))
	h.send(press("y"))
	if len(h.ran) != 1 || h.ran[0] != "c:one" {
		t.Fatalf("ran %v", h.ran)
	}
}

func TestRequiredInput(t *testing.T) {
	h := newHarness(t)
	h.send(press("i"))
	if h.m.mode != modeInput {
		t.Fatal("expected input mode")
	}
	h.send(press("enter"))
	if h.m.mode != modeInput || len(h.ran) != 0 {
		t.Fatal("empty required input must not submit")
	}
	h.send(press("hi"))
	h.send(press("enter"))
	if len(h.ran) != 1 || h.ran[0] != "i:hi" {
		t.Fatalf("ran %v", h.ran)
	}
}

func TestInapplicableActionBlocked(t *testing.T) {
	h := newHarness(t)
	h.send(press("n"))
	if !h.m.flashErr || !strings.Contains(h.m.flash, "doesn't apply") {
		t.Errorf("flash = %q", h.m.flash)
	}
}

func TestSelectionSurvivesRefresh(t *testing.T) {
	h := newHarness(t)
	h.send(tea.KeyMsg{Type: tea.KeyDown})
	h.send(fetchedMsg{items: []Item{{Key: "zero"}, {Key: "one"}, {Key: "two"}}, at: time.Now()})
	if it, _ := h.m.selected(); it.Key != "two" {
		t.Errorf("selected %q, want two", it.Key)
	}
}

func TestFetchErrorKeepsItemsAndBacksOff(t *testing.T) {
	h := newHarness(t)
	h.send(fetchedMsg{err: errors.New("boom"), at: time.Now()})
	if len(h.m.items) != 2 || h.m.failures != 1 {
		t.Errorf("items=%d failures=%d", len(h.m.items), h.m.failures)
	}
	if !strings.Contains(h.m.View(), "boom") {
		t.Error("error not shown in footer")
	}
	if !strings.Contains(h.status.String(), "state=error") {
		t.Error("error status not emitted")
	}
}

func TestQuitClearsStatus(t *testing.T) {
	h := newHarness(t)
	_, cmd := h.m.Update(press("q"))
	if cmd == nil {
		t.Fatal("expected quit cmd")
	}
	if !strings.HasSuffix(h.status.String(), "\x1b]7501;state=clear\a") {
		t.Errorf("status not cleared: %q", h.status.String())
	}
}

func TestDetailView(t *testing.T) {
	h := newHarness(t)
	h.send(press("enter"))
	if h.m.mode != modeDetail || !strings.Contains(h.m.View(), "First") {
		t.Fatal("detail view not shown")
	}
	h.send(press("esc"))
	if h.m.mode != modeList {
		t.Fatal("esc should return to list")
	}
}

func items(n int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{Key: string(rune('a' + i)), Head: "Item " + string(rune('A'+i))}
	}
	return out
}

func TestItemCapKeepsFullStatus(t *testing.T) {
	h := newHarness(t)
	h.send(fetchedMsg{items: items(5), at: time.Now()})
	if len(h.m.items) != 3 {
		t.Errorf("displayed %d items, want 3", len(h.m.items))
	}
	if h.statusN != 5 {
		t.Errorf("Status saw %d items, want all 5", h.statusN)
	}
	if !strings.Contains(h.m.View(), "Test (3 of 5)") {
		t.Errorf("title should show cap:\n%s", h.m.View())
	}
	h.send(fetchedMsg{items: items(2), at: time.Now()})
	if !strings.Contains(h.m.View(), "Test (2)") {
		t.Errorf("uncapped title wrong:\n%s", h.m.View())
	}
}

func TestCtrlRRefreshesInEveryMode(t *testing.T) {
	for _, setup := range []struct {
		name string
		keys []string
		want mode
	}{
		{"list", nil, modeList},
		{"detail", []string{"enter"}, modeDetail},
		{"confirm", []string{"c"}, modeConfirm},
		{"input", []string{"i"}, modeInput},
	} {
		t.Run(setup.name, func(t *testing.T) {
			h := newHarness(t)
			for _, k := range setup.keys {
				h.send(press(k))
			}
			nm, cmd := h.m.Update(press("ctrl+r"))
			m := nm.(Model)
			if cmd == nil || !m.loading {
				t.Error("ctrl+r should start a fetch")
			}
			if m.mode != setup.want {
				t.Errorf("mode changed to %v, want %v", m.mode, setup.want)
			}
			if setup.name == "input" && m.input.Value() != "" {
				t.Errorf("ctrl+r leaked into input: %q", m.input.Value())
			}
		})
	}
}

func TestDividerUnderEachItem(t *testing.T) {
	h := newHarness(t)
	v := h.m.View()
	if n := strings.Count(v, "┄┄┄"); n < 2 {
		t.Errorf("want a divider under each of 2 items, found %d:\n%s", n, v)
	}
	if h.m.list.Paginator.PerPage < 1 {
		t.Error("delegate height broke pagination")
	}
}

func TestNotConfigured(t *testing.T) {
	h := newHarness(t)
	h.status.Reset()
	h.send(fetchedMsg{err: ErrNotConfigured, at: time.Now()})
	v := h.m.View()
	if !strings.Contains(v, "No repos configured") || !strings.Contains(v, "config.yaml") {
		t.Errorf("setup hint missing:\n%s", v)
	}
	if h.m.lastErr != nil || h.m.failures != 0 {
		t.Error("not-configured must not count as a failure (no backoff)")
	}
	if !strings.Contains(h.status.String(), "state=idle") || strings.Contains(h.status.String(), "state=error") {
		t.Errorf("want idle status, got %q", h.status.String())
	}
}

func TestScopeChangeRefetchesAndDropsStale(t *testing.T) {
	cur := "o/a"
	var fetchedFor []string
	sec := Section{Name: "t", Title: "T", Fetch: func(ctx context.Context) ([]Item, error) {
		s := ScopeFrom(ctx)
		fetchedFor = append(fetchedFor, s)
		return []Item{{Key: s, Head: s}}, nil
	}}
	m := New(sec, Env{Interval: time.Minute, Emitter: progstatus.NewEmitterTo(&bytes.Buffer{}), Scope: func() string { return cur }})
	step := func(msg tea.Msg) {
		nm, _ := m.Update(msg)
		m = nm.(Model)
	}
	step(tea.WindowSizeMsg{Width: 60, Height: 20})
	staleA := m.fetch()()
	step(staleA)
	if len(m.items) != 1 || m.items[0].Key != "o/a" || !strings.Contains(m.list.Title, "T · a") {
		t.Fatalf("initial items=%v title=%q", m.items, m.list.Title)
	}

	step(scopeTickMsg{}) // unchanged scope: nothing happens
	if m.loading || len(m.items) != 1 {
		t.Fatalf("unchanged scope reset the pane")
	}

	cur = "o/b"
	m.mode = modeDetail
	step(scopeTickMsg{})
	if !m.loading || len(m.items) != 0 || m.mode != modeList || m.scope != "o/b" {
		t.Fatalf("after scope change: loading=%v items=%v mode=%v scope=%q", m.loading, m.items, m.mode, m.scope)
	}
	if !strings.Contains(ansi.Strip(m.View()), "T · b") {
		t.Errorf("loading view lacks new scope:\n%s", ansi.Strip(m.View()))
	}

	step(staleA) // old-scope result arriving late is ignored
	if !m.loading || len(m.items) != 0 {
		t.Fatalf("stale result applied: items=%v", m.items)
	}

	step(m.fetch()())
	if m.loading || len(m.items) != 1 || m.items[0].Key != "o/b" || !strings.Contains(m.list.Title, "T · b (1)") {
		t.Fatalf("new scope items=%v title=%q", m.items, m.list.Title)
	}
	if fetchedFor[len(fetchedFor)-1] != "o/b" {
		t.Errorf("fetches ran for %v", fetchedFor)
	}
}

func TestUnscopedPaneHasNoWatcher(t *testing.T) {
	h := newHarness(t)
	if h.m.watchScope() != nil {
		t.Error("watchScope without Env.Scope should be nil")
	}
	if h.m.title() != "Test" {
		t.Errorf("title = %q", h.m.title())
	}
}
