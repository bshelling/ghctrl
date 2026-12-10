package main

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseReviewTarget(t *testing.T) {
	ok := []struct {
		args []string
		repo string
		n    int
	}{
		{[]string{"o/r", "12"}, "o/r", 12},
		{[]string{"o/r", "#12"}, "o/r", 12},
		{[]string{"o/r#12"}, "o/r", 12},
		{[]string{"https://github.com/o/r/pull/12"}, "o/r", 12},
		{[]string{"https://github.com/o/r/pull/12/files"}, "o/r", 12},
		{[]string{"https://ghes.example.com/o/r/pull/3/"}, "o/r", 3},
	}
	for _, tc := range ok {
		repo, n, err := parseReviewTarget(tc.args)
		if err != nil || repo != tc.repo || n != tc.n {
			t.Errorf("parseReviewTarget(%q) = %q, %d, %v; want %q, %d", tc.args, repo, n, err, tc.repo, tc.n)
		}
	}

	bad := [][]string{
		nil,
		{},
		{"o/r"},
		{"o/r", "0"},
		{"o/r", "-1"},
		{"o/r", "abc"},
		{"or", "1"},
		{"o/r/x", "1"},
		{"o/r", "1", "extra"},
		{"o/r#"},
		{"o/r#0"},
		{"or#1"},
		{"o/r/x#1"},
		{"https://github.com/o/r/issues/12"},
		{"https://github.com/o/r/pull/abc"},
		{"https://github.com/o/r/pull/0"},
		{"https://github.com/o/r"},
	}
	for _, args := range bad {
		if repo, n, err := parseReviewTarget(args); err == nil {
			t.Errorf("parseReviewTarget(%q) = %q, %d; want error", args, repo, n)
		}
	}
}

// captureStdout runs f and returns what it printed to os.Stdout.
func captureStdout(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	ferr := f()
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out), ferr
}

func TestRunErrors(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "missing command"},
		{[]string{"bogus"}, `unknown command "bogus"`},
		{[]string{"pane"}, "pane needs a section"},
		{[]string{"pane", "prs", "x"}, "pane needs a section"},
		{[]string{"pane", "prs", "--group"}, "pane needs a section"},
		{[]string{"pane", "--group", "g"}, "pane needs a section"},
		{[]string{"sidebar", "extra"}, "sidebar takes only --group"},
		{[]string{"sidebar", "--group="}, "sidebar takes only --group"},
		{[]string{"list"}, "list needs a section"},
		{[]string{"review"}, "review needs"},
		{[]string{"review", "o/r", "nope"}, "review needs"},
	}
	for _, tc := range cases {
		err := run(tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("run(%q) = %v; want error containing %q", tc.args, err, tc.want)
			continue
		}
		if !strings.Contains(err.Error(), "usage:") {
			t.Errorf("run(%q) error lacks usage: %v", tc.args, err)
		}
	}
}

func TestRunInfoCommands(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"version"}, version + "\n"},
		{[]string{"--version"}, version + "\n"},
		{[]string{"-v"}, version + "\n"},
		{[]string{"help"}, "usage:"},
		{[]string{"-h"}, "ghctrl review <owner/repo> <number>"},
		{[]string{"layout"}, `layout {`},
		{[]string{"layout"}, `"pane" "prs"`},
		{[]string{"layout", "--group", "g"}, `"--group" "g"`},
		{[]string{"zellij-snippet"}, "Alt g"},
		{[]string{"zellij-snippet"}, "ghctrl layout"},
	}
	for _, tc := range cases {
		out, err := captureStdout(t, func() error { return run(tc.args) })
		if err != nil {
			t.Errorf("run(%q): %v", tc.args, err)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("run(%q) output %q lacks %q", tc.args, out, tc.want)
		}
	}
}

func TestLayoutDefaultHasNoGroup(t *testing.T) {
	out, err := captureStdout(t, func() error { return run([]string{"layout"}) })
	if err != nil || strings.Contains(out, "--group") {
		t.Errorf("layout default: err=%v, output has --group:\n%s", err, out)
	}
}

func TestUsageListsAllSections(t *testing.T) {
	u := usage()
	for _, s := range []string{"prs", "actions", "approvals", "mentions"} {
		if !strings.Contains(u, s) {
			t.Errorf("usage missing section %q", s)
		}
	}
}

func TestParseGroup(t *testing.T) {
	cases := []struct {
		args  []string
		rest  []string
		group string
	}{
		{[]string{"prs"}, []string{"prs"}, "default"},
		{nil, nil, "default"},
		{[]string{"prs", "--group", "dash-1"}, []string{"prs"}, "dash-1"},
		{[]string{"--group", "dash-1", "prs"}, []string{"prs"}, "dash-1"},
		{[]string{"--group=dash-2", "prs"}, []string{"prs"}, "dash-2"},
	}
	for _, c := range cases {
		rest, group, err := parseGroup(c.args)
		if err != nil || group != c.group || !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("parseGroup(%q) = %q, %q, %v; want %q, %q", c.args, rest, group, err, c.rest, c.group)
		}
	}
	for _, bad := range [][]string{{"--group"}, {"prs", "--group", ""}, {"--group="}} {
		if _, _, err := parseGroup(bad); err == nil {
			t.Errorf("parseGroup(%q): want error", bad)
		}
	}
}
