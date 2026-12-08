package github

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// PullRequest is an open PR in a configured repo.
type PullRequest struct {
	ID             string // GraphQL node ID
	Number         int
	Title          string
	URL            string
	Repo           string // owner/name
	Author         string
	HeadRef        string
	IsDraft        bool
	Mergeable      string // MERGEABLE, CONFLICTING, UNKNOWN
	ReviewDecision string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, ""
	Checks         string // SUCCESS, FAILURE, ERROR, PENDING, EXPECTED, ""
	UpdatedAt      time.Time
	Additions      int
	Deletions      int
	RequestedUsers []string // logins with a pending review request
	RequestedTeams []string // team slugs with a pending review request
}

// repoPRsQuery lists open PRs of one repo. The search API is not used
// because GitHub refuses to search some SAML-protected org repos that
// repository queries can still read.
const repoPRsQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    nameWithOwner
    pullRequests(states: OPEN, first: 50, orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes {
        id number title url isDraft mergeable reviewDecision updatedAt
        additions deletions headRefName
        author { login }
        commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
        reviewRequests(first: 20) {
          nodes { requestedReviewer { __typename ... on User { login } ... on Team { slug } } }
        }
      }
    }
  }
}`

type repoPRsResp struct {
	Repository *struct {
		NameWithOwner string
		PullRequests  struct {
			Nodes []struct {
				ID             string
				Number         int
				Title          string
				URL            string
				IsDraft        bool
				Mergeable      string
				ReviewDecision string
				UpdatedAt      time.Time
				Additions      int
				Deletions      int
				HeadRefName    string
				Author         *struct{ Login string }
				Commits        struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct{ State string }
						}
					}
				}
				ReviewRequests struct {
					Nodes []struct {
						RequestedReviewer *struct {
							Typename string `json:"__typename"`
							Login    string
							Slug     string
						}
					}
				}
			}
		}
	}
}

// RepoPRs returns open PRs in repo ("owner/name"), most recently updated first.
func (c *Client) RepoPRs(ctx context.Context, repo string) ([]PullRequest, error) {
	owner, name, ok := splitRepo(repo)
	if !ok {
		return nil, fmt.Errorf("bad repo %q", repo)
	}
	var resp repoPRsResp
	if err := c.graphql(ctx, repoPRsQuery, map[string]any{"owner": owner, "name": name}, &resp); err != nil {
		return nil, err
	}
	if resp.Repository == nil {
		return nil, fmt.Errorf("%s: repository not found or not accessible", repo)
	}
	nodes := resp.Repository.PullRequests.Nodes
	out := make([]PullRequest, 0, len(nodes))
	for _, n := range nodes {
		pr := PullRequest{
			ID: n.ID, Number: n.Number, Title: n.Title, URL: n.URL,
			Repo: resp.Repository.NameWithOwner, HeadRef: n.HeadRefName,
			IsDraft: n.IsDraft, Mergeable: n.Mergeable, ReviewDecision: n.ReviewDecision,
			UpdatedAt: n.UpdatedAt, Additions: n.Additions, Deletions: n.Deletions,
		}
		if n.Author != nil {
			pr.Author = n.Author.Login
		}
		if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			pr.Checks = n.Commits.Nodes[0].Commit.StatusCheckRollup.State
		}
		for _, rr := range n.ReviewRequests.Nodes {
			switch r := rr.RequestedReviewer; {
			case r == nil:
			case r.Typename == "User" && r.Login != "":
				pr.RequestedUsers = append(pr.RequestedUsers, r.Login)
			case r.Typename == "Team" && r.Slug != "":
				pr.RequestedTeams = append(pr.RequestedTeams, r.Slug)
			}
		}
		out = append(out, pr)
	}
	return out, nil
}

// reposPRs fetches open PRs across repos and keeps those matching keep.
func (c *Client) reposPRs(ctx context.Context, repos []string, keep func(PullRequest) bool) ([]PullRequest, error) {
	all, err := fanOut(ctx, repos, func(ctx context.Context, repo string) ([]PullRequest, error) {
		prs, err := c.RepoPRs(ctx, repo)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(prs, func(p PullRequest) bool { return !keep(p) }), nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].UpdatedAt.After(all[j].UpdatedAt) })
	return all, nil
}

// MyPRs returns the viewer's open PRs in repos.
func (c *Client) MyPRs(ctx context.Context, repos []string) ([]PullRequest, error) {
	login, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	return c.reposPRs(ctx, repos, func(p PullRequest) bool { return strings.EqualFold(p.Author, login) })
}

// ReviewRequests returns open PRs in repos awaiting the viewer's review,
// directly or through a team. Team membership is best-effort: orgs with
// SAML enforcement may hide it, in which case only direct requests match.
func (c *Client) ReviewRequests(ctx context.Context, repos []string) ([]PullRequest, error) {
	login, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	return c.reposPRs(ctx, repos, func(p PullRequest) bool {
		if strings.EqualFold(p.Author, login) {
			return false
		}
		for _, u := range p.RequestedUsers {
			if strings.EqualFold(u, login) {
				return true
			}
		}
		if len(p.RequestedTeams) == 0 {
			return false
		}
		owner, _, _ := splitRepo(p.Repo)
		teams := c.viewerTeams(ctx, owner)
		for _, t := range p.RequestedTeams {
			if teams[strings.ToLower(t)] {
				return true
			}
		}
		return false
	})
}

const viewerTeamsQuery = `
query($org: String!, $login: String!) {
  organization(login: $org) { teams(first: 100, userLogins: [$login]) { nodes { slug } } }
}`

// viewerTeams returns the lowercase slugs of the viewer's teams in org,
// cached for the process lifetime. Errors (e.g. SAML) yield an empty set.
func (c *Client) viewerTeams(ctx context.Context, org string) map[string]bool {
	key := strings.ToLower(org)
	c.teamsMu.Lock()
	defer c.teamsMu.Unlock()
	if t, ok := c.teams[key]; ok {
		return t
	}
	set := map[string]bool{}
	if login, err := c.Login(ctx); err == nil {
		var resp struct {
			Organization *struct {
				Teams struct{ Nodes []struct{ Slug string } }
			}
		}
		if err := c.graphql(ctx, viewerTeamsQuery, map[string]any{"org": org, "login": login}, &resp); err == nil && resp.Organization != nil {
			for _, n := range resp.Organization.Teams.Nodes {
				set[strings.ToLower(n.Slug)] = true
			}
		}
	}
	if c.teams == nil {
		c.teams = map[string]map[string]bool{}
	}
	c.teams[key] = set
	return set
}

// MergePR merges a PR with method squash|merge|rebase.
func (c *Client) MergePR(ctx context.Context, repo string, number int, method string) error {
	return c.send(ctx, "PUT", fmt.Sprintf("repos/%s/pulls/%d/merge", repo, number),
		map[string]any{"merge_method": method}, nil)
}

// SetDraft converts a PR to draft (true) or marks it ready for review (false).
func (c *Client) SetDraft(ctx context.Context, prID string, draft bool) error {
	m := `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { clientMutationId } }`
	if draft {
		m = `mutation($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { clientMutationId } }`
	}
	return c.graphql(ctx, m, map[string]any{"id": prID}, nil)
}

// ReviewEvent is a PR review verdict.
type ReviewEvent string

const (
	Approve        ReviewEvent = "APPROVE"
	RequestChanges ReviewEvent = "REQUEST_CHANGES"
	Comment        ReviewEvent = "COMMENT"
)

// ErrEmptyMessage is returned when a review or deployment decision has no message.
var ErrEmptyMessage = errors.New("a message is required")

// SubmitReview posts a review on a PR. Every review must carry a message.
func (c *Client) SubmitReview(ctx context.Context, repo string, number int, ev ReviewEvent, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return ErrEmptyMessage
	}
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/pulls/%d/reviews", repo, number),
		map[string]any{"event": string(ev), "body": body}, nil)
}
