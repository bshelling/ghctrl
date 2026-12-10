// Command ghctrl shows GitHub PRs, Actions runs, approval requests, and
// mentions in Zellij panes.
//
//	ghctrl pane <prs|actions|approvals|mentions>   run one pane
//	ghctrl sidebar                                   run the repo picker
//	ghctrl dashboard                                 open the dashboard in Zellij
//	ghctrl layout                                    print the dashboard KDL layout
//	ghctrl refresh                                   refresh every ghctrl pane
//	ghctrl zellij-snippet                            print Zellij setup instructions
//	ghctrl version
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/bshelling/ghctrl/internal/config"
	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/review"
	"github.com/bshelling/ghctrl/internal/scope"
	"github.com/bshelling/ghctrl/internal/sections"
	"github.com/bshelling/ghctrl/internal/sidebar"
	"github.com/bshelling/ghctrl/internal/sys"
	"github.com/bshelling/ghctrl/internal/ui"
	"github.com/bshelling/ghctrl/internal/zellij"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ghctrl:", err)
		os.Exit(1)
	}
}

func usage() string {
	return `usage:
  ghctrl pane <` + strings.Join(sections.Names, "|") + `> [--group id]
                        run one pane, scoped to the repo picked in the sidebar
  ghctrl sidebar [--group id]
                        pick the repo the dashboard's panes show
  ghctrl list <section> print one section as plain text and exit
  ghctrl review <owner/repo> <number>   review a PR: updates, file tree, diffs
                                        (also owner/repo#N or a PR URL)
  ghctrl dashboard      open the dashboard (sidebar + 4 panes) in a Zellij tab,
                        or a new Zellij session when run outside Zellij
  ghctrl layout [--group id]
                        print the dashboard as a Zellij KDL layout
  ghctrl refresh        refresh every ghctrl pane in the Zellij session
  ghctrl zellij-snippet print Zellij setup: layout file and keybindings
  ghctrl version`
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing command\n%s", usage())
	}
	switch args[0] {
	case "pane":
		rest, group, err := parseGroup(args[1:])
		if err != nil || len(rest) != 1 {
			return fmt.Errorf("pane needs a section\n%s", usage())
		}
		return runPane(rest[0], group)
	case "sidebar":
		rest, group, err := parseGroup(args[1:])
		if err != nil || len(rest) != 0 {
			return fmt.Errorf("sidebar takes only --group\n%s", usage())
		}
		return runSidebar(group)
	case "list":
		if len(args) != 2 {
			return fmt.Errorf("list needs a section\n%s", usage())
		}
		return runList(args[1])
	case "review":
		repo, n, err := parseReviewTarget(args[1:])
		if err != nil {
			return fmt.Errorf("%v\n%s", err, usage())
		}
		return runReview(repo, n)
	case "dashboard":
		if len(args) != 1 {
			return fmt.Errorf("dashboard takes no arguments\n%s", usage())
		}
		group := "dash-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		return zellij.OpenDashboard(sys.Self(), group)
	case "layout":
		rest, group, err := parseGroup(args[1:])
		if err != nil || len(rest) != 0 {
			return fmt.Errorf("layout takes only --group\n%s", usage())
		}
		if !hasGroupFlag(args[1:]) {
			group = "" // static layout: panes use the default group
		}
		fmt.Print(zellij.Layout("ghctrl", group))
		return nil
	case "refresh":
		if len(args) != 1 {
			return fmt.Errorf("refresh takes no arguments\n%s", usage())
		}
		n, err := zellij.RefreshPanes()
		if err != nil {
			return err
		}
		fmt.Printf("refreshed %d panes\n", n)
		return nil
	case "zellij-snippet":
		printSnippet()
		return nil
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		fmt.Println(usage())
		return nil
	}
	return fmt.Errorf("unknown command %q\n%s", args[0], usage())
}

// parseGroup removes "--group id" (or "--group=id") from args. The group
// names the dashboard whose sidebar selection a pane follows.
func parseGroup(args []string) (rest []string, group string, err error) {
	group = scope.DefaultGroup
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--group":
			if i+1 >= len(args) || args[i+1] == "" {
				return nil, "", errors.New("--group needs a value")
			}
			group = args[i+1]
			i++
		case strings.HasPrefix(a, "--group="):
			if group = strings.TrimPrefix(a, "--group="); group == "" {
				return nil, "", errors.New("--group needs a value")
			}
		default:
			rest = append(rest, a)
		}
	}
	return rest, group, nil
}

// hasGroupFlag reports whether args contain --group.
func hasGroupFlag(args []string) bool {
	for _, a := range args {
		if a == "--group" || strings.HasPrefix(a, "--group=") {
			return true
		}
	}
	return false
}

