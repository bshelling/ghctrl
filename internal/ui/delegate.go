package ui

import (
	"io"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"
)

// dividerStyle is a faint, muted teal: visible enough to separate items
// without competing with their text.
var dividerStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5f9ea0", Dark: "#3d7f7f"})

// dividerDelegate renders the default two-line item, an optional progress
// bar line, and a dotted hairline underneath (replacing the default blank
// spacer line). List delegates have one fixed height, so when progress is
// on every item gets the bar line, blank if it has no progress.
type dividerDelegate struct {
	list.DefaultDelegate
	showProgress bool
}

func newDividerDelegate(showProgress bool) dividerDelegate {
	d := list.NewDefaultDelegate()
	d.SetSpacing(0)
	return dividerDelegate{DefaultDelegate: d, showProgress: showProgress}
}

// Height is the item lines, the optional progress line, and the divider.
func (d dividerDelegate) Height() int {
	h := d.DefaultDelegate.Height() + 1
	if d.showProgress {
		h++
	}
	return h
}

// Render writes the item, its progress bar if enabled, then its divider.
func (d dividerDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	var b strings.Builder
	d.DefaultDelegate.Render(&b, m, index, item)
	if b.Len() == 0 {
		return
	}
	if d.showProgress {
		b.WriteString("\n")
		if it, ok := item.(Item); ok && it.Progress >= 0 {
			b.WriteString("  " + progressBar(it.Progress, it.Tone, m.Width()-2))
		}
	}
	_, _ = io.WriteString(w, b.String()+"\n"+divider(m.Width()))
}

// divider aligns with item text (2-column left padding) and leaves a
// 2-column right margin.
func divider(width int) string {
	return "  " + dividerStyle.Render(strings.Repeat("┄", max(width-4, 4)))
}
