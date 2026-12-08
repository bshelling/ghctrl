package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	modalBorder = lipgloss.AdaptiveColor{Light: "#5f9ea0", Dark: "#5fb3b3"}
	modalStyle  = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(modalBorder).
			Padding(0, 1)
	modalTitle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1d3b3b", Dark: "#e6f4f1"})
	modalSubtle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	modalKey      = lipgloss.NewStyle().Bold(true).Foreground(modalBorder)
	backdropStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#b8c4bd", Dark: "#3e4a44"})
)

// newMessageBox is the multi-line message field used in input modals.
// enter submits (handled by the model), so new lines move to alt+enter
// and ctrl+j.
func newMessageBox() textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = modalSubtle.Render("│ ")
	ta.CharLimit = 4000
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"), key.WithHelp("alt+enter", "new line"))
	plain := lipgloss.NewStyle()
	ta.FocusedStyle.CursorLine = plain
	ta.FocusedStyle.Base = plain
	ta.FocusedStyle.Placeholder = modalSubtle
	ta.BlurredStyle = ta.FocusedStyle
	return ta
}

// modalWidth is the box's outer width for a pane of the given width: wide
// enough to type a sentence, never wider than the pane.
func modalWidth(paneWidth int) int {
	return min(max(paneWidth-6, 20), 72)
}

// keyHint renders "key label" pairs for the modal's bottom line.
func keyHint(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, modalKey.Render(pairs[i])+" "+modalSubtle.Render(pairs[i+1]))
	}
	return strings.Join(parts, modalSubtle.Render("  ·  "))
}

// renderModal draws a bordered box with a title, body, optional error and
// key hints, sized for paneWidth.
func renderModal(paneWidth int, title, body, errText, hints string) string {
	w := modalWidth(paneWidth)
	inner := w - 4 // border + padding
	lines := []string{modalTitle.Width(inner).Render(title), ""}
	if body != "" {
		lines = append(lines, body, "")
	}
	if errText != "" {
		lines = append(lines, errStyle.Width(inner).Render(errText), "")
	}
	lines = append(lines, hints)
	return modalStyle.Width(w - 2).Render(strings.Join(lines, "\n"))
}

// overlay centers fg over bg (width × height cells). The background is
// flattened to a dim single color so the modal reads as floating above it.
func overlay(bg, fg string, width, height int) string {
	bgLines := strings.Split(bg, "\n")
	for len(bgLines) < height {
		bgLines = append(bgLines, "")
	}
	bgLines = bgLines[:height]
	for i, l := range bgLines {
		plain := ansi.Strip(l)
		if pad := width - ansi.StringWidth(plain); pad > 0 {
			plain += strings.Repeat(" ", pad)
		}
		bgLines[i] = plain
	}

	fgLines := strings.Split(fg, "\n")
	fgW := 0
	for _, l := range fgLines {
		fgW = max(fgW, ansi.StringWidth(l))
	}
	x := max((width-fgW)/2, 0)
	y := max((height-len(fgLines))/2, 0)

	out := make([]string, len(bgLines))
	for i, l := range bgLines {
		j := i - y
		if j < 0 || j >= len(fgLines) {
			out[i] = backdropStyle.Render(l)
			continue
		}
		left := ansi.Cut(l, 0, x)
		right := ansi.Cut(l, x+fgW, width)
		row := fgLines[j]
		if pad := fgW - ansi.StringWidth(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		out[i] = backdropStyle.Render(left) + row + backdropStyle.Render(right)
	}
	return strings.Join(out, "\n")
}

// Exported modal helpers, so other full-screen views (internal/review) share
// the same floating modal look and message-box behavior.

// RenderModal draws a modal box; see renderModal.
func RenderModal(paneWidth int, title, body, errText, hints string) string {
	return renderModal(paneWidth, title, body, errText, hints)
}

// Overlay centers fg over a dimmed bg; see overlay.
func Overlay(bg, fg string, width, height int) string { return overlay(bg, fg, width, height) }

// NewMessageBox returns the multi-line message field used in modals.
func NewMessageBox() textarea.Model { return newMessageBox() }

// KeyHint renders "key label" pairs for a modal's hint line.
func KeyHint(pairs ...string) string { return keyHint(pairs...) }

// ModalWidth is a modal's outer width for a pane width.
func ModalWidth(paneWidth int) int { return modalWidth(paneWidth) }

// ModalSubtle is the muted style used for secondary modal text.
var ModalSubtle = modalSubtle
