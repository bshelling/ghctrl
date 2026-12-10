// Package sections defines the four ghctrl panes on top of internal/ui.
package sections

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/bshelling/ghctrl/internal/config"
	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/sys"
	"github.com/bshelling/ghctrl/internal/ui"
	"github.com/bshelling/ghctrl/internal/zellij"
)

// Deps are shared by all sections.
type Deps struct {
	GH  *github.Client
	Cfg config.Config
	Env ui.Env
	// Scoped panes show one repo at a time (Env.Scope is set).
	Scoped bool
}

// Names lists sections in dashboard order.
var Names = []string{"prs", "actions", "approvals", "mentions"}

// ByName builds a section.
func ByName(name string, d Deps) (ui.Section, error) {
	switch name {
	case "prs":
		return PRs(d), nil
	case "actions":
		return Actions(d), nil
	case "approvals":
		return Approvals(d), nil
	case "mentions":
		return Mentions(d), nil
	}
	return ui.Section{}, fmt.Errorf("unknown section %q (want one of %v)", name, Names)
}

var (
	green  = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	red    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	yellow = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	gray   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	blue   = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
)

// ago formats a past time compactly: 5m, 3h, 2d.
func ago(t time.Time) string {
	return agoFrom(t, time.Now())
}

func agoFrom(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func plural(n int, s string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, s)
	}
	return fmt.Sprintf("%d %ss", n, s)
}

// withProgress fills Item.Progress for the items that will be displayed
// (the first MaxItems) whose run() reports a workflow run. Lookups run 5 at
// a time; a failed lookup leaves that item's bar blank (Progress -1).
func (d Deps) withProgress(ctx context.Context, items []ui.Item, run func(ui.Item) (github.WorkflowRun, bool)) {
	n := len(items)
	if d.Cfg.MaxItems > 0 {
		n = min(n, d.Cfg.MaxItems)
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i := range items[:n] {
		r, ok := run(items[i])
		if !ok {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(it *ui.Item) {
			defer wg.Done()
			defer func() { <-sem }()
			p, err := d.GH.RunProgress(ctx, r)
			if err != nil {
				it.Progress = -1
				return
			}
			it.Progress = p
			it.Body += fmt.Sprintf("\nProgress: %d%%", p)
		}(&items[i])
	}
	wg.Wait()
}

// viewChangesAction opens the PR review view (updates, file tree, diffs):
// in a new Zellij tab inside Zellij, otherwise full-screen in this terminal.
func viewChangesAction(pr func(ui.Item) (github.PullRequest, bool)) ui.Action {
	return ui.Action{
		Key: "v", Help: "view changes", Local: true,
		When: func(it ui.Item) bool { _, ok := pr(it); return ok },
		Exec: func(it ui.Item) *exec.Cmd {
			if zellij.InZellij() {
				return nil // Run opens a tab instead
			}
			p, _ := pr(it)
			return sys.ReviewCmd(p.Repo, p.Number)
		},
		Run: func(_ context.Context, it ui.Item, _ string) (string, error) {
			p, _ := pr(it)
			if err := zellij.OpenReviewTab(sys.Self(), p.Repo, p.Number); err != nil {
				return "", err
			}
			return fmt.Sprintf("Opened PR #%d in a new tab", p.Number), nil
		},
	}
}

// repos returns the repos a fetch covers: the pane's scope (the repo picked
// in the dashboard sidebar, see ui.ScopeFrom) when set, otherwise every
// configured repo; ui.ErrNotConfigured when none are configured.
func (d Deps) repos(ctx context.Context) ([]string, error) {
	if len(d.Cfg.Repos) == 0 {
		return nil, ui.ErrNotConfigured
	}
	if s := ui.ScopeFrom(ctx); s != "" {
		return []string{s}, nil
	}
	return d.Cfg.Repos, nil
}

// repoLabel shortens "owner/name" to "name" when panes show a single repo
// (one configured, or Scoped to the sidebar's pick), since the owner is then
// redundant and pane width is scarce.
func (d Deps) repoLabel(full string) string {
	if d.Scoped || len(d.Cfg.Repos) == 1 {
		if _, name, ok := strings.Cut(full, "/"); ok {
			return name
		}
	}
	return full
}
