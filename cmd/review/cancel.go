package review

import (
	"context"
	"fmt"

	"github.com/piprim/git-zf/cmd/issueflow"
	reviewpkg "github.com/piprim/git-zf/review"
	"github.com/spf13/cobra"
)

// cancelReason is the comment of the reject op a cancel writes on a round
// still in review.
const cancelReason = "Canceled"

func (r Review) getCancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel",
		Short: "Withdraw a review, whatever its status",
		Long: `Pick an open review and close it without a decision. It is the way out
when the review will not be decided in git-zf: the reviewer answered
somewhere else, or the branch was rewritten after it was submitted.

git zf issue close no longer waits for the review, and git zf review request
starts the next round. A round that was still in review is recorded as
"changes_requested" with the comment "Canceled": that is what lets a later
request start a new round.

The review record is pushed.`,
		Args: cobra.NoArgs,
		RunE: withDeps(r.appConfig, func(ctx context.Context, deps reviewDeps) error {
			return runReviewCancelInteractive(ctx, deps, r.prompter)
		}),
	}
}

// openReview reports whether st is a review a cancel can close.
func openReview(st *reviewpkg.State) bool { return st != nil && !st.Closed && st.Status != "" }

func runReviewCancelInteractive(ctx context.Context, deps reviewDeps, prompter ReviewPrompter) error {
	branches, err := reviewBranches(ctx, deps, openReview)
	if err != nil {
		return err
	}
	if len(branches) == 0 {
		fmt.Fprintln(deps.client.IO().Out, "No open review.")
		return nil
	}

	picked, err := prompter.PickBranch(ctx, "Select review to cancel:", branches, currentIssueSlug(ctx, deps.client))
	if err != nil {
		return fmt.Errorf("branch picker: %w", err)
	}
	if picked == nil {
		return nil
	}

	return runReviewCancel(ctx, deps, picked.IssueSlug)
}

// runReviewCancel closes the open review of issueSlug without a decision.
func runReviewCancel(ctx context.Context, deps reviewDeps, issueSlug string) error {
	st, err := reviewpkg.Load(ctx, deps.client, issueSlug)
	if err != nil {
		return fmt.Errorf("read review ref: %w", err)
	}
	if !openReview(st) {
		return fmt.Errorf("issue %q has no open review", issueSlug)
	}

	if err := issueflow.CloseReview(ctx, deps.client, st, cancelReason); err != nil {
		return err //nolint:wrapcheck // names the step
	}

	fmt.Fprintf(deps.client.IO().Out,
		"Review of issue %q canceled (round %d, was %s).\n"+
			"git zf issue close no longer waits for it; git zf review request starts round %d.\n",
		issueSlug, st.Round, st.Status, st.Round+1)

	return nil
}
