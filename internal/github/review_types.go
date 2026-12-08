package github

import "time"

// Types for the PR review view. Fetching lives in review.go.

// PRDetail is everything the review view's header and Updates tab show.
type PRDetail struct {
	ID, Title, URL, Author, BaseRef, HeadRef, State, ReviewDecision string
	// Checks is the head commit's status-check rollup state
	// (SUCCESS, FAILURE, ERROR, PENDING, EXPECTED, or "").
	Checks                                     string
	Number, ChangedFiles, Additions, Deletions int
	IsDraft                                    bool
	CheckRuns                                  []CheckRun
	// Timeline is newest first.
	Timeline []TimelineItem
	// ViewerLastReview is when the viewer last submitted a review; zero if never.
	ViewerLastReview time.Time
	// Viewed maps file path -> viewer marked it viewed (first 100 files).
	Viewed map[string]bool
}

// CheckRun is one check or status context on the head commit.
// State is normalized to SUCCESS, FAILURE, PENDING, NEUTRAL, or SKIPPED.
type CheckRun struct{ Name, State string }

// TimelineKind classifies a PR timeline entry.
type TimelineKind string

const (
	TimelineCommit          TimelineKind = "commit"
	TimelineForcePush       TimelineKind = "force_push"
	TimelineReview          TimelineKind = "review"
	TimelineComment         TimelineKind = "comment"
	TimelineReviewRequested TimelineKind = "review_requested"
	TimelineReadyForReview  TimelineKind = "ready_for_review"
)

// TimelineItem is one entry in a PR's history.
type TimelineItem struct {
	Kind TimelineKind
	// Actor is the login responsible (commit author, reviewer, commenter, requester).
	Actor string
	// State is the review state (APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED)
	// for reviews; for review_requested it is the requested reviewer (login or team slug).
	State    string
	Body     string
	SHA      string // commits and force pushes (full SHA)
	Headline string // commit message headline
	At       time.Time
}

// PRFile is one changed file with its unified-diff patch.
type PRFile struct {
	Path, PrevPath string
	// Status: added, modified, removed, renamed, copied, changed, unchanged.
	Status               string
	Additions, Deletions int
	// Patch is the unified diff hunks; empty for binary or very large files.
	Patch string
}