func setup(emitter *progstatus.Emitter) (sections.Deps, error) {
	cfg, err := config.Load(config.Path())
	if err != nil {
		return sections.Deps{}, err
	}
	gh, err := github.New(cfg.Host)
	if err != nil {
		return sections.Deps{}, err
	}
	return sections.Deps{
		GH:  gh,
		Cfg: cfg,
		Env: ui.Env{
			Interval:      cfg.PollInterval,
			MaxItems:      cfg.MaxItems,
			Emitter:       emitter,
			RateRemaining: gh.RateRemaining,
			Open:          sys.OpenURL,
			Copy:          sys.Copy,
		},
	}, nil
}

func runPane(name, group string) error {
	emitter := progstatus.NewEmitter()
	deps, err := setup(emitter)
	if err != nil {
		return err
	}
	// Panes show one repo at a time: the sidebar's pick for this group.
	w, repos := scope.NewWatcher(group), deps.Cfg.Repos
	deps.Env.Scope = func() string { return scope.Resolve(w.Current(), repos) }
	deps.Scoped = true
	sec, err := sections.ByName(name, deps)
	if err != nil {
		return err
	}
	defer emitter.Clear()
	_, err = tea.NewProgram(ui.New(sec, deps.Env), tea.WithAltScreen()).Run()
	return err
}

// runList fetches a section once and prints it as plain text (no TUI, no
// program status). Handy for scripting and for checking auth/config.
func runList(name string) error {
	deps, err := setup(progstatus.NewEmitterTo(io.Discard))
	if err != nil {
		return err
	}
	sec, err := sections.ByName(name, deps)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	items, err := sec.Fetch(ctx)
	if errors.Is(err, ui.ErrNotConfigured) {
		return fmt.Errorf("no repos configured; add `repos:` to %s", config.Path())
	}
	if err != nil {
		return err
	}
	shown := items
	if n := deps.Cfg.MaxItems; len(shown) > n {
		shown = shown[:n]
		fmt.Printf("%s (%d of %d)\n", sec.Title, n, len(items))
	} else {
		fmt.Printf("%s (%d)\n", sec.Title, len(items))
	}
	for _, it := range shown {
		title := ansi.Strip(it.Title())
		if sec.ShowProgress && it.Progress >= 0 {
			title += fmt.Sprintf(" [%d%%]", it.Progress)
		}
		fmt.Printf("%s\n    %s\n    %s\n", title, ansi.Strip(it.Sub), it.URL)
	}
	if sec.Status != nil {
		r := sec.Status(items)
		fmt.Printf("status: %s %s %s\n", r.State, r.Kind, r.Msg)
	}
	return nil
}

// runSidebar runs the repo picker for a dashboard group. It needs only the
// config, not GitHub auth.
func runSidebar(group string) error {
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	if group != scope.DefaultGroup {
		// Per-dashboard groups are one-off; don't leave a file per dashboard.
		defer os.Remove(scope.Path(group))
	}
	_, err = tea.NewProgram(sidebar.New(group, cfg.Repos), tea.WithAltScreen()).Run()
	return err
}

// printSnippet installs nothing; it prints the Zellij setup steps.
func printSnippet() {
	fmt.Print(`# 1. Save the dashboard layout:
mkdir -p ~/.config/zellij/layouts && ghctrl layout > ~/.config/zellij/layouts/ghctrl.kdl

# Open it as a new session, or as a tab in the current one:
zellij --layout ghctrl
zellij action new-tab --layout ghctrl

# 2. Add keybindings to ~/.config/zellij/config.kdl (ghctrl must be on the
# PATH Zellij was started with):
keybinds {
    shared_except "locked" {
        bind "Alt g" { Run "ghctrl" "dashboard" { background true; }; }
        bind "Alt r" { Run "ghctrl" "refresh" { background true; }; }
    }
}
`)
}

// parseReviewTarget accepts "owner/repo N", "owner/repo#N", or a PR URL
// like https://github.com/owner/repo/pull/N.
func parseReviewTarget(args []string) (string, int, error) {
	bad := errors.New("review needs <owner/repo> <number>, owner/repo#N, or a PR URL")
	switch len(args) {
	case 2:
		n, err := strconv.Atoi(strings.TrimPrefix(args[1], "#"))
		if err != nil || n <= 0 || strings.Count(args[0], "/") != 1 {
			return "", 0, bad
		}
		return args[0], n, nil
	case 1:
		t := args[0]
		if i := strings.Index(t, "://"); i >= 0 {
			// https://host/owner/repo/pull/N[/...]
			parts := strings.Split(strings.Trim(t[i+3:], "/"), "/")
			if len(parts) >= 5 && parts[3] == "pull" {
				if n, err := strconv.Atoi(parts[4]); err == nil && n > 0 {
					return parts[1] + "/" + parts[2], n, nil
				}
			}
			return "", 0, bad
		}
		repo, num, ok := strings.Cut(t, "#")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n <= 0 || strings.Count(repo, "/") != 1 {
			return "", 0, bad
		}
		return repo, n, nil
	}
	return "", 0, bad
}

// runReview runs the full-screen PR review view. Zellij names the
// tab when it opens it.
func runReview(repo string, n int) error {
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	gh, err := github.New(cfg.Host)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(review.New(gh, repo, n, sys.OpenURL), tea.WithAltScreen()).Run()
	return err
}
