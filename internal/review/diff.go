package review

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// DiffLine is one line in a parsed unified diff.
type DiffLine struct {
	Kind     byte   // ' ' context, '+' added, '-' removed, '@' hunk header, '\\' "\ No newline at end of file"
	Old, New int    // line numbers; 0 = none
	Text     string // content without the leading marker; for '@' the full header line
}

var hunkHeaderRE = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)`)

// ParsePatch parses a unified diff patch into DiffLines.
func ParsePatch(patch string) []DiffLine {
	if patch == "" {
		return nil
	}

	// Normalize CRLF to LF
	patch = strings.ReplaceAll(patch, "\r\n", "\n")
	lines := strings.Split(patch, "\n")

	var result []DiffLine
	var oldLine, newLine int

	for _, line := range lines {
		if len(line) == 0 {
			continue
		}

		// Check for hunk header
		if strings.HasPrefix(line, "@@") {
			match := hunkHeaderRE.FindStringSubmatch(line)
			if match != nil {
				oldStart, _ := strconv.Atoi(match[1])
				oldCount := 1
				if match[2] != "" {
					oldCount, _ = strconv.Atoi(match[2])
				}
				newStart, _ := strconv.Atoi(match[3])
				newCount := 1
				if match[4] != "" {
					newCount, _ = strconv.Atoi(match[4])
				}
				oldLine = oldStart
				newLine = newStart

				result = append(result, DiffLine{
					Kind: '@',
					Old:  0,
					New:  0,
					Text: line,
				})

				// Handle empty hunks
				if oldCount == 0 {
					oldLine = 0
				}
				if newCount == 0 {
					newLine = 0
				}
			}
			continue
		}

		// Check for no newline marker
		if strings.HasPrefix(line, "\\ ") {
			result = append(result, DiffLine{
				Kind: '\\',
				Old:  0,
				New:  0,
				Text: line[2:],
			})
			continue
		}

		if len(line) < 1 {
			continue
		}

		marker := line[0]
		text := ""
		if len(line) > 1 {
			text = line[1:]
		}

		switch marker {
		case '+':
			result = append(result, DiffLine{
				Kind: '+',
				Old:  0,
				New:  newLine,
				Text: text,
			})
			newLine++
		case '-':
			result = append(result, DiffLine{
				Kind: '-',
				Old:  oldLine,
				New:  0,
				Text: text,
			})
			oldLine++
		case ' ':
			result = append(result, DiffLine{
				Kind: ' ',
				Old:  oldLine,
				New:  newLine,
				Text: text,
			})
			oldLine++
			newLine++
		}
	}

	return result
}

// HunkStarts returns indexes of '@' lines.
func HunkStarts(lines []DiffLine) []int {
	var indexes []int
	for i, l := range lines {
		if l.Kind == '@' {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

var (
	diffAdded   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#23a04a", Dark: "#9ff0b6"})
	diffRemoved = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#c94040", Dark: "#ff9f9f"})
	diffHunk    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#2f7f7f", Dark: "#5fb3b3"})
	diffGutter  = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

// RenderDiff renders parsed diff lines with gutters and colors.
func RenderDiff(lines []DiffLine, width int, wrap bool) string {
	if len(lines) == 0 {
		return ""
	}

	// Compute gutter width
	maxLine := 0
	for _, l := range lines {
		if l.Old > maxLine {
			maxLine = l.Old
		}
		if l.New > maxLine {
			maxLine = l.New
		}
	}
	gutterWidth := max(len(strconv.Itoa(maxLine)), 3)

	var rendered []string
	for _, l := range lines {
		rendered = append(rendered, renderLine(l, gutterWidth, width, wrap)...)
	}

	return strings.Join(rendered, "\n")
}

func renderLine(l DiffLine, gutterWidth int, width int, wrap bool) []string {
	// Expand tabs to 4 spaces
	text := strings.ReplaceAll(l.Text, "\t", "    ")

	oldStr := ""
	if l.Old > 0 {
		oldStr = fmt.Sprintf("%d", l.Old)
	}
	newStr := ""
	if l.New > 0 {
		newStr = fmt.Sprintf("%d", l.New)
	}

	oldGutter := fmt.Sprintf("%*s", gutterWidth, oldStr)
	newGutter := fmt.Sprintf("%*s", gutterWidth, newStr)

	marker := string(l.Kind)
	if l.Kind == ' ' {
		marker = " "
	}

	gutter := diffGutter.Render(oldGutter + " " + newGutter)
	line := gutter + " " + marker + " " + text

	// Apply color to text part
	switch l.Kind {
	case '+':
		styled := gutter + " " + marker + " " + diffAdded.Render(text)
		return handleWidth(styled, gutter, width, wrap)
	case '-':
		styled := gutter + " " + marker + " " + diffRemoved.Render(text)
		return handleWidth(styled, gutter, width, wrap)
	case '@':
		styled := diffHunk.Render(l.Text)
		return []string{truncateIfNeeded(styled, width)}
	case '\\':
		styled := diffGutter.Render(gutter + " " + marker + " " + text)
		return []string{truncateIfNeeded(styled, width)}
	default:
		// Context
		return handleWidth(line, gutter, width, wrap)
	}
}

func handleWidth(line, gutter string, width int, wrap bool) []string {
	lineWidth := ansi.StringWidth(line)
	if lineWidth <= width {
		return []string{line}
	}

	if !wrap {
		return []string{ansi.Truncate(line, width, "…")}
	}

	// For wrapping, work with plain text and re-apply gutter
	plainLine := ansi.Strip(line)
	gutterWidth := ansi.StringWidth(gutter)
	blankGutter := strings.Repeat(" ", gutterWidth+4) // gutter + " " + marker + " "

	var result []string

	// Find where the actual text starts in the plain line (after gutter + marker)
	// Plain line structure: "  <oldnum> <newnum> <marker> <text>"
	textStartIdx := 0
	for i := range plainLine {
		if i > gutterWidth+2 { // Past gutter and " <marker> "
			textStartIdx = i + 1 // After the marker space
			break
		}
	}

	if textStartIdx >= len(plainLine) {
		return []string{ansi.Truncate(line, width, "…")}
	}

	text := plainLine[textStartIdx:]
	availableFirst := width - (gutterWidth + 4)
	availableCont := width - ansi.StringWidth(blankGutter)

	if availableFirst < 1 || availableCont < 1 {
		return []string{ansi.Truncate(line, width, "…")}
	}

	// First line: include gutter + marker
	firstChunkSize := availableFirst
	for ansi.StringWidth(text[:min(len(text), firstChunkSize)]) > availableFirst && firstChunkSize > 0 {
		firstChunkSize--
	}
	if firstChunkSize > len(text) {
		firstChunkSize = len(text)
	}

	result = append(result, ansi.Truncate(line, width, ""))
	text = text[firstChunkSize:]

	// Continuation lines
	for len(text) > 0 {
		chunkSize := availableCont
		for chunkSize > 0 && ansi.StringWidth(text[:min(len(text), chunkSize)]) > availableCont {
			chunkSize--
		}
		if chunkSize > len(text) {
			chunkSize = len(text)
		}
		if chunkSize == 0 && len(text) > 0 {
			chunkSize = 1
		}

		chunk := text[:chunkSize]
		contLine := blankGutter + chunk
		// Ensure the continuation line doesn't exceed width
		if ansi.StringWidth(contLine) > width {
			contLine = ansi.Truncate(contLine, width, "")
		}
		result = append(result, contLine)
		text = text[chunkSize:]
	}

	return result
}

func truncateIfNeeded(s string, width int) string {
	w := ansi.StringWidth(s)
	if w > width {
		return ansi.Truncate(s, width, "…")
	}
	return s
}
