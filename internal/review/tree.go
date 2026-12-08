package review

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Node is one node in the file tree.
type Node struct {
	Name     string // display name; for collapsed dir chains, e.g. "apps/core/agent"
	Path     string // full path (dir path for dirs)
	Dir      bool
	Children []*Node
	File     *github.PRFile // nil for dirs
	Expanded bool           // dirs start expanded
}

// Row is one visible row in the flattened tree.
type Row struct {
	Node  *Node
	Depth int
}

// BuildTree builds a file tree from a list of changed files.
// Directories come before files; each group is sorted case-insensitively.
// Single-child directory chains are collapsed.
func BuildTree(files []github.PRFile) *Node {
	root := &Node{Dir: true, Expanded: true}

	for _, f := range files {
		p := f.Path
		if f.Status == "renamed" && f.PrevPath != "" {
			// Renamed files sit at their NEW path
			p = f.Path
		}
		insertFile(root, p, &f)
	}

	collapseChains(root)
	sortTree(root)
	return root
}

func insertFile(parent *Node, filePath string, file *github.PRFile) {
	parts := strings.Split(filePath, "/")
	for i, part := range parts {
		if i == len(parts)-1 {
			// Leaf: file
			child := &Node{
				Name: part,
				Path: filePath,
				Dir:  false,
				File: file,
			}
			parent.Children = append(parent.Children, child)
			return
		}
		// Directory
		dirPath := strings.Join(parts[:i+1], "/")
		existing := findChild(parent, part)
		if existing == nil {
			existing = &Node{
				Name:     part,
				Path:     dirPath,
				Dir:      true,
				Expanded: true,
			}
			parent.Children = append(parent.Children, existing)
		}
		parent = existing
	}
}

func findChild(parent *Node, name string) *Node {
	for _, c := range parent.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// collapseChains merges single-child directory chains.
func collapseChains(n *Node) {
	for _, c := range n.Children {
		if c.Dir {
			collapseChains(c)
		}
	}

	// Don't collapse the root node itself
	if n.Name == "" {
		return
	}

	// Collapse if this node has exactly one child and that child is a dir.
	for len(n.Children) == 1 && n.Children[0].Dir {
		child := n.Children[0]
		// Merge names
		n.Name = n.Name + "/" + child.Name
		n.Path = child.Path
		n.Children = child.Children
	}
}

// sortTree sorts directories before files, case-insensitively within each group.
func sortTree(n *Node) {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for _, c := range n.Children {
		if c.Dir {
			sortTree(c)
		}
	}
}

// Flatten returns visible rows, excluding the root.
// Children of collapsed dirs are omitted.
func Flatten(root *Node) []Row {
	var rows []Row
	flatten(root, -1, &rows)
	return rows
}

func flatten(n *Node, depth int, rows *[]Row) {
	if depth >= 0 {
		*rows = append(*rows, Row{Node: n, Depth: depth})
	}
	if n.Dir && n.Expanded {
		for _, c := range n.Children {
			flatten(c, depth+1, rows)
		}
	}
}

// FileRows returns indexes of file rows (for next/prev file navigation).
func FileRows(rows []Row) []int {
	var indexes []int
	for i, r := range rows {
		if !r.Node.Dir {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

var (
	treeSelected = lipgloss.NewStyle().Bold(true)
	treeAccent   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#2f7f7f", Dark: "#5fb3b3"})
	treeViewed   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#23a04a", Dark: "#9ff0b6"})
	treeAdded    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#23a04a", Dark: "#9ff0b6"})
	treeModified = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#c79821", Dark: "#ffdd87"})
	treeRemoved  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#c94040", Dark: "#ff9f9f"})
	treeRenamed  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#4078c0", Dark: "#79b8ff"})
	treeCopied   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#4078c0", Dark: "#79b8ff"})
)

// RenderTreeRow renders one row of the file tree.
func RenderTreeRow(r Row, selected, viewed bool, width int) string {
	indent := strings.Repeat("  ", r.Depth)
	var parts []string

	if r.Node.Dir {
		// Directory
		icon := "▾ "
		if !r.Node.Expanded {
			icon = "▸ "
		}
		name := r.Node.Name + "/"
		if selected {
			accentIndent := indent
			if len(indent) > 0 {
				accentIndent = treeAccent.Render("▌") + indent[1:]
			} else {
				accentIndent = treeAccent.Render("▌")
			}
			parts = append(parts, accentIndent+icon+name)
		} else {
			parts = append(parts, indent+icon+name)
		}
	} else {
		// File
		viewedMark := "  "
		if viewed {
			viewedMark = treeViewed.Render("✓ ")
		}

		status := statusLetter(r.Node.File.Status)
		statusStyled := styleStatus(r.Node.File.Status, status)

		name := path.Base(r.Node.Path)
		stats := formatStats(r.Node.File.Additions, r.Node.File.Deletions)

		line := indent + viewedMark + statusStyled + " " + name
		if selected {
			accentIndent := indent
			if len(indent) > 0 {
				accentIndent = treeAccent.Render("▌") + indent[1:]
			} else {
				accentIndent = treeAccent.Render("▌")
			}
			line = accentIndent + viewedMark + statusStyled + " " + name
		}

		// Right-align stats
		lineWidth := ansi.StringWidth(line)
		statsWidth := ansi.StringWidth(stats)
		available := width - lineWidth - 1
		if available >= statsWidth {
			line += strings.Repeat(" ", available-statsWidth) + stats
		}

		parts = append(parts, line)
	}

	line := parts[0]
	if selected {
		line = treeSelected.Render(line)
	}

	// Truncate if needed
	w := ansi.StringWidth(line)
	if w > width {
		line = ansi.Truncate(line, width, "…")
	}

	return line
}

func statusLetter(status string) string {
	switch status {
	case "added":
		return "A"
	case "modified", "changed":
		return "M"
	case "removed":
		return "D"
	case "renamed":
		return "R"
	case "copied":
		return "C"
	default:
		return "M"
	}
}

func styleStatus(status, letter string) string {
	switch status {
	case "added":
		return treeAdded.Render(letter)
	case "modified", "changed":
		return treeModified.Render(letter)
	case "removed":
		return treeRemoved.Render(letter)
	case "renamed":
		return treeRenamed.Render(letter)
	case "copied":
		return treeCopied.Render(letter)
	default:
		return treeModified.Render(letter)
	}
}

func formatStats(add, del int) string {
	plus := treeAdded.Render(fmt.Sprintf("+%d", add))
	minus := treeRemoved.Render(fmt.Sprintf("−%d", del))
	return plus + " " + minus
}
