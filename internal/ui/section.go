// Package ui is a generic Bubble Tea pane: a polled, filterable list with
// per-item quick actions, a detail view, and program-status reporting.
// Sections (internal/sections) supply data and actions; this package owns
// all terminal interaction.
package ui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"

	"github.com/bshelling/ghctrl/internal/progstatus"
)

// ErrNotConfigured is returned by Fetch when no repos are configured.
// The pane shows a setup hint instead of an error and reports idle.
var ErrNotConfigured = errors.New("no repos configured")

// Item is one row in a pane.
type Item struct {
	Key  string // stable identity, used to keep selection across refreshes
	Icon string // pre-styled status glyph
	Head string // first line
	Sub  string // second line
	Body string // detail view text (enter)
	URL  string // opened with o
	Data any    // section-specific payload for actions

	// Progress is 0-100 for a bar under the item when the section has
	// ShowProgress; negative leaves that line blank.
	Progress int
	Tone     Tone
}

func (i Item) Title() string       { return strings.TrimSpace(i.Icon + " " + i.Head) }
func (i Item) Description() string { return i.Sub }
func (i Item) FilterValue() string { return i.Head + " " + i.Sub }

// Input asks for text before an action runs.
type Input struct {
	Prompt      string
	Placeholder string
	Default     string
	Required    bool
}

// Action is a quick action bound to a key on the selected item.
type Action struct {
	Key  string
	Help string
	// When reports whether the action applies to it (nil = always).
	When func(it Item) bool
	// Confirm returns a y/n question; nil or "" skips confirmation.
	Confirm func(it Item) string
	// Input, if set, collects text passed to Run.
	Input *Input
	// Run performs the action and returns a short success message.
	Run func(ctx context.Context, it Item, input string) (string, error)
	// Local actions (open, copy) don't trigger a refresh afterwards.
	Local bool
	// Exec, when it returns a command, runs that command full-screen in
	// this terminal (the pane suspends and resumes afterwards) instead of
	// calling Run. Returning nil falls through to Run.
	Exec func(it Item) *exec.Cmd
}

func (a Action) applies(it Item) bool { return a.When == nil || a.When(it) }

// Section describes one pane.
type Section struct {
	Name    string // prs, actions, approvals, mentions
	Title   string
	Fetch   func(ctx context.Context) ([]Item, error)
	Actions []Action
	// Status maps the current items to a program-status report.
	Status func(items []Item) progstatus.Report
	// Empty is shown when there are no items.
	Empty string
	// ShowProgress adds a progress-bar line under every item (Item.Progress).
	ShowProgress bool
}

// Env carries process-wide dependencies into the model.
type Env struct {
	Interval      time.Duration
	MaxItems      int // items shown per pane; <=0 means unlimited
	Emitter       *progstatus.Emitter
	RateRemaining func() int64
	Open          func(url string) error
	Copy          func(text string) error
	// Scope, when set, is polled every second. Its value is passed to
	// Fetch via the context (ScopeFrom) and shown in the title; when it
	// changes, the pane clears and refetches.
	Scope func() string
}

type scopeKey struct{}

// WithScope returns ctx carrying a pane's scope for Section.Fetch.
func WithScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

// ScopeFrom is the scope a fetch runs for ("" when the pane is unscoped).
func ScopeFrom(ctx context.Context) string {
	s, _ := ctx.Value(scopeKey{}).(string)
	return s
}

// ItemDelegate is the pane list delegate, for other ghctrl views that list
// Items with the same look.
func ItemDelegate() list.ItemDelegate { return styledDelegate(false) }

// TitleStyle is the pane title style.
var TitleStyle = titleStyle
