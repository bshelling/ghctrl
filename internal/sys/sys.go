// Package sys opens URLs and copies text in a way that works when the pane
// runs on a remote Rex server.
package sys

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cli/go-gh/v2/pkg/browser"
)

// InRex reports whether this process runs inside a Rex terminal block.
func InRex() bool { return os.Getenv("REX_BLOCK") != "" }

// rexBin finds the rex CLI: $REX_BIN_DIR/rex, then PATH.
func rexBin() string {
	if d := os.Getenv("REX_BIN_DIR"); d != "" {
		p := filepath.Join(d, "rex")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	return ""
}

// OpenURL opens u on the Rex client's machine (`rex open`) when inside Rex,
// otherwise in the local browser.
func OpenURL(u string) error {
	if InRex() {
		if bin := rexBin(); bin != "" {
			out, err := exec.Command(bin, "open", u).CombinedOutput()
			if err != nil {
				return errors.New(string(out))
			}
			return nil
		}
	}
	return browser.New("", io.Discard, io.Discard).Browse(u)
}

// Copy places text on the clipboard via OSC 52, which the terminal forwards
// to the client's clipboard even over remote connections.
func Copy(text string) error {
	f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.WriteString(f, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(text))+"\a")
	return err
}

// self is this program's path, so launched review tabs run the same binary
// even when ~/.local/bin isn't on the login PATH.
func self() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return "ghctrl"
}

// ReviewArgs are the arguments for `ghctrl review`.
func ReviewArgs(repo string, number int) []string {
	return []string{"review", repo, strconv.Itoa(number)}
}

// ReviewCmd runs the PR review view in the current terminal.
func ReviewCmd(repo string, number int) *exec.Cmd {
	return exec.Command(self(), ReviewArgs(repo, number)...)
}

// OpenReviewTab opens the PR review view in a new Rex tab.
func OpenReviewTab(repo string, number int) error {
	bin := rexBin()
	if bin == "" {
		return errors.New("rex CLI not found")
	}
	args := append([]string{"run", "--shell=none", "--", self()}, ReviewArgs(repo, number)...)
	if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("rex run: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RenameRexWindow labels the Rex window this process runs in. No-op outside Rex.
func RenameRexWindow(label string) {
	if !InRex() {
		return
	}
	if bin := rexBin(); bin != "" {
		_ = exec.Command(bin, "window", "rename", label).Run()
	}
}
