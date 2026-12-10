package sections

import (
	"context"
	"fmt"
	"strings"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/ui"
)

// Actions is the viewer's recent workflow runs across discovered repos.
func Actions(d Deps) ui.Section {
	run := func(it ui.Item) github.WorkflowRun { return it.Data.(github.WorkflowRun) }
	return ui.Section{
		Name:         "actions",
		Title:        "My Actions",
		Empty:        "No recent workflow runs by you in the configured repos.",
		ShowProgress: true,
		Fetch: func(ctx context.Context) ([]ui.Item, error) {
			repos, err := d.repos(ctx)
			if err != nil {
				return nil, err
			}
			// One page per repo is enough: the pane shows at most MaxItems.
			runs, err := d.GH.MyRuns(ctx, repos, max(d.Cfg.MaxItems, 1))
			if err != nil {
				return nil, err
			}
			items := make([]ui.Item, len(runs))
			for i, r := range runs {
				items[i] = runItem(d, r)
			}
			d.withProgress(ctx, items, func(it ui.Item) (github.WorkflowRun, bool) { return run(it), true })
			return items, nil
		},
		Actions: []ui.Action{
			{
				Key: "r", Help: "rerun failed",
				When: func(it ui.Item) bool { return run(it).Failed() },
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					r := run(it)
					return "Re-running failed jobs", d.GH.RerunFailed(ctx, r.Repo(), r.ID)
				},
			},
			{
				Key: "R", Help: "rerun all",
				When: func(it ui.Item) bool { return !run(it).Active() },
				Confirm: func(it ui.Item) string {
					return fmt.Sprintf("Re-run all jobs of %s #%d?", run(it).Name, run(it).RunNumber)
				},
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					r := run(it)
					return "Re-running all jobs", d.GH.Rerun(ctx, r.Repo(), r.ID)
				},
			},
			{
				Key: "x", Help: "cancel",
				When:    func(it ui.Item) bool { return run(it).Active() },
				Confirm: func(it ui.Item) string { return fmt.Sprintf("Cancel %s #%d?", run(it).Name, run(it).RunNumber) },
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					r := run(it)
					return "Cancel requested", d.GH.CancelRun(ctx, r.Repo(), r.ID)
				},
			},
		},
		Status: func(items []ui.Item) progstatus.Report {
			return runsStatus(items, run)
		},
	}
}

// runsStatus: working while anything runs; error if the newest finished run
// failed; otherwise idle.
func runsStatus(items []ui.Item, run func(ui.Item) github.WorkflowRun) progstatus.Report {
	active := 0
	var latest *github.WorkflowRun
	for _, it := range items {
		r := run(it)
		if r.Active() {
			active++
		} else if latest == nil {
			latest = &r // items are newest-first
		}
	}
	base := progstatus.Report{Title: "My Actions"}
	switch {
	case active > 0:
		base.State, base.Msg = progstatus.Working, plural(active, "run")+" in progress"
	case latest != nil && latest.Failed():
		base.State, base.Msg = progstatus.Error, fmt.Sprintf("%s failed in %s", latest.Name, latest.Repo())
	default:
		base.State, base.Msg = progstatus.Idle, plural(len(items), "recent run")
	}
	return base
}

func runIcon(r github.WorkflowRun) string {
	switch {
	case r.Status == "waiting":
		return yellow.Render("⏸")
	case r.Active():
		return yellow.Render("●")
	case r.Conclusion == "success":
		return green.Render("✓")
	case r.Failed():
		return red.Render("✗")
	case r.Conclusion == "cancelled" || r.Conclusion == "skipped":
		return gray.Render("⊘")
	}
	return gray.Render("·")
}

func runItem(d Deps, r github.WorkflowRun) ui.Item {
	state := r.Status
	if r.Status == "completed" {
		state = r.Conclusion
	}
	sub := []string{d.repoLabel(r.Repo()), blue.Render(r.Branch), r.Event, strings.ReplaceAll(state, "_", " "), ago(r.CreatedAt)}
	if r.Attempt > 1 {
		sub = append(sub, fmt.Sprintf("attempt %d", r.Attempt))
	}
	head := fmt.Sprintf("%s #%d", r.Name, r.RunNumber)
	if r.Title != "" && r.Title != r.Name {
		head += " — " + r.Title
	}
	body := fmt.Sprintf("Workflow: %s\nRun:      #%d (attempt %d)\nRepo:     %s\nBranch:   %s\nEvent:    %s\nStatus:   %s\nStarted:  %s\nUpdated:  %s",
		r.Name, r.RunNumber, r.Attempt, r.Repo(), r.Branch, r.Event, state,
		r.CreatedAt.Local().Format("2006-01-02 15:04"), r.UpdatedAt.Local().Format("2006-01-02 15:04"))
	return ui.Item{
		Key: fmt.Sprint(r.ID), Icon: runIcon(r), Head: head,
		Sub: strings.Join(sub, " · "), Body: body, URL: r.URL, Data: r,
		Progress: -1, // filled in by Deps.withProgress
		Tone:     runTone(r),
	}
}

// runTone is muted red for runs that failed or were cancelled, so their
// partial bar reads as "stopped here"; green otherwise.
func runTone(r github.WorkflowRun) ui.Tone {
	if r.Failed() || (r.Status == "completed" && r.Conclusion == "cancelled") {
		return ui.ToneBad
	}
	return ui.ToneOK
}
