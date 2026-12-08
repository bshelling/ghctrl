package sys

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeRex installs a stub rex CLI in a temp dir, points REX_BIN_DIR at it,
// and empties PATH so a real rex is never run. The stub appends its argv
// (one line, space-joined) to the returned log file and exits with code.
func fakeRex(t *testing.T, code int, stderr string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + logPath + "'\n"
	if stderr != "" {
		script += "echo '" + stderr + "' >&2\n"
	}
	script += "exit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", dir)
	t.Setenv("PATH", t.TempDir())
	return logPath
}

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

// noRex hides every rex binary.
func noRex(t *testing.T) {
	t.Setenv("REX_BIN_DIR", "")
	t.Setenv("PATH", t.TempDir())
}

func TestInRex(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	if InRex() {
		t.Error("InRex with empty REX_BLOCK")
	}
	t.Setenv("REX_BLOCK", "block:1")
	if !InRex() {
		t.Error("!InRex with REX_BLOCK set")
	}
}

func TestRexBin(t *testing.T) {
	t.Run("REX_BIN_DIR wins", func(t *testing.T) {
		fakeRex(t, 0, "")
		if got := rexBin(); got != filepath.Join(os.Getenv("REX_BIN_DIR"), "rex") {
			t.Errorf("rexBin = %q", got)
		}
	})
	t.Run("directory named rex is skipped, falls back to PATH", func(t *testing.T) {
		binDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(binDir, "rex"), 0o755); err != nil {
			t.Fatal(err)
		}
		pathDir := t.TempDir()
		want := filepath.Join(pathDir, "rex")
		if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("REX_BIN_DIR", binDir)
		t.Setenv("PATH", pathDir)
		if got := rexBin(); got != want {
			t.Errorf("rexBin = %q, want %q", got, want)
		}
	})
	t.Run("not found", func(t *testing.T) {
		noRex(t)
		if got := rexBin(); got != "" {
			t.Errorf("rexBin = %q, want empty", got)
		}
	})
}

func TestReviewArgsAndCmd(t *testing.T) {
	want := []string{"review", "o/r", "42"}
	if got := ReviewArgs("o/r", 42); !reflect.DeepEqual(got, want) {
		t.Errorf("ReviewArgs = %v", got)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := ReviewCmd("o/r", 42)
	if cmd.Path != exe {
		t.Errorf("ReviewCmd path = %q, want own executable %q", cmd.Path, exe)
	}
	if !reflect.DeepEqual(cmd.Args[1:], want) {
		t.Errorf("ReviewCmd args = %v", cmd.Args)
	}
}

func TestOpenReviewTab(t *testing.T) {
	exe, _ := os.Executable()
	t.Run("runs rex with own binary", func(t *testing.T) {
		log := fakeRex(t, 0, "")
		if err := OpenReviewTab("o/r", 7); err != nil {
			t.Fatal(err)
		}
		want := []string{"run --shell=none -- " + exe + " review o/r 7"}
		if got := calls(t, log); !reflect.DeepEqual(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("rex failure includes its output", func(t *testing.T) {
		fakeRex(t, 3, "no session")
		err := OpenReviewTab("o/r", 7)
		if err == nil || !strings.Contains(err.Error(), "no session") {
			t.Errorf("err = %v, want rex output", err)
		}
	})
	t.Run("no rex", func(t *testing.T) {
		noRex(t)
		if err := OpenReviewTab("o/r", 7); err == nil {
			t.Error("want error without rex CLI")
		}
	})
}

func TestRenameRexWindow(t *testing.T) {
	t.Run("outside Rex is a no-op", func(t *testing.T) {
		log := fakeRex(t, 0, "")
		t.Setenv("REX_BLOCK", "")
		RenameRexWindow("PR #1")
		if got := calls(t, log); got != nil {
			t.Errorf("rex called outside Rex: %q", got)
		}
	})
	t.Run("inside Rex renames", func(t *testing.T) {
		log := fakeRex(t, 0, "")
		t.Setenv("REX_BLOCK", "block:1")
		RenameRexWindow("PR #1")
		want := []string{"window rename PR #1"}
		if got := calls(t, log); !reflect.DeepEqual(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
}

// OpenURL outside Rex launches the real browser, so only the Rex path is tested.
func TestOpenURLInRex(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:1")
	t.Run("uses rex open", func(t *testing.T) {
		log := fakeRex(t, 0, "")
		if err := OpenURL("https://example.com/x"); err != nil {
			t.Fatal(err)
		}
		want := []string{"open https://example.com/x"}
		if got := calls(t, log); !reflect.DeepEqual(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("rex failure surfaces output", func(t *testing.T) {
		fakeRex(t, 1, "client gone")
		err := OpenURL("https://example.com/x")
		if err == nil || !strings.Contains(err.Error(), "client gone") {
			t.Errorf("err = %v, want rex output", err)
		}
	})
}
