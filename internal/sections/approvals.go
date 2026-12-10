package sections

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/ui"
)

// Approvals combines PR review requests and deployment gates awaiting the viewer.
func Approvals(d Deps) ui.Section {
	isPR := func(it ui.Item) bool { _, ok := it.Data.(github.PullRequest); return ok }
	isDeploy := func(it ui.Item) bool { _, ok := it.Data.(github.PendingDeployment); return ok }

	return ui.Section{
		Name:         "approvals",
		Title:        "Approval Requests",
		Empty:        "Nothing in the configured repos awaits your review or approval.",
		ShowProgress: true, // deployment gates only; PR rows stay blank
		Fetch: func(ctx context.Context) ([]ui.Item, error) {
			repos, err := d.repos(ctx)
			if err != nil {
				return nil, err
			}
			prs, err := d.GH.ReviewRequests(ctx, repos)
			if err != nil {
				return nil, err
			}
			deps, err := d.GH.PendingDeployments(ctx, repos)
			if err != nil {
				return nil, err
			}
			type sortable struct {
				at time.Time
				it ui.Item
			}
			var all []sortable
			for _, p := range deps {
				all = append(all, sortable{p.Run.CreatedAt, deployItem(d, p)})
			}
			for _, p := range prs {
				all = append(all, sortable{p.UpdatedAt, reviewItem(d, p)})
			}
			// Deployments first (they block pipelines), then newest first.
			sort.SliceStable(all, func(i, j int) bool {
				di, dj := isDeploy(all[i].it), isDeploy(all[j].it)
				if di != dj {
					return di
				}
				return all[i].at.After(all[j].at)
			})
			items := make([]ui.Item, len(all))
			for i, s := range all {
				items[i] = s.it
			}
			d.withProgress(ctx, items, func(it ui.Item) (github.WorkflowRun, bool) {
				pd, ok := it.Data.(github.PendingDeployment)
				return pd.Run, ok
			})
			return items, nil
		},
		Actions: []ui.Action{
			viewChangesAction(func(it ui.Item) (github.PullRequest, bool) {
				p, ok := it.Data.(github.PullRequest)
				return p, ok
			}),
			// Every review action requires a message: GitHub shows it to the
			// author/team, and a bare verdict gives them nothing to act on.
			{
				Key: "a", Help: "approve",
				Confirm: func(it ui.Item) string { return "Approve " + approvalTarget(it) + "?" },
				Input:   &ui.Input{Prompt: "Approval message", Placeholder: "e.g. LGTM: tested locally", Required: true},
				Run: func(ctx context.Context, it ui.Item, in string) (string, error) {
					switch v := it.Data.(type) {
					case github.PullRequest:
						return "Approved " + approvalTarget(it), d.GH.SubmitReview(ctx, v.Repo, v.Number, github.Approve, in)
					case github.PendingDeployment:
						return "Approved deployment to " + v.Environment, d.GH.ReviewDeployment(ctx, v, true, in)
					}
					return "", fmt.Errorf("unsupported item")
				},
			},
			{
				Key: "c", Help: "request changes",
				When:  isPR,
				Input: &ui.Input{Prompt: "Requested changes", Placeholder: "what needs to change", Required: true},
				Run: func(ctx context.Context, it ui.Item, in string) (string, error) {
					v := it.Data.(github.PullRequest)
					return "Requested changes on " + approvalTarget(it), d.GH.SubmitReview(ctx, v.Repo, v.Number, github.RequestChanges, in)
				},
			},
			{
				Key: "r", Help: "comment",
				When:  isPR,
				Input: &ui.Input{Prompt: "Review comment", Placeholder: "feedback without approving or blocking", Required: true},
				Run: func(ctx context.Context, it ui.Item, in string) (string, error) {
					v := it.Data.(github.PullRequest)
					return "Commented on " + approvalTarget(it), d.GH.SubmitReview(ctx, v.Repo, v.Number, github.Comment, in)
				},
			},
			{
				Key: "x", Help: "reject deploy",
				When:    isDeploy,
				Confirm: func(it ui.Item) string { return "Reject " + approvalTarget(it) + "?" },
				Input:   &ui.Input{Prompt: "Rejection reason", Placeholder: "why this deploy is blocked", Required: true},
				Run: func(ctx context.Context, it ui.Item, in string) (string, error) {
					v := it.Data.(github.PendingDeployment)
					return "Rejected deployment to " + v.Environment, d.GH.ReviewDeployment(ctx, v, false, in)
				},
			},
		},
		Status: func(items []ui.Item) progstatus.Report {
			reviews, deploys := 0, 0
			for _, it := range items {
				if isPR(it) {
					reviews++
				} else {
					deploys++
				}
			}
			r := progstatus.Report{Title: "Approvals", State: progstatus.Idle, Msg: "Nothing to approve"}
			if len(items) == 0 {
				return r
			}
			var parts []string
			if deploys > 0 {
				parts = append(parts, plural(deploys, "deployment"))
			}
			if reviews > 0 {
				parts = append(parts, plural(reviews, "review"))
			}
			r.State, r.Kind, r.Msg = progstatus.Blocked, progstatus.Permission, strings.Join(parts, " · ")+" awaiting you"
			return r
		},
	}
}

func approvalTarget(it ui.Item) string {
	switch v := it.Data.(type) {
	case github.PullRequest:
		return fmt.Sprintf("%s#%d", v.Repo, v.Number)
	case github.PendingDeployment:
		return fmt.Sprintf("%s → %s (%s #%d)", v.Run.Repo(), v.Environment, v.Run.Name, v.Run.RunNumber)
	}
	return "item"
}

func reviewItem(d Deps, p github.PullRequest) ui.Item {
	it := prItem(d, p)
	it.Key = "pr:" + p.ID
	it.Icon = blue.Render("◆")
	return it
}

func deployItem(d Deps, p github.PendingDeployment) ui.Item {
	r := p.Run
	return ui.Item{
		Key:  fmt.Sprintf("deploy:%d:%d", r.ID, p.EnvironmentID),
		Icon: yellow.Render("⏸"),
		Head: fmt.Sprintf("Deploy to %s — %s #%d", p.Environment, r.Name, r.RunNumber),
		Sub:  strings.Join([]string{d.repoLabel(r.Repo()), blue.Render(r.Branch), r.Event, "waiting " + ago(r.CreatedAt)}, " · "),
		Body: fmt.Sprintf("Environment: %s\nWorkflow:    %s #%d\nRepo:        %s\nBranch:      %s\nTitle:       %s\n\na approve · x reject",
			p.Environment, r.Name, r.RunNumber, r.Repo(), r.Branch, r.Title),
		URL:      r.URL,
		Data:     p,
		Progress: -1, // filled in by Deps.withProgress
	}
}
