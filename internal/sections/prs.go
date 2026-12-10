package sections

import (
	"context"
	"fmt"
	"strings"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/ui"
)

// PRs is the viewer's open pull requests.
func PRs(d Deps) ui.Section {
	pr := func(it ui.Item) github.PullRequest { return it.Data.(github.PullRequest) }
	return ui.Section{
		Name:  "prs",
		Title: "My PRs",
		Empty: "You have no open pull requests in the configured repos.",
		Fetch: func(ctx context.Context) ([]ui.Item, error) {
			repos, err := d.repos(ctx)
			if err != nil {
				return nil, err
			}
			prs, err := d.GH.MyPRs(ctx, repos)
			if err != nil {
				return nil, err
			}
			items := make([]ui.Item, len(prs))
			for i, p := range prs {
				items[i] = prItem(d, p)
			}
			return items, nil
		},
		Actions: []ui.Action{
			viewChangesAction(func(it ui.Item) (github.PullRequest, bool) {
				p, ok := it.Data.(github.PullRequest)
				return p, ok
			}),
			{
				Key: "y", Help: "copy branch", Local: true,
				Run: func(_ context.Context, it ui.Item, _ string) (string, error) {
					b := pr(it).HeadRef
					return "Copied " + b, d.Env.Copy(b)
				},
			},
			{
				Key: "m", Help: "merge",
				When: func(it ui.Item) bool { p := pr(it); return !p.IsDraft && p.Mergeable != "CONFLICTING" },
				Confirm: func(it ui.Item) string {
					p := pr(it)
					return fmt.Sprintf("%s-merge %s#%d?", d.Cfg.MergeMethod, p.Repo, p.Number)
				},
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					p := pr(it)
					if err := d.GH.MergePR(ctx, p.Repo, p.Number, d.Cfg.MergeMethod); err != nil {
						return "", err
					}
					return fmt.Sprintf("Merged %s#%d", p.Repo, p.Number), nil
				},
			},
			{
				Key: "d", Help: "toggle draft",
				Confirm: func(it ui.Item) string {
					p := pr(it)
					if p.IsDraft {
						return fmt.Sprintf("Mark %s#%d ready for review?", p.Repo, p.Number)
					}
					return fmt.Sprintf("Convert %s#%d to draft?", p.Repo, p.Number)
				},
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					p := pr(it)
					if err := d.GH.SetDraft(ctx, p.ID, !p.IsDraft); err != nil {
						return "", err
					}
					if p.IsDraft {
						return "Marked ready for review", nil
					}
					return "Converted to draft", nil
				},
			},
		},
		Status: func(items []ui.Item) progstatus.Report {
			failing, approved := 0, 0
			for _, it := range items {
				p := pr(it)
				if checksFailed(p.Checks) {
					failing++
				}
				if p.ReviewDecision == "APPROVED" {
					approved++
				}
			}
			msg := plural(len(items), "open PR")
			if approved > 0 {
				msg += fmt.Sprintf(" · %d approved", approved)
			}
			r := progstatus.Report{State: progstatus.Idle, Title: "My PRs", Msg: msg}
			if failing > 0 {
				r.State = progstatus.Error
				r.Msg += fmt.Sprintf(" · %d failing", failing)
			}
			return r
		},
	}
}

func checksFailed(s string) bool { return s == "FAILURE" || s == "ERROR" }

func checksIcon(s string) string {
	switch s {
	case "SUCCESS":
		return green.Render("✓")
	case "FAILURE", "ERROR":
		return red.Render("✗")
	case "PENDING", "EXPECTED":
		return yellow.Render("●")
	}
	return gray.Render("·")
}

func reviewLabel(p github.PullRequest) string {
	switch p.ReviewDecision {
	case "APPROVED":
		return green.Render("approved")
	case "CHANGES_REQUESTED":
		return red.Render("changes requested")
	case "REVIEW_REQUIRED":
		return yellow.Render("review required")
	}
	return ""
}

func prItem(d Deps, p github.PullRequest) ui.Item {
	head := p.Title
	if p.IsDraft {
		head = gray.Render("[draft] ") + head
	}
	sub := []string{fmt.Sprintf("%s#%d", d.repoLabel(p.Repo), p.Number)}
	if p.Author != "" {
		sub = append(sub, "@"+p.Author)
	}
	if r := reviewLabel(p); r != "" {
		sub = append(sub, r)
	}
	if p.Mergeable == "CONFLICTING" {
		sub = append(sub, red.Render("conflicts"))
	}
	sub = append(sub, ago(p.UpdatedAt))
	body := fmt.Sprintf("Branch:    %s\nChecks:    %s %s\nReview:    %s\nMergeable: %s\nDiff:      %s %s",
		p.HeadRef, checksIcon(p.Checks), strings.ToLower(orDash(p.Checks)), orDash(reviewLabel(p)),
		strings.ToLower(orDash(p.Mergeable)), green.Render(fmt.Sprintf("+%d", p.Additions)), red.Render(fmt.Sprintf("-%d", p.Deletions)))
	return ui.Item{
		Key: p.ID, Icon: checksIcon(p.Checks), Head: head,
		Sub: strings.Join(sub, " · "), Body: body, URL: p.URL, Data: p,
		Progress: -1, // PRs have no run progress
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
