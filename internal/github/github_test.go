package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
)

// fake is a minimal GitHub API: REST by path, GraphQL by query substring.
type fake struct {
	t       *testing.T
	mu      sync.Mutex
	rest    map[string]any                    // "METHOD path" -> JSON response
	restFn  func(r *http.Request) (any, bool) // optional dynamic handler; consulted before rest
	gql     map[string]any                    // query substring -> data
	gqlErr  map[string]string                 // query substring -> GraphQL error message
	calls   []string
	bodies  map[string]string
	notMods atomic.Int32
}

func newFake(t *testing.T) *fake {
	return &fake{t: t, rest: map[string]any{}, gql: map[string]any{}, gqlErr: map[string]string{}, bodies: map[string]string{}}
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api/v3")
	key := r.Method + " " + path
	f.mu.Lock()
	f.calls = append(f.calls, key)
	f.bodies[key] = string(body)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-RateLimit-Remaining", "4321")
	if path == "/graphql" || path == "/api/graphql" {
		var req struct{ Query string }
		_ = json.Unmarshal(body, &req)
		for sub, msg := range f.gqlErr {
			if strings.Contains(req.Query, sub) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": nil, "errors": []any{map[string]any{"type": "FORBIDDEN", "message": msg}}})
				return
			}
		}
		for sub, data := range f.gql {
			if strings.Contains(req.Query, sub) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
				return
			}
		}
		f.t.Errorf("unexpected graphql query: %s", req.Query)
		w.WriteHeader(500)
		return
	}
	var resp any
	var ok bool
	if f.restFn != nil {
		resp, ok = f.restFn(r)
	}
	if !ok {
		resp, ok = f.rest[key]
	}
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"Not Found"}`)
		return
	}
	if r.Method == http.MethodGet {
		const etag = `"v1"`
		if r.Header.Get("If-None-Match") == etag {
			f.notMods.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
	}
	if resp == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

type rewrite struct{ target *url.URL }

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = rw.target.Scheme, rw.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func newTestClient(t *testing.T, f *fake) *Client {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c, err := NewWithOptions(api.ClientOptions{Host: "github.com", AuthToken: "x", Transport: rewrite{u}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var viewer = map[string]any{"viewer": map[string]any{"login": "octo"}}

// prNode builds a repository.pullRequests node. reviewers are "user:login" or "team:slug".
func prNode(id, author, checks, updated string, reviewers ...string) map[string]any {
	var rr []any
	for _, r := range reviewers {
		kind, name, _ := strings.Cut(r, ":")
		if kind == "team" {
			rr = append(rr, map[string]any{"requestedReviewer": map[string]any{"__typename": "Team", "slug": name}})
		} else {
			rr = append(rr, map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "login": name}})
		}
	}
	return map[string]any{
		"id": id, "number": 7, "title": "Fix " + id, "url": "https://github.com/o/a/pull/7",
		"isDraft": false, "mergeable": "MERGEABLE", "reviewDecision": "APPROVED",
		"updatedAt": updated, "headRefName": "fix", "author": map[string]any{"login": author},
		"commits":        map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"statusCheckRollup": map[string]any{"state": checks}}}}},
		"reviewRequests": map[string]any{"nodes": rr},
	}
}

func repoResp(repo string, nodes ...any) map[string]any {
	return map[string]any{"repository": map[string]any{"nameWithOwner": repo, "pullRequests": map[string]any{"nodes": nodes}}}
}

func TestMyPRsFiltersByAuthor(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.gql["repository("] = repoResp("o/a",
		prNode("PR_mine", "octo", "FAILURE", "2026-01-02T00:00:00Z"),
		prNode("PR_theirs", "hubot", "SUCCESS", "2026-01-03T00:00:00Z", "user:octo"),
	)
	c := newTestClient(t, f)
	prs, err := c.MyPRs(context.Background(), []string{"o/a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 || prs[0].ID != "PR_mine" {
		t.Fatalf("got %+v, want only PR_mine", prs)
	}
	p := prs[0]
	if p.Repo != "o/a" || p.Checks != "FAILURE" || p.HeadRef != "fix" {
		t.Errorf("unexpected PR: %+v", p)
	}
	if c.RateRemaining() != 4321 {
		t.Errorf("RateRemaining = %d", c.RateRemaining())
	}
}

func TestReviewRequestsUserAndTeam(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.gql["repository("] = repoResp("o/a",
		prNode("PR_direct", "hubot", "", "2026-01-01T00:00:00Z", "user:OCTO"),
		prNode("PR_team", "hubot", "", "2026-01-03T00:00:00Z", "team:core"),
		prNode("PR_other_team", "hubot", "", "2026-01-04T00:00:00Z", "team:infra"),
		prNode("PR_own", "octo", "", "2026-01-05T00:00:00Z", "user:octo"),
		prNode("PR_none", "hubot", "", "2026-01-06T00:00:00Z"),
	)
	f.gql["organization("] = map[string]any{"organization": map[string]any{"teams": map[string]any{"nodes": []any{map[string]any{"slug": "Core"}}}}}
	c := newTestClient(t, f)
	prs, err := c.ReviewRequests(context.Background(), []string{"o/a"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range prs {
		ids = append(ids, p.ID)
	}
	if got := strings.Join(ids, ","); got != "PR_team,PR_direct" {
		t.Errorf("got %s, want PR_team,PR_direct (newest first)", got)
	}
}

func TestReviewRequestsTeamLookupFailsOpen(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.gql["repository("] = repoResp("o/a",
		prNode("PR_direct", "hubot", "", "2026-01-01T00:00:00Z", "user:octo"),
		prNode("PR_team", "hubot", "", "2026-01-03T00:00:00Z", "team:core"),
	)
	f.gqlErr["organization("] = "Resource protected by organization SAML enforcement."
	c := newTestClient(t, f)
	prs, err := c.ReviewRequests(context.Background(), []string{"o/a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 || prs[0].ID != "PR_direct" {
		t.Errorf("SAML-blocked team lookup should leave only direct requests, got %+v", prs)
	}
}

func TestRepoPRsInaccessible(t *testing.T) {
	f := newFake(t)
	f.gql["repository("] = map[string]any{"repository": nil}
	c := newTestClient(t, f)
	if _, err := c.RepoPRs(context.Background(), "o/gone"); err == nil {
		t.Error("expected error for null repository")
	}
}

func TestMyRunsSkipsMissingReposAndSorts(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.rest["GET /repos/o/a/actions/runs"] = map[string]any{"workflow_runs": []any{
		map[string]any{"id": 1, "name": "CI", "status": "completed", "conclusion": "failure", "created_at": "2026-01-01T00:00:00Z", "repository": map[string]any{"full_name": "o/a"}},
	}}
	f.rest["GET /repos/o/b/actions/runs"] = map[string]any{"workflow_runs": []any{
		map[string]any{"id": 2, "name": "Deploy", "status": "in_progress", "created_at": "2026-01-03T00:00:00Z", "repository": map[string]any{"full_name": "o/b"}},
	}}
	c := newTestClient(t, f)
	runs, err := c.MyRuns(context.Background(), []string{"o/a", "o/b", "o/missing"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != 2 || runs[1].ID != 1 {
		t.Fatalf("unexpected runs: %+v", runs)
	}
	if !runs[0].Active() || !runs[1].Failed() {
		t.Errorf("state helpers wrong: %+v", runs)
	}
}

func TestETagReplay(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.rest["GET /repos/o/a/actions/runs"] = map[string]any{"workflow_runs": []any{
		map[string]any{"id": 1, "name": "CI", "status": "completed", "conclusion": "success", "repository": map[string]any{"full_name": "o/a"}},
	}}
	c := newTestClient(t, f)
	for i := 0; i < 2; i++ {
		runs, err := c.MyRuns(context.Background(), []string{"o/a"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) != 1 {
			t.Fatalf("pass %d: got %d runs from cache", i, len(runs))
		}
	}
	if f.notMods.Load() != 1 {
		t.Errorf("expected one 304, got %d", f.notMods.Load())
	}
}

func TestPendingDeploymentsFiltersByApprover(t *testing.T) {
	f := newFake(t)
	f.rest["GET /repos/o/a/actions/runs"] = map[string]any{"workflow_runs": []any{
		map[string]any{"id": 9, "name": "Deploy", "status": "waiting", "repository": map[string]any{"full_name": "o/a"}},
	}}
	f.rest["GET /repos/o/a/actions/runs/9/pending_deployments"] = []any{
		map[string]any{"environment": map[string]any{"id": 100, "name": "prod"}, "current_user_can_approve": true},
		map[string]any{"environment": map[string]any{"id": 101, "name": "secret"}, "current_user_can_approve": false},
	}
	f.rest["POST /repos/o/a/actions/runs/9/pending_deployments"] = []any{}
	c := newTestClient(t, f)
	ds, err := c.PendingDeployments(context.Background(), []string{"o/a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || ds[0].Environment != "prod" || ds[0].EnvironmentID != 100 {
		t.Fatalf("unexpected: %+v", ds)
	}
	if err := c.ReviewDeployment(context.Background(), ds[0], true, "ok"); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(f.bodies["POST /repos/o/a/actions/runs/9/pending_deployments"]), &body)
	if body["state"] != "approved" || body["comment"] != "ok" {
		t.Errorf("bad body: %v", body)
	}
}

func TestMentions(t *testing.T) {
	f := newFake(t)
	// latest_comment_url is absolute; the rewrite transport routes it to the fake.
	f.rest["GET /repos/o/a/notifications"] = []any{
		map[string]any{
			"id": "t1", "reason": "mention", "updated_at": "2026-01-01T00:00:00Z",
			"subject":    map[string]any{"title": "Help", "type": "Issue", "url": "https://api.github.com/repos/o/a/issues/5", "latest_comment_url": "https://api.github.com/repos/o/a/issues/comments/77"},
			"repository": map[string]any{"full_name": "o/a", "html_url": "https://github.com/o/a"},
		},
		map[string]any{
			"id": "t2", "reason": "review_requested",
			"subject":    map[string]any{"title": "Not a mention", "type": "PullRequest"},
			"repository": map[string]any{"full_name": "o/a"},
		},
	}
	f.rest["GET /repos/o/a/issues/comments/77"] = map[string]any{"html_url": "https://github.com/o/a/issues/5#issuecomment-77", "body": "cc @octo", "user": map[string]any{"login": "hubot"}}
	f.rest["POST /repos/o/a/issues/5/comments"] = map[string]any{}
	f.rest["PATCH /notifications/threads/t1"] = nil
	c := newTestClient(t, f)

	ms, err := c.Mentions(context.Background(), []string{"o/a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 {
		t.Fatalf("got %d mentions, want 1", len(ms))
	}
	m := ms[0]
	if m.Number != 5 || m.Author != "hubot" || m.Body != "cc @octo" || !strings.HasSuffix(m.URL, "#issuecomment-77") || !m.CanReply() {
		t.Errorf("unexpected mention: %+v", m)
	}
	if err := c.Reply(context.Background(), m, "on it"); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkRead(context.Background(), m.ThreadID); err != nil {
		t.Fatal(err)
	}
}

func TestSubjectHTMLURL(t *testing.T) {
	base := "https://ghe.example.com/o/a"
	cases := map[string]string{
		"PullRequest": base + "/pull/3",
		"Issue":       base + "/issues/3",
		"Commit":      base + "/commit/3",
	}
	for typ, want := range cases {
		if got := subjectHTMLURL(base, typ, "https://ghe.example.com/api/v3/repos/o/a/x/3"); got != want {
			t.Errorf("%s: got %s want %s", typ, got, want)
		}
	}
	if got := subjectHTMLURL(base, "Discussion", ""); got != base {
		t.Errorf("empty subject url: got %s", got)
	}
}

func TestIsNotFoundVsRateLimit(t *testing.T) {
	nf := &api.HTTPError{StatusCode: 404}
	rl := &api.HTTPError{StatusCode: 403, Message: "API rate limit exceeded"}
	if !IsNotFound(nf) || IsNotFound(rl) {
		t.Error("IsNotFound wrong")
	}
	if !IsRateLimited(rl) || IsRateLimited(nf) {
		t.Error("IsRateLimited wrong")
	}
}

func jobsFixture(jobs ...[]string) map[string]any {
	var js []any
	for _, steps := range jobs {
		var ss []any
		for _, s := range steps {
			st, concl, _ := strings.Cut(s, ":")
			ss = append(ss, map[string]any{"status": st, "conclusion": concl})
		}
		js = append(js, map[string]any{"status": "in_progress", "steps": ss})
	}
	return map[string]any{"jobs": js}
}

func TestRunProgress(t *testing.T) {
	f := newFake(t)
	// Job 1: 3 of 4 steps finished; job 2: no steps yet. Mean 37.5% -> 35.
	f.rest["GET /repos/o/a/actions/runs/5/jobs"] = jobsFixture(
		[]string{"completed:success", "completed:success", "completed:failure", "in_progress:"},
		nil,
	)
	// Failed run: 1 finished step, the rest skipped -> 1/4 = 25%.
	f.rest["GET /repos/o/a/actions/runs/6/jobs"] = jobsFixture(
		[]string{"completed:failure", "completed:skipped", "completed:skipped", "completed:cancelled"},
	)
	c := newTestClient(t, f)
	repo := struct {
		FullName string `json:"full_name"`
	}{"o/a"}

	active := WorkflowRun{ID: 5, Status: "in_progress", Attempt: 1, Repository: repo}
	if p, err := c.RunProgress(context.Background(), active); err != nil || p != 35 {
		t.Errorf("active run: got %d, %v; want 35", p, err)
	}

	failed := WorkflowRun{ID: 6, Status: "completed", Conclusion: "failure", Attempt: 2, Repository: repo}
	if p, _ := c.RunProgress(context.Background(), failed); p != 25 {
		t.Errorf("failed run: got %d, want 25 (skipped/cancelled steps don't count)", p)
	}
	before := len(f.calls)
	if p, _ := c.RunProgress(context.Background(), failed); p != 25 || len(f.calls) != before {
		t.Errorf("completed run should be served from cache (calls %d -> %d)", before, len(f.calls))
	}

	ok := WorkflowRun{ID: 7, Status: "completed", Conclusion: "success", Repository: repo}
	if p, _ := c.RunProgress(context.Background(), ok); p != 100 || len(f.calls) != before {
		t.Errorf("success should be 100 with no request, got %d", p)
	}
}

func TestJobsProgressExactMultiple(t *testing.T) {
	// 7 of 20 steps = 35% exactly; float math must not floor it to 30.
	steps := make([]string, 20)
	for i := range steps {
		steps[i] = "queued:"
		if i < 7 {
			steps[i] = "completed:success"
		}
	}
	f := jobsFixture(steps)
	b, _ := json.Marshal(f)
	var r jobsResp
	_ = json.Unmarshal(b, &r)
	if p := jobsProgress(r); p != 35 {
		t.Errorf("got %d, want 35", p)
	}
}

func TestSubmitReviewEmptyBody(t *testing.T) {
	f := newFake(t)
	c := newTestClient(t, f)
	for _, body := range []string{"", "   ", "\t\n"} {
		before := len(f.calls)
		err := c.SubmitReview(context.Background(), "o/a", 7, Approve, body)
		if !errors.Is(err, ErrEmptyMessage) {
			t.Errorf("SubmitReview(%q): got %v, want ErrEmptyMessage", body, err)
		}
		if len(f.calls) != before {
			t.Errorf("SubmitReview(%q) made a call, expected none", body)
		}
	}
}

func TestSubmitReviewComment(t *testing.T) {
	f := newFake(t)
	f.rest["POST /repos/o/a/pulls/7/reviews"] = map[string]any{}
	c := newTestClient(t, f)
	if err := c.SubmitReview(context.Background(), "o/a", 7, Comment, " looks good "); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(f.bodies["POST /repos/o/a/pulls/7/reviews"]), &body)
	if body["event"] != "COMMENT" || body["body"] != "looks good" {
		t.Errorf("bad body: %v", body)
	}
}

func TestReviewDeploymentEmptyComment(t *testing.T) {
	f := newFake(t)
	c := newTestClient(t, f)
	run := WorkflowRun{ID: 9}
	run.Repository.FullName = "o/a"
	d := PendingDeployment{
		Run:           run,
		EnvironmentID: 100,
		Environment:   "prod",
	}
	for _, comment := range []string{"", "   ", "\t\n"} {
		before := len(f.calls)
		err := c.ReviewDeployment(context.Background(), d, true, comment)
		if !errors.Is(err, ErrEmptyMessage) {
			t.Errorf("ReviewDeployment(%q): got %v, want ErrEmptyMessage", comment, err)
		}
		if len(f.calls) != before {
			t.Errorf("ReviewDeployment(%q) made a call, expected none", comment)
		}
	}
}

func TestPRDetail(t *testing.T) {
	f := newFake(t)
	f.gql["{viewer{login}}"] = viewer
	f.gql["pullRequest(number:"] = map[string]any{
		"repository": map[string]any{
			"pullRequest": map[string]any{
				"id": "PR_123", "number": 42, "title": "Add feature", "url": "https://github.com/o/a/pull/42",
				"state": "OPEN", "isDraft": false, "reviewDecision": "APPROVED",
				"baseRefName": "main", "headRefName": "feature", "additions": 100, "deletions": 50, "changedFiles": 3,
				"author": map[string]any{"login": "alice"},
				"files": map[string]any{"nodes": []any{
					map[string]any{"path": "file1.go", "viewerViewedState": "VIEWED"},
					map[string]any{"path": "file2.go", "viewerViewedState": "UNVIEWED"},
				}},
				"timelineItems": map[string]any{"nodes": []any{
					map[string]any{
						"__typename": "PullRequestCommit",
						"commit": map[string]any{
							"oid": "abc123", "messageHeadline": "Initial commit", "committedDate": "2026-01-01T10:00:00Z",
							"author": map[string]any{"user": map[string]any{"login": "alice"}, "name": "Alice Dev"},
						},
					},
					map[string]any{
						"__typename": "HeadRefForcePushedEvent", "createdAt": "2026-01-02T10:00:00Z",
						"actor": map[string]any{"login": "alice"}, "afterCommit": map[string]any{"oid": "def456"},
					},
					map[string]any{
						"__typename": "PullRequestReview", "author": map[string]any{"login": "octo"},
						"state": "APPROVED", "body": "LGTM", "submittedAt": "2026-01-03T10:00:00Z",
					},
					map[string]any{
						"__typename": "PullRequestReview", "author": map[string]any{"login": "bob"},
						"state": "CHANGES_REQUESTED", "body": "Needs work", "submittedAt": "2026-01-04T10:00:00Z",
					},
					map[string]any{
						"__typename": "PullRequestReview", "author": map[string]any{"login": "charlie"},
						"state": "PENDING", "body": "Draft", "submittedAt": "2026-01-05T10:00:00Z",
					},
					map[string]any{
						"__typename": "IssueComment", "author": map[string]any{"login": "dave"},
						"body": "Nice work", "createdAt": "2026-01-05T10:00:00Z",
					},
					map[string]any{
						"__typename": "ReviewRequestedEvent", "createdAt": "2026-01-06T10:00:00Z",
						"actor":             map[string]any{"login": "alice"},
						"requestedReviewer": map[string]any{"__typename": "User", "login": "eve"},
					},
					map[string]any{
						"__typename": "ReviewRequestedEvent", "createdAt": "2026-01-07T10:00:00Z",
						"actor":             map[string]any{"login": "alice"},
						"requestedReviewer": map[string]any{"__typename": "Team", "slug": "reviewers"},
					},
					map[string]any{
						"__typename": "ReadyForReviewEvent", "createdAt": "2026-01-08T10:00:00Z",
						"actor": map[string]any{"login": "alice"},
					},
					map[string]any{
						"__typename": "IssueComment", "author": map[string]any{"login": "ghost"},
						"body": "Invisible", "createdAt": "0001-01-01T00:00:00Z",
					},
				}},
				"commits": map[string]any{"nodes": []any{
					map[string]any{"commit": map[string]any{"statusCheckRollup": map[string]any{
						"state": "SUCCESS",
						"contexts": map[string]any{"nodes": []any{
							map[string]any{"__typename": "CheckRun", "name": "CI", "conclusion": "SUCCESS", "status": "COMPLETED"},
							map[string]any{"__typename": "CheckRun", "name": "Lint", "conclusion": "FAILURE", "status": "COMPLETED"},
							map[string]any{"__typename": "CheckRun", "name": "Build", "conclusion": "", "status": "IN_PROGRESS"},
							map[string]any{"__typename": "CheckRun", "name": "Deploy", "conclusion": "TIMED_OUT", "status": "COMPLETED"},
							map[string]any{"__typename": "CheckRun", "name": "Coverage", "conclusion": "NEUTRAL", "status": "COMPLETED"},
							map[string]any{"__typename": "CheckRun", "name": "Optional", "conclusion": "SKIPPED", "status": "COMPLETED"},
							map[string]any{"__typename": "StatusContext", "context": "travis-ci", "state": "SUCCESS"},
							map[string]any{"__typename": "StatusContext", "context": "jenkins", "state": "ERROR"},
							map[string]any{"__typename": "StatusContext", "context": "circle", "state": "PENDING"},
						}},
					}}},
				}},
			},
		},
	}

	c := newTestClient(t, f)
	detail, err := c.PRDetail(context.Background(), "o/a", 42)
	if err != nil {
		t.Fatal(err)
	}

	if detail.ID != "PR_123" || detail.Number != 42 || detail.Author != "alice" || detail.BaseRef != "main" {
		t.Errorf("unexpected detail fields: %+v", detail)
	}
	if !detail.Viewed["file1.go"] || detail.Viewed["file2.go"] {
		t.Errorf("viewed map incorrect: %+v", detail.Viewed)
	}
	if len(detail.Timeline) != 8 {
		t.Fatalf("expected 8 timeline items (skipping PENDING and zero-time), got %d", len(detail.Timeline))
	}
	if detail.Timeline[0].Kind != TimelineReadyForReview {
		t.Errorf("first item should be newest (ready_for_review), got: %+v", detail.Timeline[0])
	}
	if detail.Timeline[7].Kind != TimelineCommit {
		t.Errorf("last item should be oldest (commit), got: %+v", detail.Timeline[7])
	}
	kinds := make(map[TimelineKind]bool)
	for _, item := range detail.Timeline {
		kinds[item.Kind] = true
		if item.Kind == TimelineReview && item.State == "PENDING" {
			t.Errorf("PENDING review should have been skipped")
		}
	}
	for _, k := range []TimelineKind{TimelineCommit, TimelineForcePush, TimelineReview, TimelineComment, TimelineReviewRequested, TimelineReadyForReview} {
		if !kinds[k] {
			t.Errorf("missing timeline kind: %s", k)
		}
	}
	if detail.ViewerLastReview.Year() != 2026 || detail.ViewerLastReview.Month() != 1 || detail.ViewerLastReview.Day() != 3 {
		t.Errorf("ViewerLastReview incorrect: %v (should be viewer octo on 2026-01-03)", detail.ViewerLastReview)
	}
	if len(detail.CheckRuns) != 9 {
		t.Fatalf("expected 9 check runs, got %d", len(detail.CheckRuns))
	}
	checkStates := make(map[string]string)
	for _, cr := range detail.CheckRuns {
		checkStates[cr.Name] = cr.State
	}
	expected := map[string]string{
		"CI": "SUCCESS", "Lint": "FAILURE", "Build": "PENDING", "Deploy": "FAILURE",
		"Coverage": "NEUTRAL", "Optional": "SKIPPED", "travis-ci": "SUCCESS",
		"jenkins": "FAILURE", "circle": "PENDING",
	}
	for name, want := range expected {
		if got := checkStates[name]; got != want {
			t.Errorf("check %s: got state %s, want %s", name, got, want)
		}
	}
	if detail.Checks != "SUCCESS" {
		t.Errorf("checks rollup: got %s, want SUCCESS", detail.Checks)
	}
}

func TestPRDetailNotFound(t *testing.T) {
	f := newFake(t)
	f.gql["pullRequest(number:"] = map[string]any{"repository": nil}
	c := newTestClient(t, f)
	if _, err := c.PRDetail(context.Background(), "o/gone", 99); err == nil || !strings.Contains(err.Error(), "not found or not accessible") {
		t.Errorf("expected not found error, got: %v", err)
	}
}

func TestPRFiles(t *testing.T) {
	f := newFake(t)
	page1 := make([]any, 100)
	for i := 0; i < 100; i++ {
		page1[i] = map[string]any{
			"filename": fmt.Sprintf("file%d.go", i), "status": "modified",
			"additions": 10, "deletions": 5, "patch": fmt.Sprintf("@@ -1,5 +1,10 @@\n+line %d", i),
		}
	}
	page2 := []any{
		map[string]any{"filename": "file100.go", "status": "added", "additions": 20, "deletions": 0, "patch": "@@ -0,0 +1,20 @@\n+new"},
		map[string]any{"filename": "file101.go", "status": "removed", "additions": 0, "deletions": 15, "patch": "@@ -1,15 +0,0 @@\n-old"},
		map[string]any{"filename": "file102.bin", "status": "added", "additions": 0, "deletions": 0},
	}

	var pagesCalled []int
	f.restFn = func(r *http.Request) (any, bool) {
		if !strings.Contains(r.URL.Path, "/pulls/42/files") {
			return nil, false
		}
		query := r.URL.Query()
		page := 1
		if p := query.Get("page"); p != "" {
			fmt.Sscanf(p, "%d", &page)
		}
		f.mu.Lock()
		pagesCalled = append(pagesCalled, page)
		f.mu.Unlock()
		if page == 1 {
			return page1, true
		}
		return page2, true
	}

	c := newTestClient(t, f)
	files, err := c.PRFiles(context.Background(), "o/a", 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 103 {
		t.Fatalf("expected 103 files, got %d", len(files))
	}
	if len(pagesCalled) != 2 {
		t.Fatalf("expected 2 page calls, got %d: %v", len(pagesCalled), pagesCalled)
	}
	if files[0].Path != "file0.go" || files[0].Additions != 10 || files[0].Patch == "" {
		t.Errorf("unexpected first file: %+v", files[0])
	}
	if files[102].Path != "file102.bin" || files[102].Patch != "" {
		t.Errorf("binary file should have empty patch, got: %+v", files[102])
	}
}

func TestSetFileViewed(t *testing.T) {
	f := newFake(t)
	f.gql["markFileAsViewed"] = map[string]any{"markFileAsViewed": map[string]any{"clientMutationId": "1"}}
	f.gql["unmarkFileAsViewed"] = map[string]any{"unmarkFileAsViewed": map[string]any{"clientMutationId": "2"}}
	c := newTestClient(t, f)

	if err := c.SetFileViewed(context.Background(), "PR_123", "src/main.go", true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetFileViewed(context.Background(), "PR_123", "src/test.go", false); err != nil {
		t.Fatal(err)
	}

	body := f.bodies["POST /graphql"]
	if !strings.Contains(body, "unmarkFileAsViewed") {
		t.Errorf("unmarkFileAsViewed mutation not found in final request body")
	}
	if !strings.Contains(body, "PR_123") || !strings.Contains(body, "src/test.go") {
		t.Errorf("variables not found in final request body: %s", body)
	}
	graphqlCalls := 0
	for _, call := range f.calls {
		if call == "POST /graphql" {
			graphqlCalls++
		}
	}
	if graphqlCalls != 2 {
		t.Errorf("expected 2 graphql calls (mark + unmark), got %d", graphqlCalls)
	}
}

// The fake GraphQL server matches queries by substring and never parses
// them, so a missing brace only shows up against the real API. Guard every
// query constant here.
func TestGraphQLQueriesBalanced(t *testing.T) {
	for name, q := range map[string]string{
		"prDetailQuery":    prDetailQuery,
		"repoPRsQuery":     repoPRsQuery,
		"viewerTeamsQuery": viewerTeamsQuery,
	} {
		depth := 0
		for i, r := range q {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth < 0 {
				t.Fatalf("%s: unbalanced '}' at byte %d", name, i)
			}
		}
		if depth != 0 {
			t.Errorf("%s: %d unclosed '{'", name, depth)
		}
	}
}
