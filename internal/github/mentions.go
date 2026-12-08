package github

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Mention is an unread notification where the viewer (or their team) was @-mentioned.
type Mention struct {
	ThreadID    string
	Reason      string // mention, team_mention
	Repo        string
	SubjectType string // Issue, PullRequest, Commit, Discussion, ...
	Title       string
	Number      int    // issue/PR number, 0 if n/a
	URL         string // browser URL (comment anchor when known)
	Author      string // comment author, if known
	Body        string // comment body, if known
	UpdatedAt   time.Time
}

// CanReply reports whether a reply can be posted as an issue comment.
func (m Mention) CanReply() bool {
	return m.Number > 0 && (m.SubjectType == "Issue" || m.SubjectType == "PullRequest")
}

type notification struct {
	ID        string    `json:"id"`
	Reason    string    `json:"reason"`
	UpdatedAt time.Time `json:"updated_at"`
	Subject   struct {
		Title            string `json:"title"`
		URL              string `json:"url"`
		LatestCommentURL string `json:"latest_comment_url"`
		Type             string `json:"type"`
	} `json:"subject"`
	Repository struct {
		FullName string `json:"full_name"`
		HTMLURL  string `json:"html_url"`
	} `json:"repository"`
}

type comment struct {
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
	User    struct {
		Login string `json:"login"`
	} `json:"user"`
}

// Mentions returns unread mention notifications in repos, newest first.
func (c *Client) Mentions(ctx context.Context, repos []string) ([]Mention, error) {
	out, err := fanOut(ctx, repos, c.repoMentions)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (c *Client) repoMentions(ctx context.Context, repo string) ([]Mention, error) {
	var ns []notification
	if err := c.get(ctx, "repos/"+repo+"/notifications?participating=true&per_page=50", &ns); err != nil {
		return nil, err
	}
	var out []Mention
	for _, n := range ns {
		if n.Reason != "mention" && n.Reason != "team_mention" {
			continue
		}
		m := Mention{
			ThreadID: n.ID, Reason: n.Reason, Repo: n.Repository.FullName,
			SubjectType: n.Subject.Type, Title: n.Subject.Title, UpdatedAt: n.UpdatedAt,
			Number: trailingNumber(n.Subject.URL),
			URL:    subjectHTMLURL(n.Repository.HTMLURL, n.Subject.Type, n.Subject.URL),
		}
		if n.Subject.LatestCommentURL != "" {
			var cm comment
			if err := c.get(ctx, n.Subject.LatestCommentURL, &cm); err == nil {
				m.Author, m.Body = cm.User.Login, cm.Body
				if cm.HTMLURL != "" {
					m.URL = cm.HTMLURL
				}
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// MarkRead marks a notification thread as read.
func (c *Client) MarkRead(ctx context.Context, threadID string) error {
	return c.send(ctx, "PATCH", "notifications/threads/"+url.PathEscape(threadID), nil, nil)
}

// Reply posts an issue comment on the mention's issue or PR.
func (c *Client) Reply(ctx context.Context, m Mention, body string) error {
	if !m.CanReply() {
		return fmt.Errorf("can't reply to %s from ghctrl", m.SubjectType)
	}
	return c.send(ctx, "POST", fmt.Sprintf("repos/%s/issues/%d/comments", m.Repo, m.Number),
		map[string]any{"body": body}, nil)
}

func trailingNumber(apiURL string) int {
	i := strings.LastIndex(apiURL, "/")
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(apiURL[i+1:])
	if err != nil {
		return 0
	}
	return n
}

// subjectHTMLURL maps a notification subject's API URL to its browser URL.
// Works for github.com and GHES since it builds from the repo's html_url.
func subjectHTMLURL(repoHTML, typ, apiURL string) string {
	if repoHTML == "" || apiURL == "" {
		return repoHTML
	}
	id := apiURL[strings.LastIndex(apiURL, "/")+1:]
	switch typ {
	case "PullRequest":
		return repoHTML + "/pull/" + id
	case "Issue":
		return repoHTML + "/issues/" + id
	case "Commit":
		return repoHTML + "/commit/" + id
	case "Discussion":
		return repoHTML + "/discussions/" + id
	case "Release":
		return repoHTML + "/releases"
	}
	return repoHTML
}
