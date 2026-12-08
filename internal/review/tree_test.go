package review

import (
	"strings"
	"testing"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/charmbracelet/x/ansi"
)

func TestBuildTree_ChainCollapse(t *testing.T) {
	files := []github.PRFile{
		{Path: "apps/core/agent/a.py", Status: "added"},
		{Path: "apps/core/agent/b.py", Status: "modified"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	// Should have one collapsed dir "apps/core/agent" and two files
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if !rows[0].Node.Dir {
		t.Errorf("first row should be a dir")
	}
	if rows[0].Node.Name != "apps/core/agent" {
		t.Errorf("expected collapsed name 'apps/core/agent', got %q", rows[0].Node.Name)
	}
	if rows[1].Node.Dir || rows[2].Node.Dir {
		t.Errorf("rows 1 and 2 should be files")
	}
}

func TestBuildTree_DirsBeforeFiles(t *testing.T) {
	files := []github.PRFile{
		{Path: "file.txt", Status: "added"},
		{Path: "dir/nested.txt", Status: "modified"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	// Should have dir first, then file
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if !rows[0].Node.Dir {
		t.Errorf("first row should be dir")
	}
	if rows[1].Node.Dir {
		t.Errorf("second row should be file (nested.txt)")
	}
	if rows[2].Node.Dir {
		t.Errorf("third row should be file (file.txt)")
	}
}

func TestBuildTree_CaseInsensitiveSort(t *testing.T) {
	files := []github.PRFile{
		{Path: "Zoo.txt", Status: "added"},
		{Path: "apple.txt", Status: "modified"},
		{Path: "Banana.txt", Status: "removed"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	names := []string{}
	for _, r := range rows {
		names = append(names, r.Node.Name)
	}
	// Expected: apple.txt, Banana.txt, Zoo.txt
	expected := []string{"apple.txt", "Banana.txt", "Zoo.txt"}
	for i, name := range expected {
		if rows[i].Node.Name != name {
			t.Errorf("row %d: expected %q, got %q", i, name, rows[i].Node.Name)
		}
	}
}

func TestFlatten_CollapsedDirHidesChildren(t *testing.T) {
	files := []github.PRFile{
		{Path: "dir/a.txt", Status: "added"},
		{Path: "dir/b.txt", Status: "modified"},
	}
	root := BuildTree(files)

	// Collapse the dir
	rows := Flatten(root)
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows when expanded, got %d", len(rows))
	}

	rows[0].Node.Expanded = false
	rows = Flatten(root)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row when collapsed, got %d", len(rows))
	}
}

func TestFileRows(t *testing.T) {
	files := []github.PRFile{
		{Path: "dir/a.txt", Status: "added"},
		{Path: "dir/b.txt", Status: "modified"},
		{Path: "c.txt", Status: "removed"},
	}
	root := BuildTree(files)
	rows := Flatten(root)
	indexes := FileRows(rows)

	// Should have 3 file rows: dir is row 0, files are rows 1, 2, 3
	if len(indexes) != 3 {
		t.Fatalf("expected 3 file indexes, got %d", len(indexes))
	}
	if indexes[0] != 1 || indexes[1] != 2 || indexes[2] != 3 {
		t.Errorf("unexpected file indexes: %v", indexes)
	}
}

func TestBuildTree_RenamedFile(t *testing.T) {
	files := []github.PRFile{
		{Path: "new.txt", PrevPath: "old.txt", Status: "renamed"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Node.Path != "new.txt" {
		t.Errorf("renamed file should be at new path, got %q", rows[0].Node.Path)
	}
}

func TestBuildTree_SingleRootFile(t *testing.T) {
	files := []github.PRFile{
		{Path: "README.md", Status: "modified"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Node.Name != "README.md" {
		t.Errorf("expected README.md, got %q", rows[0].Node.Name)
	}
}

func TestRenderTreeRow_WidthNotExceeded(t *testing.T) {
	files := []github.PRFile{
		{Path: "very/long/path/to/some/file/with/a/very/long/name.txt", Status: "modified", Additions: 100, Deletions: 50},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	for _, width := range []int{40, 60, 80, 100} {
		for i, r := range rows {
			rendered := RenderTreeRow(r, false, false, width)
			w := ansi.StringWidth(rendered)
			if w > width {
				t.Errorf("row %d at width %d: got %d cells", i, width, w)
			}
		}
	}
}

func TestRenderTreeRow_SelectedContainsAccent(t *testing.T) {
	files := []github.PRFile{
		{Path: "file.txt", Status: "added"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	rendered := RenderTreeRow(rows[0], true, false, 80)
	stripped := ansi.Strip(rendered)
	if !strings.Contains(stripped, "▌") {
		t.Errorf("selected row should contain '▌', got %q", stripped)
	}
}

func TestRenderTreeRow_ViewedContainsCheckmark(t *testing.T) {
	files := []github.PRFile{
		{Path: "file.txt", Status: "added"},
	}
	root := BuildTree(files)
	rows := Flatten(root)

	rendered := RenderTreeRow(rows[0], false, true, 80)
	stripped := ansi.Strip(rendered)
	if !strings.Contains(stripped, "✓") {
		t.Errorf("viewed row should contain '✓', got %q", stripped)
	}
}

func TestRenderTreeRow_StatusLetters(t *testing.T) {
	tests := []struct {
		status   string
		expected string
	}{
		{"added", "A"},
		{"modified", "M"},
		{"changed", "M"},
		{"removed", "D"},
		{"renamed", "R"},
		{"copied", "C"},
	}

	for _, tt := range tests {
		files := []github.PRFile{
			{Path: "file.txt", Status: tt.status, Additions: 1, Deletions: 0},
		}
		root := BuildTree(files)
		rows := Flatten(root)

		rendered := RenderTreeRow(rows[0], false, false, 80)
		stripped := ansi.Strip(rendered)
		if !strings.Contains(stripped, tt.expected) {
			t.Errorf("status %q: expected letter %q in %q", tt.status, tt.expected, stripped)
		}
	}
}
