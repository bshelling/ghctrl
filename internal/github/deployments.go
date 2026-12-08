package github

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// PendingDeployment is an environment gate on a waiting workflow run that
// the viewer is allowed to approve or reject.
type PendingDeployment struct {
	Run           WorkflowRun
	EnvironmentID int64
	Environment   string
	EnvURL        string
}

type pendingDeploymentResp struct {
	Environment struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		HTMLURL string `json:"html_url"`
	} `json:"environment"`
	CurrentUserCanApprove bool `json:"current_user_can_approve"`
}

// PendingDeployments returns deployment gates across repos that the viewer can review.
func (c *Client) PendingDeployments(ctx context.Context, repos []string) ([]PendingDeployment, error) {
	waiting := url.Values{"status": {"waiting"}, "per_page": {"20"}}
	return fanOut(ctx, repos, func(ctx context.Context, repo string) ([]PendingDeployment, error) {
		runs, err := c.RepoRuns(ctx, repo, waiting)
		if err != nil {
			return nil, err
		}
		var out []PendingDeployment
		for _, run := range runs {
			var pds []pendingDeploymentResp
			if err := c.get(ctx, fmt.Sprintf("repos/%s/actions/runs/%d/pending_deployments", repo, run.ID), &pds); err != nil {
				if IsNotFound(err) {
					continue
				}
				return nil, err
			}
			for _, pd := range pds {
				if !pd.CurrentUserCanApprove {
					continue
				}
				out = append(out, PendingDeployment{
					Run: run, EnvironmentID: pd.Environment.ID,
					Environment: pd.Environment.Name, EnvURL: pd.Environment.HTMLURL,
				})
			}
		}
		return out, nil
	})
}

// ReviewDeployment approves or rejects one environment gate on a run.
func (c *Client) ReviewDeployment(ctx context.Context, d PendingDeployment, approve bool, comment string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ErrEmptyMessage
	}
	state := "rejected"
	if approve {
		state = "approved"
	}
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/actions/runs/%d/pending_deployments", d.Run.Repo(), d.Run.ID),
		map[string]any{"environment_ids": []int64{d.EnvironmentID}, "state": state, "comment": comment}, nil)
}
