// Package zellij integrates ghctrl with the Zellij terminal multiplexer:
// the dashboard layout, review tabs, and refreshing every ghctrl pane.
package zellij

import (
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/term"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// InZellij reports whether this process runs inside a Zellij session.
// Panes get ZELLIJ; commands started from a keybinding with
// `Run ... { background true }` are only documented to get the pane/session
// variables, so those count too.
func InZellij() bool {
	return os.Getenv("ZELLIJ") != "" || os.Getenv("ZELLIJ_SESSION_NAME") != "" || os.Getenv("ZELLIJ_PANE_ID") != ""
}

// bin finds the zellij CLI on PATH, or "" when missing.
func bin() string {
	if p, err := exec.LookPath("zellij"); err == nil {
		return p
	}
	return ""
}

var errNoZellij = errors.New("zellij not found on PATH")

// Layout returns the KDL dashboard layout: a repo sidebar beside a 2x2 grid
// of panes. bin is the ghctrl executable; group is passed to the sidebar and
// panes as --group, or omitted when empty.
func Layout(bin, group string) string {
	b := strconv.Quote(bin)
	grp := ""
	if group != "" {
		grp = ` "--group" ` + strconv.Quote(group)
	}
	cmdPane := func(indent, size string, args ...string) string {
		var sb strings.Builder
		sb.WriteString(indent + "pane " + size + "command=" + b + " close_on_exit=true {\n")
		sb.WriteString(indent + "    args")
		for _, a := range args {
			sb.WriteString(" " + strconv.Quote(a))
		}
		sb.WriteString(grp + "\n" + indent + "}\n")
		return sb.String()
	}
	var sb strings.Builder
	sb.WriteString("layout {\n")
	sb.WriteString("    pane size=1 borderless=true {\n        plugin location=\"tab-bar\"\n    }\n")
	sb.WriteString("    pane split_direction=\"vertical\" {\n")
	sb.WriteString(cmdPane("        ", "size=\"16%\" ", "sidebar"))
	sb.WriteString("        pane split_direction=\"horizontal\" {\n")
	rows := [][2]string{{"prs", "actions"}, {"approvals", "mentions"}}
	for _, r := range rows {
		sb.WriteString("            pane split_direction=\"vertical\" {\n")
		for _, s := range r {
			sb.WriteString(cmdPane("                ", "", "pane", s))
		}
		sb.WriteString("            }\n")
	}
	sb.WriteString("        }\n    }\n")
	sb.WriteString("    pane size=1 borderless=true {\n        plugin location=\"status-bar\"\n    }\n}\n")
	return sb.String()
}

// OpenDashboard opens the dashboard: a new "GitHub" tab inside Zellij, or a
// new Zellij session attached to this terminal otherwise.
func OpenDashboard(ghctrlBin, group string) error {
	z := bin()
	if z == "" {
		return errNoZellij
	}
	layout := Layout(ghctrlBin, group)
	if InZellij() {
		out, err := exec.Command(z, "action", "new-tab", "--name", "GitHub", "--layout-string", layout).CombinedOutput()
		if err != nil {
			return fmt.Errorf("zellij new-tab: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	// Starting a session takes over the terminal; without one (e.g. a
	// background keybinding whose environment lacked Zellij's variables)
	// that would hang invisibly, so fail instead.
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("not inside a Zellij session and no terminal to start one in")
	}
	f, err := os.CreateTemp("", "ghctrl-*.kdl")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(layout); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	cmd := exec.Command(z, "--layout", f.Name())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// OpenReviewTab opens the PR review view in a new tab that closes when the
// view exits.
func OpenReviewTab(ghctrlBin, repo string, number int) error {
	z := bin()
	if z == "" {
		return errNoZellij
	}
	args := []string{"action", "new-tab", "--name", fmt.Sprintf("PR #%d", number), "--close-on-exit", "--",
		ghctrlBin, "review", repo, strconv.Itoa(number)}
	if out, err := exec.Command(z, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("zellij new-tab: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type paneInfo struct {
	ID              int    `json:"id"`
	IsPlugin        bool   `json:"is_plugin"`
	Exited          bool   `json:"exited"`
	TerminalCommand string `json:"terminal_command"`
}

// isGhctrlPane reports whether cmd is a `ghctrl pane ...` invocation.
func isGhctrlPane(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) >= 2 && filepath.Base(f[0]) == "ghctrl" && f[1] == "pane"
}

// RefreshPanes types ctrl+r into every live ghctrl section pane in the
// session and returns how many it reached. Individual write failures are
// skipped; only failing to list panes is an error.
func RefreshPanes() (int, error) {
	if !InZellij() {
		return 0, errors.New("not inside a Zellij session")
	}
	z := bin()
	if z == "" {
		return 0, errNoZellij
	}
	out, err := exec.Command(z, "action", "list-panes", "--json").Output()
	if err != nil {
		return 0, fmt.Errorf("zellij list-panes: %v", err)
	}
	var panes []paneInfo
	if err := json.Unmarshal(out, &panes); err != nil {
		return 0, fmt.Errorf("zellij list-panes: %v", err)
	}
	n := 0
	for _, p := range panes {
		if p.IsPlugin || p.Exited || !isGhctrlPane(p.TerminalCommand) {
			continue
		}
		id := "terminal_" + strconv.Itoa(p.ID)
		if exec.Command(z, "action", "write-chars", "--pane-id", id, "\x12").Run() == nil {
			n++
		}
	}
	return n, nil
}
