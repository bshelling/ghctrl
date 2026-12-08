package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// messageAction is a confirm+input action like Approvals' approve.
func messageHarness(t *testing.T) (*harness, *[]string) {
	h := newHarness(t)
	var got []string
	h.m.sec.Actions = append(h.m.sec.Actions, Action{
		Key: "v", Help: "approve",
		Confirm: func(it Item) string { return "Approve " + it.Head + "?" },
		Input:   &Input{Prompt: "Approval message", Required: true},
		Run: func(_ context.Context, it Item, in string) (string, error) {
			got = append(got, in)
			return "ok", nil
		},
	})
	return h, &got
}

func TestMessageModalSkipsSeparateConfirm(t *testing.T) {
	h, _ := messageHarness(t)
	h.send(press("v"))
	if h.m.mode != modeInput {
		t.Fatalf("message actions should open the message modal directly, got mode %v", h.m.mode)
	}
	v := ansi.Strip(h.m.View())
	for _, want := range []string{"Approve First?", "Approval message (required)", "enter submit", "alt+enter new line", "esc cancel", "╭", "╯"} {
		if !strings.Contains(v, want) {
			t.Errorf("modal missing %q:\n%s", want, v)
		}
	}
}

func TestMessageModalRequiresText(t *testing.T) {
	h, got := messageHarness(t)
	h.send(press("v"))
	h.send(press("   "))
	h.send(press("enter"))
	if h.m.mode != modeInput || len(*got) != 0 {
		t.Fatal("whitespace-only message must not submit")
	}
	if v := ansi.Strip(h.m.View()); !strings.Contains(v, "A message is required") {
		t.Errorf("validation error not shown in modal:\n%s", v)
	}
	h.send(press("x")) // typing clears the error
	if h.m.modalErr != "" {
		t.Error("typing should clear the validation error")
	}
}

func TestMessageModalMultiLine(t *testing.T) {
	h, got := messageHarness(t)
	h.send(press("v"))
	h.send(press("line one"))
	h.send(tea.KeyMsg{Type: tea.KeyEnter, Alt: true}) // alt+enter: new line, not submit
	if h.m.mode != modeInput {
		t.Fatal("alt+enter should insert a newline, not submit")
	}
	h.send(press("line two"))
	h.send(press("enter"))
	if len(*got) != 1 || (*got)[0] != "line one\nline two" {
		t.Errorf("submitted %q, want two lines", *got)
	}
	if h.m.mode != modeList {
		t.Error("submit should close the modal")
	}
}

func TestMessageModalEscCancels(t *testing.T) {
	h, got := messageHarness(t)
	h.send(press("v"))
	h.send(press("draft"))
	h.send(press("esc"))
	if h.m.mode != modeList || len(*got) != 0 || h.m.pending != nil {
		t.Error("esc should cancel without running")
	}
	if strings.Contains(ansi.Strip(h.m.View()), "╭") {
		t.Error("modal should be gone after esc")
	}
}

func TestOverlayCentersAndDims(t *testing.T) {
	bg := strings.Repeat("abcdefghij\n", 5)
	bg = strings.TrimSuffix(bg, "\n")
	fg := "XX\nXX"
	out := ansi.Strip(overlay(bg, fg, 10, 5))
	lines := strings.Split(out, "\n")
	if len(lines) != 5 {
		t.Fatalf("got %d lines", len(lines))
	}
	if lines[0] != "abcdefghij" || lines[1] != "abcdXXghij" || lines[2] != "abcdXXghij" || lines[3] != "abcdefghij" {
		t.Errorf("not centered:\n%s", out)
	}
}

func TestModalFitsNarrowPane(t *testing.T) {
	h, _ := messageHarness(t)
	h.send(tea.WindowSizeMsg{Width: 30, Height: 14})
	h.send(press("v"))
	for i, l := range strings.Split(h.m.View(), "\n") {
		if w := ansi.StringWidth(l); w > 30 {
			t.Errorf("line %d is %d cols wide, pane is 30", i, w)
		}
	}
}
