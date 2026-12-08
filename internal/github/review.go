package github

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

const prDetailQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
 id number title url state isDraft reviewDecision baseRefName headRefName additions deletions changedFiles author{login}
 files(first:100){nodes{path viewerViewedState}}
 timelineItems(last:40,itemTypes:[PULL_REQUEST_COMMIT,HEAD_REF_FORCE_PUSHED_EVENT,PULL_REQUEST_REVIEW,ISSUE_COMMENT,REVIEW_REQUESTED_EVENT,READY_FOR_REVIEW_EVENT]){nodes{__typename
  ...on PullRequestCommit{commit{oid messageHeadline committedDate author{user{login} name}}}
  ...on HeadRefForcePushedEvent{createdAt actor{login} afterCommit{oid}}
  ...on PullRequestReview{author{login} state body submittedAt}
  ...on IssueComment{author{login} body createdAt}
  ...on ReviewRequestedEvent{createdAt actor{login} requestedReviewer{__typename ...on User{login} ...on Team{slug}}}
  ...on ReadyForReviewEvent{createdAt actor{login}}}}
 commits(last:1){nodes{commit{statusCheckRollup{state contexts(first:100){nodes{__typename ...on CheckRun{name conclusion status} ...on StatusContext{context state}}}}}}}}}}`

type prDetailResp struct {
	Repository *struct {
		PullRequest *struct {
			ID             string
			Number         int
			Title          string
			URL            string
			State          string
			IsDraft        bool
			ReviewDecision string
			BaseRefName    string
			HeadRefName    string
			Additions      int
			Deletions      int
			ChangedFiles   int
			Author         *struct{ Login string }
			Files          struct {
				Nodes []struct {
					Path              string
					ViewerViewedState string
				}
			}
			TimelineItems struct {
				Nodes []struct {
					Typename string `json:"__typename"`
					Commit   *struct {
						Oid             string
						MessageHeadline string
						CommittedDate   time.Time
						Author          struct {
							User *struct{ Login string }
							Name string
						}
					}
					CreatedAt         time.Time
					SubmittedAt       time.Time
					Actor             *struct{ Login string }
					Author            *struct{ Login string }
					State             string
					Body              string
					AfterCommit       *struct{ Oid string }
					RequestedReviewer *struct {
						Typename string `json:"__typename"`
						Login    string
						Slug     string
					}
				}
			}
			Commits struct {
				Nodes []struct {
					Commit struct {
						StatusCheckRollup *struct {
							State    string
							Contexts struct {
								Nodes []struct {
									Typename   string `json:"__typename"`
									Name       string
									Conclusion string
									Status     string
									Context    string
									State      string
								}
							}
						}
					}
				}
			}
		}
	}
}

// PRDetail fetches detailed information for a PR, including timeline, check runs, and viewed files.
func (c *Client) PRDetail(ctx context.Context, repo string, number int) (PRDetail, error) {
	owner, name, ok := splitRepo(repo)
	if !ok {
		return PRDetail{}, fmt.Errorf("bad repo %q", repo)
	}

	var resp prDetailResp
	if err := c.graphql(ctx, prDetailQuery, map[string]any{"owner": owner, "name": name, "number": number}, &resp); err != nil {
		return PRDetail{}, err
	}

	if resp.Repository == nil || resp.Repository.PullRequest == nil {
		return PRDetail{}, fmt.Errorf("%s#%d: pull request not found or not accessible", repo, number)
	}

	pr := resp.Repository.PullRequest
	detail := PRDetail{
		ID:             pr.ID,
		Number:         pr.Number,
		Title:          pr.Title,
		URL:            pr.URL,
		State:          pr.State,
		IsDraft:        pr.IsDraft,
		ReviewDecision: pr.ReviewDecision,
		BaseRef:        pr.BaseRefName,
		HeadRef:        pr.HeadRefName,
		Additions:      pr.Additions,
		Deletions:      pr.Deletions,
		ChangedFiles:   pr.ChangedFiles,
		Viewed:         make(map[string]bool),
	}

	if pr.Author != nil {
		detail.Author = pr.Author.Login
	}

	// Build viewed map
	for _, f := range pr.Files.Nodes {
		detail.Viewed[f.Path] = f.ViewerViewedState == "VIEWED"
	}

	// Process timeline items
	viewerLogin, _ := c.Login(ctx)
	for _, item := range pr.TimelineItems.Nodes {
		var ti TimelineItem
		switch item.Typename {
		case "PullRequestCommit":
			if item.Commit == nil || item.Commit.CommittedDate.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind:     TimelineCommit,
				SHA:      item.Commit.Oid,
				Headline: item.Commit.MessageHeadline,
				At:       item.Commit.CommittedDate,
			}
			if item.Commit.Author.User != nil {
				ti.Actor = item.Commit.Author.User.Login
			} else {
				ti.Actor = item.Commit.Author.Name
			}
		case "HeadRefForcePushedEvent":
			if item.CreatedAt.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind: TimelineForcePush,
				At:   item.CreatedAt,
			}
			if item.Actor != nil {
				ti.Actor = item.Actor.Login
			}
			if item.AfterCommit != nil {
				ti.SHA = item.AfterCommit.Oid
			}
		case "PullRequestReview":
			if item.State == "PENDING" || item.SubmittedAt.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind:  TimelineReview,
				State: item.State,
				Body:  item.Body,
				At:    item.SubmittedAt,
			}
			if item.Author != nil {
				ti.Actor = item.Author.Login
				// Track viewer's last review
				if strings.EqualFold(ti.Actor, viewerLogin) && (detail.ViewerLastReview.IsZero() || item.SubmittedAt.After(detail.ViewerLastReview)) {
					detail.ViewerLastReview = item.SubmittedAt
				}
			}
		case "IssueComment":
			if item.CreatedAt.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind: TimelineComment,
				Body: item.Body,
				At:   item.CreatedAt,
			}
			if item.Author != nil {
				ti.Actor = item.Author.Login
			}
		case "ReviewRequestedEvent":
			if item.CreatedAt.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind: TimelineReviewRequested,
				At:   item.CreatedAt,
			}
			if item.Actor != nil {
				ti.Actor = item.Actor.Login
			}
			if item.RequestedReviewer != nil {
				if item.RequestedReviewer.Typename == "User" {
					ti.State = item.RequestedReviewer.Login
				} else if item.RequestedReviewer.Typename == "Team" {
					ti.State = item.RequestedReviewer.Slug
				}
			}
		case "ReadyForReviewEvent":
			if item.CreatedAt.IsZero() {
				continue
			}
			ti = TimelineItem{
				Kind: TimelineReadyForReview,
				At:   item.CreatedAt,
			}
			if item.Actor != nil {
				ti.Actor = item.Actor.Login
			}
		default:
			continue
		}
		detail.Timeline = append(detail.Timeline, ti)
	}

	// Sort timeline newest first
	sort.Slice(detail.Timeline, func(i, j int) bool {
		return detail.Timeline[i].At.After(detail.Timeline[j].At)
	})

	// Process check runs
	if len(pr.Commits.Nodes) > 0 && pr.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
		rollup := pr.Commits.Nodes[0].Commit.StatusCheckRollup
		detail.Checks = rollup.State
		for _, node := range rollup.Contexts.Nodes {
			var cr CheckRun
			cr.Name = node.Name
			if node.Name == "" {
				cr.Name = node.Context
			}
			switch node.Typename {
			case "CheckRun":
				if node.Status != "COMPLETED" {
					cr.State = "PENDING"
				} else {
					switch node.Conclusion {
					case "SUCCESS":
						cr.State = "SUCCESS"
					case "FAILURE", "TIMED_OUT", "CANCELLED", "STARTUP_FAILURE", "ACTION_REQUIRED":
						cr.State = "FAILURE"
					case "NEUTRAL":
						cr.State = "NEUTRAL"
					case "SKIPPED", "STALE":
						cr.State = "SKIPPED"
					default:
						cr.State = node.Conclusion
					}
				}
			case "StatusContext":
				switch node.State {
				case "SUCCESS":
					cr.State = "SUCCESS"
				case "FAILURE", "ERROR":
					cr.State = "FAILURE"
				case "PENDING", "EXPECTED":
					cr.State = "PENDING"
				default:
					cr.State = node.State
				}
			}
			detail.CheckRuns = append(detail.CheckRuns, cr)
		}
	}

	return detail, nil
}

// PRFiles fetches the list of changed files in a PR with their patches.
func (c *Client) PRFiles(ctx context.Context, repo string, number int) ([]PRFile, error) {
	var all []PRFile
	for page := 1; page <= 30; page++ {
		path := fmt.Sprintf("repos/%s/pulls/%d/files?per_page=100&page=%d", repo, number, page)
		var files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
			Status           string `json:"status"`
			Additions        int    `json:"additions"`
			Deletions        int    `json:"deletions"`
			Patch            string `json:"patch"`
		}
		if err := c.get(ctx, path, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			all = append(all, PRFile{
				Path:      f.Filename,
				PrevPath:  f.PreviousFilename,
				Status:    f.Status,
				Additions: f.Additions,
				Deletions: f.Deletions,
				Patch:     f.Patch,
			})
		}
		if len(files) < 100 {
			break
		}
	}
	return all, nil
}

// SetFileViewed marks a file as viewed or unviewed in a PR.
func (c *Client) SetFileViewed(ctx context.Context, prID, path string, viewed bool) error {
	mutation := "markFileAsViewed"
	if !viewed {
		mutation = "unmarkFileAsViewed"
	}
	query := fmt.Sprintf(`mutation($id:ID!,$path:String!){ %s(input:{pullRequestId:$id,path:$path}){clientMutationId} }`, mutation)
	return c.graphql(ctx, query, map[string]any{"id": prID, "path": path}, nil)
}
