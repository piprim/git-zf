package issueflow

import (
	"context"
	"errors"
	"fmt"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tui"
)

// ConfirmAnswer is what the question that creates a branch or a worktree
// returns. The zero value is ConfirmNo.
type ConfirmAnswer int

const (
	ConfirmNo ConfirmAnswer = iota
	ConfirmYes
	// ConfirmEdit asks for the branch's slug (EditBranchSlug) before the
	// question is asked again.
	ConfirmEdit
)

// StartPrompter resolves every user-facing decision in the issue-start flow.
// The production implementation drives the issue table and huh forms; the
// test implementation in cmd/issue's start_prompter_test.go returns canned
// values. The order below mirrors the order calls happen in RunIssueStart.
type StartPrompter interface {
	// PickIssueFromTracker asks the branch type of a tracker issue: the
	// form lists issues (one, from now on) and the types.
	PickIssueFromTracker(ctx context.Context, issues []tracker.Issue, allowedTypes []string) (*issuepkg.Issue, error)

	// PickIssueFromUser opens the manual issue-input form (issue ID, subject,
	// type); id and subject fill their fields in, "" leaves one empty.
	PickIssueFromUser(ctx context.Context, id, subject string, allowedTypes []string) (*issuepkg.Issue, error)

	// PickUseWorktree drives the "worktree vs plain branch?" toggle. Called
	// only when cfg.Branch.UseWorktree == nil.
	PickUseWorktree(ctx context.Context) (use bool, err error)

	// PickBaseBranch presents a picker over all local git branches.
	// defaultBase is pre-selected. Called only when --parent was not explicitly
	// provided and the repo has more than one local branch.
	PickBaseBranch(ctx context.Context, defaultBase string, branches []string) (baseBranch string, err error)

	// ConfirmCreateBranch gates client.CreateBranch. message is the full
	// human-readable "Create branch %q based on %q?" string. ConfirmEdit asks
	// for another name first.
	ConfirmCreateBranch(ctx context.Context, message string) (ConfirmAnswer, error)

	// ConfirmCreateWorktree gates client.CreateWorktree. message is the full
	// "Create worktree %q at %q based on %q?" string.
	ConfirmCreateWorktree(ctx context.Context, message string) (ConfirmAnswer, error)

	// EditBranchSlug asks the slug of the branch. prefix is "<id>@<type>@", slug
	// the current one, variant the slugged variant that is kept ("" for none).
	// ok is false when the input was left (Esc, ctrl+c): raw is then ignored.
	EditBranchSlug(ctx context.Context, prefix, slug, variant string) (raw string, ok bool, err error)

	// PickTrackerStatus drives the tracker status-picker form. An empty return
	// signals "no selection" — the caller decides whether to treat that as
	// skip or abort.
	PickTrackerStatus(ctx context.Context, issueID, trackerType string, statuses []string) (string, error)

	// ResolveBranchConflict owns the conflict-resolution loop. It checks
	// whether b's name already exists locally and, if so, drives the operator
	// through a picker (checkout / variant / abort). Returns (b, nil) on the
	// clean no-collision path. Returns (nil, nil) to signal "stop here, do
	// not create or persist" (operator chose abort or checked out the
	// existing branch). Returns (nil, err) on input or git failures. A variant
	// is built on b's slug, which may be an edited one.
	ResolveBranchConflict(ctx context.Context, client *git.Client, b *branch.Branch) (*branch.Branch, error)
}

// Compile-time check.
var _ StartPrompter = (*HuhStartPrompter)(nil)

// HuhStartPrompter is the production StartPrompter. It opens real huh forms.
// Constructed once per `issue start` (or `branch new`) invocation.
type HuhStartPrompter struct{ HuhPickers }

// HuhPickers holds the huh forms the start, close and review prompters share.
// Each of them embeds it.
type HuhPickers struct{}

// PickTrackerStatus presents the tracker's status list and returns the chosen
// status name, or "" when the operator skips.
func (HuhPickers) PickTrackerStatus(
	ctx context.Context, issueID, trackerType string, statuses []string,
) (string, error) {
	var selected string
	if err := tui.Form(
		tui.IssueStatusPicker(issueID, trackerType, statuses, &selected)).RunWithContext(ctx); err != nil {
		return "", fmt.Errorf("status picker form: %w", err)
	}

	return selected, nil
}

// PickBaseBranch lets the operator choose a base branch among branches, with
// defaultBase pre-selected.
func (HuhPickers) PickBaseBranch(ctx context.Context, defaultBase string, branches []string) (string, error) {
	var picked string
	if err := tui.Form(tui.BaseBranchPicker(defaultBase, branches, &picked)).RunWithContext(ctx); err != nil {
		return "", fmt.Errorf("base branch picker: %w", err)
	}

	return picked, nil
}

// NewHuhStartPrompter constructs the production huh-driven StartPrompter.
func NewHuhStartPrompter() *HuhStartPrompter {
	return &HuhStartPrompter{}
}

