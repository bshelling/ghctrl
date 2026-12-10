// Package sys opens URLs, copies text, and locates this program's binary.
package sys

import (
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"strconv"

	"github.com/cli/go-gh/v2/pkg/browser"
)

// OpenURL opens u in the local browser.
func OpenURL(u string) error {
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

// Self is this program's absolute path, so launched tabs and panes run the
// same binary even when ~/.local/bin isn't on the PATH. Falls back to "ghctrl".
func Self() string {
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
	return exec.Command(Self(), ReviewArgs(repo, number)...)
}
