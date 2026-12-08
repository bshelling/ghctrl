// Package config loads ghctrl settings from ~/.config/ghctrl/config.yaml.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds user settings. Zero values are replaced by defaults in Load.
type Config struct {
	// Host is the GitHub host, e.g. github.com or a GHES hostname.
	// Empty means gh's default host.
	Host string `yaml:"host"`
	// PollInterval is how often each pane refreshes.
	PollInterval time.Duration `yaml:"poll_interval"`
	// Repos ("owner/name") are the only repos every pane looks at.
	Repos []string `yaml:"repos"`
	// MaxItems caps how many items each pane lists.
	MaxItems int `yaml:"max_items"`
	// MergeMethod is used by the PR merge action: squash, merge, or rebase.
	MergeMethod string `yaml:"merge_method"`
}

// Defaults returns the built-in configuration.
func Defaults() Config {
	return Config{
		PollInterval: 5 * time.Minute,
		MaxItems:     12,
		MergeMethod:  "squash",
	}
}

// Path returns the config file location, honoring $GHCTRL_CONFIG and $XDG_CONFIG_HOME.
func Path() string {
	if p := os.Getenv("GHCTRL_CONFIG"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "ghctrl", "config.yaml")
}

// Load reads the config file at path. A missing file yields Defaults().
func Load(path string) (Config, error) {
	cfg := Defaults()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, cfg.normalize()
}

func (c *Config) normalize() error {
	d := Defaults()
	if c.PollInterval <= 0 {
		c.PollInterval = d.PollInterval
	}
	if c.PollInterval < 15*time.Second {
		c.PollInterval = 15 * time.Second
	}
	switch {
	case c.MaxItems <= 0:
		c.MaxItems = d.MaxItems
	case c.MaxItems > 50:
		c.MaxItems = 50
	}
	seen := map[string]bool{}
	repos := c.Repos[:0]
	for _, r := range c.Repos {
		r = strings.TrimSpace(r)
		owner, name, ok := strings.Cut(r, "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("repos: %q must be owner/name", r)
		}
		if !seen[strings.ToLower(r)] {
			seen[strings.ToLower(r)] = true
			repos = append(repos, r)
		}
	}
	c.Repos = repos
	switch c.MergeMethod {
	case "":
		c.MergeMethod = d.MergeMethod
	case "squash", "merge", "rebase":
	default:
		return fmt.Errorf("merge_method must be squash, merge, or rebase; got %q", c.MergeMethod)
	}
	return nil
}
