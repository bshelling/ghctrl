package zellij

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const panesJSON = `[
 {"id":0,"is_plugin":true,"exited":false,"terminal_command":null,"tab_name":"GitHub"},
 {"id":1,"is_plugin":false,"exited":false,"terminal_command":"/x/ghctrl sidebar --group g","tab_name":"GitHub"},
 {"id":2,"is_plugin":false,"exited":true,"terminal_command":"/x/ghctrl pane mentions --group g","tab_name":"GitHub"},
 {"id":3,"is_plugin":false,"exited":false,"terminal_command":"vim main.go","tab_name":"GitHub"},
 {"id":4,"is_plugin":false,"exited":false,"terminal_command":"/Users/x/.local/bin/ghctrl pane prs --group g","tab_name":"GitHub"},
 {"id":5,"is_plugin":false,"exited":false,"terminal_command":"ghctrl pane actions","tab_name":"GitHub"},
 {"id":6,"is_plugin":false,"exited":false,"terminal_command":null,"tab_name":"x"}
]`

// fakeZellij installs a stub zellij first (and only) on PATH. It appends its
// argv (one line, space-joined) to the returned log, prints panesJSON for
// `action list-panes --json`, and exits with code.
func fakeZellij(t *testing.T, code string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + logPath + "'\n" +
		"if [ \"$1 $2 $3\" = 'action list-panes --json' ]; then printf '%s' '" + panesJSON + "'; exit 0; fi\n" +
		"echo 'stub failure' >&2\nexit " + code + "\n"
	if code == "0" {
		script = strings.Replace(script, "echo 'stub failure' >&2\n", "", 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "zellij"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return logPath
}

func noZellij(t *testing.T) { t.Setenv("PATH", t.TempDir()) }

func calls(t *testing.T, logPath string) []string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestInZellij(t *testing.T) {
	outsideZellij(t)
	if InZellij() {
		t.Error("InZellij with empty ZELLIJ")
	}
	t.Setenv("ZELLIJ", "0")
	if !InZellij() {
		t.Error("!InZellij with ZELLIJ set")
	}
}

func TestLayout(t *testing.T) {
	with := Layout("/opt/my bin/ghctrl", "g1")
	for _, want := range []string{
		`layout {`, `command="/opt/my bin/ghctrl"`, `args "sidebar" "--group" "g1"`,
		`args "pane" "prs" "--group" "g1"`, `args "pane" "actions" "--group" "g1"`,
		`args "pane" "approvals" "--group" "g1"`, `args "pane" "mentions" "--group" "g1"`,
		`plugin location="tab-bar"`, `plugin location="status-bar"`, `size="16%"`,
	} {
		if !strings.Contains(with, want) {
			t.Errorf("layout lacks %q:\n%s", want, with)
		}
	}
	without := Layout("ghctrl", "")
	if strings.Contains(without, "--group") {
		t.Errorf("layout without group contains --group:\n%s", without)
	}
	for _, want := range []string{`args "sidebar"`, `args "pane" "prs"`, `args "pane" "mentions"`, `command="ghctrl"`} {
		if !strings.Contains(without, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
	if strings.Count(without, "{") != strings.Count(without, "}") {
		t.Error("unbalanced braces")
	}
}

func TestOpenReviewTab(t *testing.T) {
	t.Run("argv", func(t *testing.T) {
		log := fakeZellij(t, "0")
		if err := OpenReviewTab("/abs/ghctrl", "o/r", 7); err != nil {
			t.Fatal(err)
		}
		want := []string{"action new-tab --name PR #7 --close-on-exit -- /abs/ghctrl review o/r 7"}
		if got := calls(t, log); !reflect.DeepEqual(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("failure includes output", func(t *testing.T) {
		fakeZellij(t, "3")
		err := OpenReviewTab("/abs/ghctrl", "o/r", 7)
		if err == nil || !strings.Contains(err.Error(), "stub failure") {
			t.Errorf("err = %v, want zellij output", err)
		}
	})
	t.Run("no zellij", func(t *testing.T) {
		noZellij(t)
		if err := OpenReviewTab("/abs/ghctrl", "o/r", 7); err == nil {
			t.Error("want error without zellij")
		}
	})
}

func TestOpenDashboardInSession(t *testing.T) {
	t.Setenv("ZELLIJ", "0")
	log := fakeZellij(t, "0")
	if err := OpenDashboard("/abs/ghctrl", "g1"); err != nil {
		t.Fatal(err)
	}
	// The layout is multi-line, so the log spans several lines.
	b, _ := os.ReadFile(log)
	if !strings.HasPrefix(string(b), "action new-tab --name GitHub --layout-string layout {") {
		t.Fatalf("calls = %q", b)
	}
	if !strings.Contains(string(b), `args "pane" "prs" "--group" "g1"`) || !strings.Contains(string(b), "/abs/ghctrl") {
		t.Errorf("layout missing from argv: %s", b)
	}
	t.Run("failure includes output", func(t *testing.T) {
		fakeZellij(t, "2")
		err := OpenDashboard("/abs/ghctrl", "g1")
		if err == nil || !strings.Contains(err.Error(), "stub failure") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("no zellij", func(t *testing.T) {
		noZellij(t)
		if err := OpenDashboard("/abs/ghctrl", "g1"); err == nil {
			t.Error("want error without zellij")
		}
	})
}

// Outside a session OpenDashboard starts one attached to the terminal; test
// runs have no terminal on stdin, so it must refuse rather than launch
// zellij into nothing.
func TestOpenDashboardOutsideSessionNeedsTerminal(t *testing.T) {
	outsideZellij(t)
	log := fakeZellij(t, "0")
	err := OpenDashboard("/abs/ghctrl", "")
	if err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Fatalf("err = %v, want no-terminal error", err)
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("zellij was run: %q", got)
	}
}

func TestRefreshPanes(t *testing.T) {
	t.Run("writes to ghctrl pane panes only", func(t *testing.T) {
		t.Setenv("ZELLIJ", "0")
		log := fakeZellij(t, "0")
		n, err := RefreshPanes()
		if err != nil || n != 2 {
			t.Fatalf("n, err = %d, %v; want 2", n, err)
		}
		want := []string{
			"action list-panes --json",
			"action write-chars --pane-id terminal_4 \x12",
			"action write-chars --pane-id terminal_5 \x12",
		}
		if got := calls(t, log); !reflect.DeepEqual(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("not in zellij", func(t *testing.T) {
		outsideZellij(t)
		fakeZellij(t, "0")
		if _, err := RefreshPanes(); err == nil {
			t.Error("want error outside Zellij")
		}
	})
	t.Run("no zellij", func(t *testing.T) {
		t.Setenv("ZELLIJ", "0")
		noZellij(t)
		if _, err := RefreshPanes(); err == nil {
			t.Error("want error without zellij")
		}
	})
}

// outsideZellij clears every variable InZellij looks at, so tests behave the
// same when run inside a Zellij session.
func outsideZellij(t *testing.T) {
	t.Helper()
	for _, k := range []string{"ZELLIJ", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID"} {
		t.Setenv(k, "")
	}
}

func TestInZellijFromBackgroundRun(t *testing.T) {
	outsideZellij(t)
	t.Setenv("ZELLIJ_SESSION_NAME", "s")
	if !InZellij() {
		t.Error("ZELLIJ_SESSION_NAME alone should count as inside Zellij")
	}
}
