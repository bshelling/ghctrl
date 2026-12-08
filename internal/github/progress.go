package github

import (
	"context"
	"fmt"
)

type jobsResp struct {
	Jobs []struct {
		Status string `json:"status"`
		Steps  []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"steps"`
	} `json:"jobs"`
}

// RunProgress returns how far a run got, 0-100, floored to a multiple of 5.
//
// Each job counts equally; a job's share is its finished steps over its
// steps. A step is finished when completed and not skipped or cancelled,
// so a failed run reports where it stopped. Jobs with no steps yet (queued,
// or waiting at an environment gate) count as 0.
//
// Successful runs are 100 without an API call. Results for completed runs
// never change and are cached for the life of the process.
func (c *Client) RunProgress(ctx context.Context, run WorkflowRun) (int, error) {
	if run.Status == "completed" && run.Conclusion == "success" {
		return 100, nil
	}
	attempt := max(run.Attempt, 1)
	key := fmt.Sprintf("%d:%d", run.ID, attempt)
	if run.Status == "completed" {
		c.progressMu.Lock()
		p, ok := c.progress[key]
		c.progressMu.Unlock()
		if ok {
			return p, nil
		}
	}

	var resp jobsResp
	// runs/{id}/jobs defaults to filter=latest (the newest attempt). The
	// attempts/{n}/jobs form 404s on some repos, so it isn't used.
	path := fmt.Sprintf("repos/%s/actions/runs/%d/jobs?filter=latest&per_page=100", run.Repo(), run.ID)
	if err := c.get(ctx, path, &resp); err != nil {
		return 0, err
	}
	p := jobsProgress(resp)

	if run.Status == "completed" {
		c.progressMu.Lock()
		if c.progress == nil {
			c.progress = map[string]int{}
		}
		c.progress[key] = p
		c.progressMu.Unlock()
	}
	return p, nil
}

func jobsProgress(r jobsResp) int {
	if len(r.Jobs) == 0 {
		return 0
	}
	var sum float64
	for _, j := range r.Jobs {
		if len(j.Steps) == 0 {
			continue
		}
		done := 0
		for _, s := range j.Steps {
			if s.Status == "completed" && s.Conclusion != "skipped" && s.Conclusion != "cancelled" {
				done++
			}
		}
		sum += float64(done) / float64(len(j.Steps))
	}
	// The epsilon keeps exact multiples (e.g. 0.35*100 = 34.999…) from
	// flooring a whole step low.
	pct := min(int(sum/float64(len(r.Jobs))*100+1e-9), 100)
	return pct - pct%5
}
