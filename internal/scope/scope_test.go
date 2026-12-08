package scope

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	repos := []string{"Org/App", "Org/lib"}
	cases := []struct{ sel, want string }{
		{"Org/lib", "Org/lib"},
		{"org/app", "Org/App"}, // case-insensitive, spelled as configured
		{"", "Org/App"},
		{"other/repo", "Org/App"},
	}
	for _, c := range cases {
		if got := Resolve(c.sel, repos); got != c.want {
			t.Errorf("Resolve(%q) = %q, want %q", c.sel, got, c.want)
		}
	}
	if got := Resolve("x/y", nil); got != "" {
		t.Errorf("Resolve with no repos = %q", got)
	}
}

func TestPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	cases := map[string]string{
		"":            "/state/ghctrl/scope-default",
		"block:1-17":  "/state/ghctrl/scope-block_1-17",
		"../../etc/x": "/state/ghctrl/scope-.._.._etc_x",
		"..":          "/state/ghctrl/scope-default",
	}
	for g, want := range cases {
		if got := Path(g); got != want {
			t.Errorf("Path(%q) = %q, want %q", g, got, want)
		}
		if filepath.Dir(Path(g)) != "/state/ghctrl" {
			t.Errorf("Path(%q) escapes Dir", g)
		}
	}
}

func TestWriteReadWatch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	w := NewWatcher("g")
	if got := w.Current(); got != "" {
		t.Fatalf("unset Current = %q", got)
	}
	if err := Write("g", "o/a"); err != nil {
		t.Fatal(err)
	}
	if got := Read("g"); got != "o/a" {
		t.Errorf("Read = %q", got)
	}
	if got := w.Current(); got != "o/a" {
		t.Errorf("Current = %q", got)
	}
	// Same size, different content: mtime must catch it. Force a distinct
	// mtime so the test doesn't depend on filesystem timestamp resolution.
	if err := Write("g", "o/b"); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(Path("g"))
	later := st.ModTime().Add(2e9)
	os.Chtimes(Path("g"), later, later)
	if got := w.Current(); got != "o/b" {
		t.Errorf("Current after change = %q", got)
	}
	if got := Read("other"); got != "" {
		t.Errorf("groups leak: %q", got)
	}
	entries, _ := os.ReadDir(Dir())
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
	os.Remove(Path("g"))
	if got := w.Current(); got != "" {
		t.Errorf("Current after delete = %q", got)
	}
}
