package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Tone colors the filled part of a progress bar.
type Tone int

const (
	ToneOK  Tone = iota // green
	ToneBad             // red: failed or cancelled
)

const (
	progressSteps = 20 // 5% per segment
	// A 7/8-width block packed side by side: thick segments with a hairline
	// gap (terminals can't draw a gap thinner than the cell remainder).
	// Filled and empty use the same glyph so the track reads as one bar;
	// only the color differs.
	segment = "▉"
)

const (
	frameLeft  = "▕"
	frameRight = "▏"
)

var (
	progressOK    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#23a04a", Dark: "#9ff0b6"})
	progressBad   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#c94040", Dark: "#ff9f9f"})
	progressEmpty = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#d3ddd6", Dark: "#2f3b34"})
	progressFrame = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9fb2a6", Dark: "#5a6e62"})
	progressLabel = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#3a4a40", Dark: "#d6e6dc"})
)

// progressBar renders pct (snapped down to 5%) as 20 packed segments inside
// a thin frame, between a "0%" label and the current percentage. Narrow
// widths drop the labels and frame.
func progressBar(pct int, tone Tone, width int) string {
	pct = min(max(pct, 0), 100)
	filled := pct / 5

	fill := progressOK
	if tone == ToneBad {
		fill = progressBad
	}
	// Render runs, not cells: one escape sequence per color run keeps the
	// line short and avoids seams between same-colored segments.
	segs := fill.Render(strings.Repeat(segment, filled)) +
		progressEmpty.Render(strings.Repeat(segment, progressSteps-filled))
	if filled == 0 {
		segs = progressEmpty.Render(strings.Repeat(segment, progressSteps))
	} else if filled == progressSteps {
		segs = fill.Render(strings.Repeat(segment, progressSteps))
	}

	const framed = len("0% ") + 1 + progressSteps + 1 + len(" 100%")
	if width < framed {
		return segs
	}
	// The right label shows the current value (snapped like the bar), padded
	// to "100%" width so bars in a list stay aligned.
	return progressLabel.Render("0%") + " " +
		progressFrame.Render(frameLeft) + segs + progressFrame.Render(frameRight) +
		" " + progressLabel.Render(fmt.Sprintf("%3d%%", filled*5))
}
