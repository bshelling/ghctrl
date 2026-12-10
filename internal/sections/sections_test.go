package sections

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bshelling/ghctrl/internal/config"
	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/ui"
)

func run(status, conclusion string) github.WorkflowRun {
	return github.WorkflowRun{Name: "CI", Status: status, Conclusion: conclusion}
}

func runItems(rs ...github.WorkflowRun) []ui.Item {
	out := make([]ui.Item, len(rs))
	for i, r := range rs {
		out[i] = runItem(Deps{}, r)
	}
	return out
}

func TestRunsStatus(t *testing.T) {
	get := func(it ui.Item) github.WorkflowRun { return it.Data.(github.WorkflowRun) }
	tests := []struct {
		name  string
		items []ui.Item
		want  progstatus.State
	}{
		{"empty", nil, progstatus.Idle},
		{"running wins", runItems(run("in_progress", ""), run("completed", "failure")), progstatus.Working},
		{"latest failed", runItems(run("completed", "failure"), run("completed", "success")), progstatus.Error},
		{"older failure ignored", runItems(run("completed", "success"), run("completed", "failure")), progstatus.Idle},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runsStatus(tt.items, get).State; got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestStatusReports(t *testing.T) {
	d := Deps{}
	prItems := []ui.Item{prItem(Deps{}, github.PullRequest{ID: "1", Checks: "FAILURE"}), prItem(Deps{}, github.PullRequest{ID: "2", Checks: "SUCCESS"})}
	if r := PRs(d).Status(prItems); r.State != progstatus.Error {
		t.Errorf("prs: got %s, want error", r.State)
	}
	if r := PRs(d).Status(prItems[1:]); r.State != progstatus.Idle {
		t.Errorf("prs: got %s, want idle", r.State)
	}

	ap := Approvals(d)
	if r := ap.Status(nil); r.State != progstatus.Idle {
		t.Errorf("approvals empty: got %s", r.State)
	}
	r := ap.Status([]ui.Item{reviewItem(Deps{}, github.PullRequest{ID: "1"}), deployItem(Deps{}, github.PendingDeployment{Environment: "prod"})})
	if r.State != progstatus.Blocked || r.Kind != progstatus.Permission || r.Msg != "1 deployment · 1 review awaiting you" {
		t.Errorf("approvals: %+v", r)
	}

	mn := Mentions(d)
	r = mn.Status([]ui.Item{mentionItem(Deps{}, github.Mention{ThreadID: "t", Author: "hubot"})})
	if r.State != progstatus.Blocked || r.Kind != progstatus.Question {
		t.Errorf("mentions: %+v", r)
	}
}

func TestActionApplicability(t *testing.T) {
	acts := Actions(Deps{}).Actions
	find := func(k string) ui.Action {
		for _, a := range acts {
			if a.Key == k {
				return a
			}
		}
		t.Fatalf("no action %q", k)
		return ui.Action{}
	}
	failed := runItem(Deps{}, run("completed", "failure"))
	active := runItem(Deps{}, run("in_progress", ""))
	if !find("r").When(failed) || find("r").When(active) {
		t.Error("rerun-failed applicability wrong")
	}
	if !find("x").When(active) || find("x").When(failed) {
		t.Error("cancel applicability wrong")
	}

	ap := Approvals(Deps{}).Actions
	pr, dep := reviewItem(Deps{}, github.PullRequest{ID: "1"}), deployItem(Deps{}, github.PendingDeployment{})
	for _, a := range ap {
		switch a.Key {
		case "c":
			if !a.When(pr) || a.When(dep) {
				t.Error("request-changes should apply only to PRs")
			}
		case "x":
			if a.When(pr) || !a.When(dep) {
				t.Error("reject should apply only to deployments")
			}
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	cases := map[time.Duration]string{30 * time.Second: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 72 * time.Hour: "3d"}
	for d, want := range cases {
		if got := agoFrom(now.Add(-d), now); got != want {
			t.Errorf("%v: got %s want %s", d, got, want)
		}
	}
}

func TestByNameUnknown(t *testing.T) {
	if _, err := ByName("nope", Deps{}); err == nil {
		t.Error("expected error")
	}
	for _, n := range Names {
		if _, err := ByName(n, Deps{}); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestFetchWithoutReposIsNotConfigured(t *testing.T) {
	for _, n := range Names {
		sec, _ := ByName(n, Deps{})
		if _, err := sec.Fetch(context.Background()); !errors.Is(err, ui.ErrNotConfigured) {
			t.Errorf("%s: got %v, want ErrNotConfigured", n, err)
		}
	}
}

func TestRepoLabel(t *testing.T) {
	one := Deps{Cfg: config.Config{Repos: []string{"Org/app"}}}
	two := Deps{Cfg: config.Config{Repos: []string{"Org/app", "Org/lib"}}}
	if got := one.repoLabel("Org/app"); got != "app" {
		t.Errorf("single repo: got %q, want app", got)
	}
	if got := two.repoLabel("Org/app"); got != "Org/app" {
		t.Errorf("multiple repos: got %q, want Org/app", got)
	}
}

func TestRunTone(t *testing.T) {
	cases := map[string]ui.Tone{
		"completed/failure":   ui.ToneBad,
		"completed/timed_out": ui.ToneBad,
		"completed/cancelled": ui.ToneBad,
		"completed/success":   ui.ToneOK,
		"in_progress/":        ui.ToneOK,
		"queued/":             ui.ToneOK,
	}
	for k, want := range cases {
		st, concl, _ := strings.Cut(k, "/")
		if got := runTone(run(st, concl)); got != want {
			t.Errorf("%s: got %v, want %v", k, got, want)
		}
	}
}

func TestProgressDefaults(t *testing.T) {
	if p := reviewItem(Deps{}, github.PullRequest{ID: "1"}).Progress; p >= 0 {
		t.Errorf("PR review item should have no progress, got %d", p)
	}
	if p := deployItem(Deps{}, github.PendingDeployment{}).Progress; p >= 0 {
		t.Errorf("deploy item starts without progress until fetched, got %d", p)
	}
	if !Actions(Deps{}).ShowProgress || !Approvals(Deps{}).ShowProgress || PRs(Deps{}).ShowProgress {
		t.Error("ShowProgress should be on for actions and approvals only")
	}
}

func TestApprovalActionsRequireInput(t *testing.T) {
	acts := Approvals(Deps{}).Actions
	for _, a := range acts {
		if a.Key == "a" || a.Key == "c" || a.Key == "r" || a.Key == "x" {
			if a.Input == nil || !a.Input.Required {
				t.Errorf("action %q: expected Input.Required=true, got %+v", a.Key, a.Input)
			}
		}
	}
}

func TestCommentActionAppliesOnlyToPRs(t *testing.T) {
	acts := Approvals(Deps{}).Actions
	var commentAction ui.Action
	for _, a := range acts {
		if a.Key == "r" {
			commentAction = a
			break
		}
	}
	if commentAction.Key == "" {
		t.Fatal("no 'r' action found")
	}
	pr := reviewItem(Deps{}, github.PullRequest{ID: "1"})
	dep := deployItem(Deps{}, github.PendingDeployment{})
	if !commentAction.When(pr) {
		t.Error("comment action should apply to reviewItem (PR)")
	}
	if commentAction.When(dep) {
		t.Error("comment action should NOT apply to deployItem")
	}
}

func TestApproveActionHasConfirm(t *testing.T) {
	acts := Approvals(Deps{}).Actions
	for _, a := range acts {
		if a.Key == "a" {
			if a.Confirm == nil {
				t.Error("approve action should have non-nil Confirm")
			}
			return
		}
	}
	t.Fatal("no 'a' action found")
}

func TestReposFollowScope(t *testing.T) {
	d := Deps{Cfg: config.Config{Repos: []string{"o/a", "o/b"}}}
	got, err := d.repos(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("unscoped repos = %v, %v; want all", got, err)
	}
	got, err = d.repos(ui.WithScope(context.Background(), "o/b"))
	if err != nil || len(got) != 1 || got[0] != "o/b" {
		t.Fatalf("scoped repos = %v, %v; want [o/b]", got, err)
	}
	if _, err := (Deps{}).repos(ui.WithScope(context.Background(), "o/b")); !errors.Is(err, ui.ErrNotConfigured) {
		t.Errorf("scope without config: err = %v", err)
	}
	d.Scoped = true
	if l := d.repoLabel("o/b"); l != "b" {
		t.Errorf("scoped repoLabel = %q, want b", l)
	}
}
