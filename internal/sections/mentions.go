package sections

import (
	"context"
	"fmt"
	"strings"

	"github.com/bshelling/ghctrl/internal/github"
	"github.com/bshelling/ghctrl/internal/progstatus"
	"github.com/bshelling/ghctrl/internal/ui"
)

// Mentions lists unread notifications where the viewer or their team was @-mentioned.
func Mentions(d Deps) ui.Section {
	men := func(it ui.Item) github.Mention { return it.Data.(github.Mention) }
	return ui.Section{
		Name:  "mentions",
		Title: "Mentions",
		Empty: "No unread mentions in the configured repos.",
		Fetch: func(ctx context.Context) ([]ui.Item, error) {
			repos, err := d.repos(ctx)
			if err != nil {
				return nil, err
			}
			ms, err := d.GH.Mentions(ctx, repos)
			if err != nil {
				return nil, err
			}
			items := make([]ui.Item, len(ms))
			for i, m := range ms {
				items[i] = mentionItem(d, m)
			}
			return items, nil
		},
		Actions: []ui.Action{
			{
				Key: "r", Help: "reply",
				When:  func(it ui.Item) bool { return men(it).CanReply() },
				Input: &ui.Input{Prompt: "Reply", Required: true},
				Run: func(ctx context.Context, it ui.Item, in string) (string, error) {
					m := men(it)
					if err := d.GH.Reply(ctx, m, in); err != nil {
						return "", err
					}
					// Replying implies it's been seen.
					_ = d.GH.MarkRead(ctx, m.ThreadID)
					return fmt.Sprintf("Replied on %s#%d", m.Repo, m.Number), nil
				},
			},
			{
				Key: "m", Help: "mark read",
				Run: func(ctx context.Context, it ui.Item, _ string) (string, error) {
					return "Marked read", d.GH.MarkRead(ctx, men(it).ThreadID)
				},
			},
		},
		Status: func(items []ui.Item) progstatus.Report {
			if len(items) == 0 {
				return progstatus.Report{State: progstatus.Idle, Title: "Mentions", Msg: "No unread mentions"}
			}
			latest := men(items[0])
			msg := plural(len(items), "unread mention")
			if latest.Author != "" {
				msg += " · latest from @" + latest.Author
			}
			return progstatus.Report{State: progstatus.Blocked, Kind: progstatus.Question, Title: "Mentions", Msg: msg}
		},
	}
}

func mentionItem(d Deps, m github.Mention) ui.Item {
	icon := blue.Render("@")
	if m.Reason == "team_mention" {
		icon = blue.Render("⚑")
	}
	sub := []string{d.repoLabel(m.Repo)}
	if m.Number > 0 {
		sub[0] = fmt.Sprintf("%s#%d", d.repoLabel(m.Repo), m.Number)
	}
	if m.Author != "" {
		sub = append(sub, "@"+m.Author)
	}
	sub = append(sub, ago(m.UpdatedAt))
	if snip := snippet(m.Body, 80); snip != "" {
		sub = append(sub, gray.Render("“"+snip+"”"))
	}
	body := m.Body
	if body == "" {
		body = gray.Render("(no comment body; press o to open)")
	}
	if m.Author != "" {
		body = "@" + m.Author + " wrote:\n\n" + body
	}
	return ui.Item{
		Key: m.ThreadID, Icon: icon, Head: m.Title,
		Sub: strings.Join(sub, " · "), Body: body, URL: m.URL, Data: m,
	}
}

// snippet collapses whitespace and truncates to n runes.
func snippet(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
