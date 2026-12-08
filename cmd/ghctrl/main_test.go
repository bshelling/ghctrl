package main

import (
	"io"
	"os"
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
		{[]string{"lua"}, "gh_dashboard"},
		{[]string{"rex-snippet"}, "ghctrl lua >"},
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

func TestUsageListsAllSections(t *testing.T) {
	u := usage()
	for _, s := range []string{"prs", "actions", "approvals", "mentions"} {
		if !strings.Contains(u, s) {
			t.Errorf("usage missing section %q", s)
		}
	}
}
