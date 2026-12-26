package issue

import (
	"context"
	"errors"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
)

// Compile-time check: scriptedStartPrompter must satisfy StartPrompter.
var _ issueflow.StartPrompter = (*scriptedStartPrompter)(nil)

// scriptedStartPrompter is the canned-response prompter used by
// start_e2e_test.go. Each field corresponds to one StartPrompter method's
// return value; *Err fields inject errors.
type scriptedStartPrompter struct {
	// Issue-input return values. OfferedID records the id the manual form
	// was opened with ("" for an empty form).
	IssueFromUser    *issuepkg.Issue
	IssueFromTracker *issuepkg.Issue
	OfferedID        string
	OfferedSubject   string

	// Toggle return value.
	UseWorktree bool

	// Confirm return values.
	ConfirmBranch   bool
	ConfirmWorktree bool

	// Tracker status picker return value (empty = skip).
	TrackerStatus string

	// ResolveBranchConflict return — set Branch to the (possibly variant)
	// *branch.Branch to proceed, or leave nil + ConflictAbort=true to signal
	// "stop, no error" (operator aborted or checked out existing).
	ConflictBranch *branch.Branch
	ConflictAbort  bool

	// BaseBranch picker return value and error injection.
	BaseBranch    string
	BaseBranchErr error

	// CapturedBaseBranches records the candidate list PickBaseBranch was offered,
	// so tests can assert a remote-only parent was presented. nil ⇒ the picker
	// was never invoked (gated off by candidate count).
	CapturedBaseBranches []string

	// Error injection — when non-nil, the corresponding method returns this
	// error immediately.
	IssueFromUserErr    error
	IssueFromTrackerErr error
	UseWorktreeErr      error
	ConfirmBranchErr    error
	ConfirmWorktreeErr  error
	TrackerStatusErr    error
	ConflictErr         error

	// The edit of the branch name. Confirms is consumed first by both
	// confirms, one answer per question (a single "edit" would loop for
	// ever); once empty the bool fields answer. ConfirmErr is returned by
	// both confirms when set.
	Confirms        []issueflow.ConfirmAnswer
	ConfirmMessages []string // every message a confirm was given
	ConfirmErr      error
	OnConfirm       func() // called by each confirm before it answers (cancels a context)

	// Slugs are the answers of EditBranchSlug, in order: a call with none
	// left is an error, so a test that forgot to script it fails instead of
	// looping. SlugOffers is what each call was opened with.
	Slugs      []slugAnswer
	SlugOffers []slugOffer
	OnSlug     func() // called by EditBranchSlug before it answers

	// OnConflict wins over the Conflict* fields; ConflictSeen is the name of
	// every branch ResolveBranchConflict was given.
	OnConflict   func(*git.Client, *branch.Branch) (*branch.Branch, error)
	ConflictSeen []string
}

// slugAnswer is one answer of EditBranchSlug: Raw as typed, or the input
// Left (Esc).
type slugAnswer struct {
	Raw  string
	Left bool
}

// slugOffer is what EditBranchSlug was opened with.
type slugOffer struct{ Prefix, Slug, Variant string }

// confirm is the two confirms: the message is recorded, then OnConfirm,
// ConfirmErr, the method's own error, the next of Confirms, else the bool.
func (s *scriptedStartPrompter) confirm(message string, yes bool, err error) (issueflow.ConfirmAnswer, error) {
	s.ConfirmMessages = append(s.ConfirmMessages, message)
	if s.OnConfirm != nil {
		s.OnConfirm()
	}

	switch {
	case s.ConfirmErr != nil:
		return issueflow.ConfirmNo, s.ConfirmErr
	case err != nil:
		return issueflow.ConfirmNo, err
	case len(s.Confirms) > 0:
		answer := s.Confirms[0]
		s.Confirms = s.Confirms[1:]

		return answer, nil
	case yes:
		return issueflow.ConfirmYes, nil
	}

	return issueflow.ConfirmNo, nil
}

func (s *scriptedStartPrompter) EditBranchSlug(_ context.Context, prefix, slug, variant string) (string, bool, error) {
	s.SlugOffers = append(s.SlugOffers, slugOffer{Prefix: prefix, Slug: slug, Variant: variant})
	if s.OnSlug != nil {
		s.OnSlug()
	}
	if len(s.Slugs) == 0 {
		return "", false, errors.New("unexpected EditBranchSlug")
	}

	answer := s.Slugs[0]
	s.Slugs = s.Slugs[1:]

	return answer.Raw, !answer.Left, nil
}

func (s *scriptedStartPrompter) PickIssueFromUser(_ context.Context, id, subject string, _ []string) (*issuepkg.Issue, error) {
	s.OfferedID, s.OfferedSubject = id, subject
	if s.IssueFromUserErr != nil {
		return nil, s.IssueFromUserErr
	}

	return s.IssueFromUser, nil
}

func (s *scriptedStartPrompter) PickIssueFromTracker(_ context.Context, _ []tracker.Issue, _ []string) (*issuepkg.Issue, error) {
	if s.IssueFromTrackerErr != nil {
		return nil, s.IssueFromTrackerErr
	}

	return s.IssueFromTracker, nil
}

func (s *scriptedStartPrompter) PickUseWorktree(_ context.Context) (bool, error) {
	if s.UseWorktreeErr != nil {
		return false, s.UseWorktreeErr
	}

	return s.UseWorktree, nil
}

func (s *scriptedStartPrompter) PickBaseBranch(_ context.Context, _ string, branches []string) (string, error) {
	s.CapturedBaseBranches = branches
	return s.BaseBranch, s.BaseBranchErr
}

func (s *scriptedStartPrompter) ConfirmCreateBranch(_ context.Context, message string) (issueflow.ConfirmAnswer, error) {
	return s.confirm(message, s.ConfirmBranch, s.ConfirmBranchErr)
}

func (s *scriptedStartPrompter) ConfirmCreateWorktree(_ context.Context, message string) (issueflow.ConfirmAnswer, error) {
	return s.confirm(message, s.ConfirmWorktree, s.ConfirmWorktreeErr)
}

func (s *scriptedStartPrompter) PickTrackerStatus(_ context.Context, _, _ string, _ []string) (string, error) {
	if s.TrackerStatusErr != nil {
		return "", s.TrackerStatusErr
	}

	return s.TrackerStatus, nil
}

// ResolveBranchConflict records the branch it is given, then applies the
// canned outcome in this order:
//
//	OnConflict      → return what it returns
//	ConflictErr     → return (nil, err)
//	ConflictAbort   → return (nil, nil)
//	ConflictBranch  → return (ConflictBranch, nil)
//	default         → return the branch passed in, unchanged (no-collision path)
func (s *scriptedStartPrompter) ResolveBranchConflict(_ context.Context, c *git.Client, b *branch.Branch) (*branch.Branch, error) {
	s.ConflictSeen = append(s.ConflictSeen, b.Name())
	if s.OnConflict != nil {
		return s.OnConflict(c, b)
	}

	if s.ConflictErr != nil {
		return nil, s.ConflictErr
	}

	if s.ConflictAbort {
		return nil, nil
	}

	if s.ConflictBranch != nil {
		return s.ConflictBranch, nil
	}

	return b, nil
}
