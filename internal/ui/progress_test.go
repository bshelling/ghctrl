package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Filled and empty segments share a glyph and differ only by color, so
// tests need real color output.
func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	os.Exit(m.Run())
}

// filledCount returns how many segments are drawn in the fill style.
func filledCount(t *testing.T, bar string, fill lipgloss.Style) int {
	t.Helper()
	open, _, ok := strings.Cut(fill.Render("\x00"), "\x00") // the style's opening escape
	if !ok || open == "" {
		t.Fatal("fill style rendered no color escape")
	}
	i := strings.Index(bar, open)
	if i < 0 {
		return 0
	}
	run := bar[i+len(open):]
	if j := strings.Index(run, "\x1b["); j >= 0 {
		run = run[:j]
	}
	return strings.Count(run, segment)
}

func TestProgressBarSegments(t *testing.T) {
	for _, tc := range []struct{ pct, filled int }{{0, 0}, {4, 0}, {35, 7}, {99, 19}, {100, 20}, {150, 20}, {-5, 0}} {
		raw := progressBar(tc.pct, ToneOK, 80)
		if got := filledCount(t, raw, progressOK); got != tc.filled {
			t.Errorf("pct %d: %d filled, want %d", tc.pct, got, tc.filled)
		}
		bar := ansi.Strip(raw)
		if got := strings.Count(bar, segment); got != progressSteps {
			t.Errorf("pct %d: %d segments, want %d", tc.pct, got, progressSteps)
		}
		label := fmt.Sprintf(" %3d%%", tc.filled*5)
		if !strings.HasPrefix(bar, "0% ") || !strings.HasSuffix(bar, label) {
			t.Errorf("pct %d: want 0%% and %q labels: %q", tc.pct, label, bar)
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(bar, "0% "), label)
		if strings.ContainsAny(inner, "0123456789% ") {
			t.Errorf("pct %d: want packed segments with no numbers or spaces: %q", tc.pct, inner)
		}
	}
}

func TestProgressBarFramed(t *testing.T) {
	bar := ansi.Strip(progressBar(50, ToneOK, 80))
	want := "0% " + frameLeft + strings.Repeat(segment, progressSteps) + frameRight + "  50%"
	if bar != want {
		t.Errorf("got %q, want %q", bar, want)
	}
	// Labels are fixed-width so bars in a list line up.
	if a, b := ansi.StringWidth(ansi.Strip(progressBar(5, ToneOK, 80))), ansi.StringWidth(ansi.Strip(progressBar(100, ToneOK, 80))); a != b {
		t.Errorf("5%% bar is %d cols, 100%% bar is %d", a, b)
	}
}

func TestProgressBarNarrow(t *testing.T) {
	if fit := ansi.Strip(progressBar(50, ToneOK, 30)); !strings.HasPrefix(fit, "0% "+frameLeft) {
		t.Errorf("30 cols should fit the framed bar: %q", fit)
	}
	tiny := ansi.Strip(progressBar(50, ToneOK, 10))
	if tiny != strings.Repeat(segment, progressSteps) {
		t.Errorf("tiny width should be bare segments: %q", tiny)
	}
}

func TestToneColors(t *testing.T) {
	bad := progressBar(50, ToneBad, 80)
	if filledCount(t, bad, progressBad) != 10 || filledCount(t, bad, progressOK) != 0 {
		t.Error("ToneBad should fill with the red style only")
	}
}

func TestDelegateHeight(t *testing.T) {
	if h := newDividerDelegate(false).Height(); h != 3 {
		t.Errorf("without progress: %d, want 3", h)
	}
	if h := newDividerDelegate(true).Height(); h != 4 {
		t.Errorf("with progress: %d, want 4", h)
	}
}

func progressHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.m.sec.ShowProgress = true
	return h
}

func TestBarShownOnlyWhenSomeItemHasProgress(t *testing.T) {
	h := progressHarness(t)
	h.send(fetchedMsg{items: []Item{{Key: "pr", Head: "Review me", Progress: -1}}, at: time.Now()})
	if v := h.m.View(); strings.Contains(v, segment) || h.m.progressOn {
		t.Errorf("no item has progress: bar line should be off\n%s", v)
	}
	h.send(fetchedMsg{items: []Item{
		{Key: "run", Head: "CI", Progress: 35},
		{Key: "pr", Head: "Review me", Progress: -1},
	}, at: time.Now()})
	v := ansi.Strip(h.m.View())
	if !h.m.progressOn || strings.Count(v, " 35%") != 1 {
		t.Errorf("want exactly one bar (the run), got:\n%s", v)
	}
	if strings.Count(v, segment) != progressSteps {
		t.Errorf("bar segments missing:\n%s", v)
	}
}
