package github

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"sync"
	"time"
)

// WorkflowRun is one GitHub Actions run.
type WorkflowRun struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Title      string    `json:"display_title"`
	Status     string    `json:"status"`     // queued, in_progress, completed, waiting, ...
	Conclusion string    `json:"conclusion"` // success, failure, cancelled, ...
	Event      string    `json:"event"`
	Branch     string    `json:"head_branch"`
	URL        string    `json:"html_url"`
	RunNumber  int       `json:"run_number"`
	Attempt    int       `json:"run_attempt"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// Repo returns owner/name.
func (r WorkflowRun) Repo() string { return r.Repository.FullName }

// Active reports whether the run hasn't finished.
func (r WorkflowRun) Active() bool { return r.Status != "completed" }

// Failed reports whether the run finished unsuccessfully.
func (r WorkflowRun) Failed() bool {
	return r.Status == "completed" && (r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure")
}

type runsResp struct {
	Runs []WorkflowRun `json:"workflow_runs"`
}

// RepoRuns lists recent runs in repo filtered by query params (actor, status, ...).
func (c *Client) RepoRuns(ctx context.Context, repo string, q url.Values) ([]WorkflowRun, error) {
	var resp runsResp
	path := fmt.Sprintf("repos/%s/actions/runs?%s", repo, q.Encode())
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	return resp.Runs, nil
}

// MyRuns returns the viewer's recent runs across repos, newest first.
// Repos where Actions is unavailable are skipped silently.
func (c *Client) MyRuns(ctx context.Context, repos []string, perRepo int) ([]WorkflowRun, error) {
	login, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{"actor": {login}, "per_page": {fmt.Sprint(perRepo)}}
	all, err := fanOut(ctx, repos, func(ctx context.Context, repo string) ([]WorkflowRun, error) {
		return c.RepoRuns(ctx, repo, q)
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	if len(all) > 50 {
		all = all[:50]
	}
	return all, nil
}

// RerunFailed re-runs only the failed jobs of a run.
func (c *Client) RerunFailed(ctx context.Context, repo string, id int64) error {
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/actions/runs/%d/rerun-failed-jobs", repo, id), nil, nil)
}

// Rerun re-runs every job of a run.
func (c *Client) Rerun(ctx context.Context, repo string, id int64) error {
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/actions/runs/%d/rerun", repo, id), nil, nil)
}

// CancelRun cancels an in-progress run.
func (c *Client) CancelRun(ctx context.Context, repo string, id int64) error {
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/actions/runs/%d/cancel", repo, id), nil, nil)
}

// fanOut calls fn for every repo with bounded concurrency and merges results.
// Not-found/forbidden repos are skipped; other errors fail only if every repo failed.
func fanOut[T any](ctx context.Context, repos []string, fn func(context.Context, string) ([]T, error)) ([]T, error) {
	const workers = 5
	var (
		mu       sync.Mutex
		out      []T
		firstErr error
		failures int
		wg       sync.WaitGroup
		sem      = make(chan struct{}, workers)
	)
	for _, r := range repos {
		wg.Add(1)
		sem <- struct{}{}
		go func(repo string) {
			defer wg.Done()
			defer func() { <-sem }()
			items, err := fn(ctx, repo)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if IsNotFound(err) {
					return
				}
				failures++
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", repo, err)
				}
				return
			}
			out = append(out, items...)
		}(r)
	}
	wg.Wait()
	if firstErr != nil && (failures == len(repos) || IsRateLimited(firstErr)) {
		return out, firstErr
	}
	return out, nil
}
