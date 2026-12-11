package review

import (
	"context"
	"fmt"

	"github.com/piprim/git-zf/cmd/cmdutil"
	reviewpkg "github.com/piprim/git-zf/review"
	"github.com/spf13/cobra"
)

func (r Review) getApproveCmd() *cobra.Command {
	var pf cmdutil.PushFlags
	cmd := &cobra.Command{
		Use:   "approve",
		Short: "Approve a review — signals the branch is ready to close",
		Long: `Pick a review you started and approve it. What you approve is the tip of
your local copy of the reviewed branch, your own commits included. Its status
becomes "approved" and the developer can run git zf issue close, which merges
that commit and no other.

The command fetches first and refuses when you have no local copy holding the
submitted commit (run git zf review start), when the remote branch does not
hold the submitted commit (not pushed, or rewritten by a forced push: reject
the review and the developer requests a new one), or when the remote branch
holds commits yours lacks: the approval would not cover them. A remote branch
that was rewritten is never to be merged: the refusal gives the command that
follows it.

With require-signed = true under [review] in the config, on this clone or on
the one that requested the review, the approval is a signed commit, and git
zf issue close refuses to merge without an approval that git verify-commit
accepts and that covers the commit being merged.

The review record is pushed (--push / --no-push skip the proposal), and when
the issue came from a tracker a status update is proposed.`,
		Args: cobra.NoArgs,
		RunE: withDeps(r.appConfig, func(ctx context.Context, deps reviewDeps) error {
			deps.push, deps.noPush = pf.Push, pf.NoPush

			return runReviewApproveInteractive(ctx, deps, r.prompter)
		}),
	}
	cmdutil.AddPushFlags(cmd, &pf)

	return cmd
}

func runReviewApproveInteractive(ctx context.Context, deps reviewDeps, prompter ReviewPrompter) error {
	branches, err := inReviewBranches(ctx, deps)
	if err != nil {
		return err
	}
	if len(branches) == 0 {
		fmt.Fprintln(deps.client.IO().Out, "No issues currently in review.")
		return nil
	}

	picked, err := prompter.PickBranch(ctx, "Select issue to approve:", branches, currentIssueSlug(ctx, deps.client))
	if err != nil {
		return fmt.Errorf("branch picker: %w", err)
	}
	if picked == nil {
		return nil
	}

	if err := runReviewApprove(ctx, deps, picked.IssueSlug); err != nil {
		return err
	}
	maybeUpdateTrackerStatus(ctx, deps, prompter, picked.IssueSlug)
	return nil
}

func runReviewApprove(ctx context.Context, deps reviewDeps, issueSlug string) error {
	d, err := recordReviewDecision(ctx, deps, issueSlug, reviewpkg.StatusApproved, "")
	if err != nil {
		return err
	}

	msg := fmt.Sprintf("Issue %q approved (round %d).", issueSlug, d.round)
	if d.hasCommits {
		msg += fmt.Sprintf(" Your commits on %s are part of the approval.", d.featureBranch)
	}
	fmt.Fprintln(deps.client.IO().Out, msg)
	fmt.Fprintf(deps.client.IO().Out, "Issue %q is ready to close. Developer can now run: git zf issue close\n", issueSlug)

	if d.hasCommits {
		if err := proposeReviewPush(ctx, deps, d.featureBranch); err != nil {
			return err
		}
	}

	return nil
}