func (p *HuhStartPrompter) PickIssueFromUser(ctx context.Context, id, subject string, allowedTypes []string) (*issuepkg.Issue, error) {
	var got issuepkg.Issue
	got.ID, got.Subject = id, subject
	if err := tui.Form(
		tui.IssueInput(&got.ID, &got.Subject, &got.Type, allowedTypes),
	).RunWithContext(ctx); err != nil {
		return nil, fmt.Errorf("issue form: %w", err)
	}

	return &got, nil
}

func (p *HuhStartPrompter) PickIssueFromTracker(ctx context.Context, issues []tracker.Issue, allowedTypes []string) (*issuepkg.Issue, error) {
	var got issuepkg.Issue
	idx := -1

	picker := tui.IssueTrackerPicker(issues, &idx, allowedTypes, &got.Type)
	if err := tui.Form(picker).RunWithContext(ctx); err != nil {
		return nil, fmt.Errorf("tracker picker: %w", err)
	}

	var pickedIssue tracker.Issue
	if idx >= 0 {
		pickedIssue = issues[idx]
	}

	got.ID = pickedIssue.ID
	got.Subject = pickedIssue.Subject
	got.TrackerType = pickedIssue.TrackerType

	return &got, nil
}

func (p *HuhStartPrompter) PickUseWorktree(ctx context.Context) (bool, error) {
	var use bool
	if err := tui.Form(tui.WorktreeToggle(&use)).RunWithContext(ctx); err != nil {
		return false, fmt.Errorf("worktree toggle: %w", err)
	}

	return use, nil
}

// ConfirmCreateBranch asks with Yes as the default answer; `e` is ConfirmEdit.
func (*HuhStartPrompter) ConfirmCreateBranch(ctx context.Context, message string) (ConfirmAnswer, error) {
	confirmed, edit, err := tui.EditConfirmBranch(ctx, message)
	if err != nil {
		return ConfirmNo, fmt.Errorf("confirm branch: %w", err)
	}

	return confirmAnswer(confirmed, edit), nil
}

// ConfirmCreateWorktree asks with No as the default answer; `e` is ConfirmEdit.
func (*HuhStartPrompter) ConfirmCreateWorktree(ctx context.Context, message string) (ConfirmAnswer, error) {
	confirmed, edit, err := tui.EditConfirmWorktree(ctx, message)
	if err != nil {
		return ConfirmNo, fmt.Errorf("confirm worktree: %w", err)
	}

	return confirmAnswer(confirmed, edit), nil
}

func confirmAnswer(confirmed, edit bool) ConfirmAnswer {
	switch {
	case edit:
		return ConfirmEdit
	case confirmed:
		return ConfirmYes
	}

	return ConfirmNo
}

// EditBranchSlug opens the input on the current slug. Esc and ctrl+c leave it
// with ok false: the caller goes back to the question.
func (*HuhStartPrompter) EditBranchSlug(
	ctx context.Context, prefix, slug, variant string,
) (raw string, ok bool, err error) {
	err = tui.Form(tui.BranchSlugInput(prefix, variant, &slug)).RunWithContext(ctx)
	if errors.Is(err, huh.ErrUserAborted) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("branch name input: %w", err)
	}

	return slug, true, nil
}

// ResolveBranchConflict is the production conflict-resolution loop. It is the
// body of the pre-refactor cmd/issue/conflict.go:resolveBranchConflict lifted
// verbatim onto the prompter so tests can substitute a scripted result.
func (*HuhStartPrompter) ResolveBranchConflict(
	ctx context.Context, client *git.Client, b *branch.Branch,
) (*branch.Branch, error) {
	for {
		exists, err := client.BranchExists(b.Name())
		if err != nil {
			return nil, fmt.Errorf("check branch exists: %w", err)
		}

		if !exists {
			return b, nil
		}

		var action string
		if err := tui.Form(tui.BranchConflictPicker(b.Name(), &action)).RunWithContext(ctx); err != nil {
			return nil, fmt.Errorf("conflict picker: %w", err)
		}

		switch action {
		case "checkout":
			if err := client.Checkout(ctx, b.Name()); err != nil {
				return nil, fmt.Errorf("checkout existing: %w", err)
			}

			fmt.Fprintf(client.IO().Out, "Switched to existing branch %q\n", b.Name())

			return nil, nil
		case "abort":
			fmt.Fprintln(client.IO().Out, "Aborted.")

			return nil, nil
		case "variant":
			var label string
			if err := tui.Form(tui.VariantLabelInput(&label)).RunWithContext(ctx); err != nil {
				return nil, fmt.Errorf("variant input: %w", err)
			}

			newB, err := rebuildVariantBranch(b, label)
			if err != nil {
				return nil, err
			}

			b = newB
		default:
			return nil, fmt.Errorf("unknown conflict action %q", action)
		}
	}
}
