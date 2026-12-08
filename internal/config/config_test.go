package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingUsesDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PollInterval != 5*time.Minute || cfg.MaxItems != 12 || cfg.MergeMethod != "squash" || len(cfg.Repos) != 0 {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadParsesAndClamps(t *testing.T) {
	cfg, err := Load(write(t, "poll_interval: 5s\nmax_items: 500\nrepos: [o/a, ' o/b ', O/A]\nmerge_method: rebase\nmax_repos: 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PollInterval != 15*time.Second {
		t.Errorf("poll_interval not clamped: %v", cfg.PollInterval)
	}
	if cfg.MaxItems != 50 {
		t.Errorf("max_items not clamped: %d", cfg.MaxItems)
	}
	if len(cfg.Repos) != 2 || cfg.Repos[0] != "o/a" || cfg.Repos[1] != "o/b" {
		t.Errorf("repos not trimmed/deduped: %v", cfg.Repos)
	}
	if cfg.MergeMethod != "rebase" {
		t.Errorf("merge_method: %s", cfg.MergeMethod)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	for _, body := range []string{
		"merge_method: yolo\n",
		"repos: [justaname]\n",
		"repos: [a/b/c]\n",
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("expected error for %q", body)
		}
	}
}
