package issue

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/mergeflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
	issuepkg "github.com/piprim/git-zf/issue"
	reviewpkg "github.com/piprim/git-zf/review"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

// closeDeps bundles the long-lived dependencies the close flow needs.
// Production code builds it via buildCloseDeps; tests inject directly.
type closeDeps struct {
	client  *git.Client
	cfg     *config.AppConfig
	tracker tracker.Tracker // nil ⇒ no tracker update will be attempted

	// baseOverride is the --base flag value (empty ⇒ smart default + picker).
	// Set per-invocation by closeRunE; left empty by the E2E tests that drive
	// the default/picker paths.
	baseOverride string

	// invokedFrom is the working-tree root the command was typed in. client is
	// always anchored on the main tree; when invokedFrom is a linked worktree
	// that gets removed, a cd hint back to the main tree is printed.
	invokedFrom string

	// invokedBranch is the branch checked out in the tree the command was typed
	// in ("" when that tree has a detached HEAD). client is anchored on the main
	// tree, so client.CurrentBranch() reports the MAIN checkout's branch — the
	// wrong pre-selection for the branch picker and the wrong subject for the
	// `branch merge` nudge whenever the user stands inside a linked worktree.
	invokedBranch string

	// push proposal wiring (Phase 1). pushConfirm is nil in tests that build
	// closeDeps directly, which disables the push step there.
	push, noPush bool
	pushConfirm  pushflow.ConfirmFunc
	tagForms     pushflow.TagForms // the zero value never offers a version tag

	// issueID is the <id> argument ("" without one): the candidates are then
	// the in-progress branches of that issue alone.
	issueID string
	// branchName, with issueID, is the one candidate (the branch table's issue
	// close); "" keeps every branch of the issue.
	branchName string
}

// CloseIssue is `issue close <issueSlug>` for a caller outside the package,
// narrowed to branchName when given: the branch table runs it for the row
// under the cursor. No push flag: the push is proposed.
// ioStreams must be the caller's own: never the *pkg.IO of another client.
func CloseIssue(ctx context.Context, ioStreams *pkg.IO, cfg *config.AppConfig, issueSlug, branchName string) error {
	deps, err := buildCloseDeps(ctx, ioStreams, cfg)
	if err != nil {
		return err
	}
	deps.issueID, deps.branchName = issueSlug, branchName

	return runClose(ctx, deps, newHuhPrompter(deps.client, cfg))
}

// buildCloseDeps constructs the production closeDeps on ioStreams.
// Returns an error if the repo cannot be opened. When cfg.IssueTracker.Type == "" the returned deps.tracker is
// nil (runClose treats that as "skip tracker update").
func buildCloseDeps(ctx context.Context, ioStreams *pkg.IO, cfg *config.AppConfig) (closeDeps, error) {
	client, invokedFrom, err := cmdutil.NewMainClient(ioStreams, cfg)
	if err != nil {
		return closeDeps{}, err
	}

	deps := closeDeps{
		client:        client,
		cfg:           cfg,
		invokedFrom:   invokedFrom,
		invokedBranch: invokedBranchFor(ctx, client, invokedFrom),
	}

	if cfg.IssueTracker.Type != "" {
		t, err := tracker.New(cfg.IssueTracker)
		if err != nil {
			// Non-fatal: warn and continue with a nil tracker.
			fmt.Fprintf(client.IO().Err, "warning: init tracker: %v\n", err)
		} else {
			deps.tracker = t
		}
	}

	deps.setPushForms()

	return deps, nil
}

// setPushForms sets the forms of the push step: always both, so no way into
// the close asks for the push without offering the version tag.
func (d *closeDeps) setPushForms() {
	d.pushConfirm = pushflow.NewHuhConfirm()
	d.tagForms = pushflow.NewHuhTagForms()
}

// invokedBranchFor resolves the branch checked out in the working tree the
// command was typed in. client is anchored on the MAIN tree (see
// cmdutil.NewMainClient), so its own CurrentBranch() answers for the main
// checkout, not for the linked worktree the user may be standing in. Resolution
// is by worktree listing: the entry whose Path is the same directory as
// invokedFrom. Falls back to client.CurrentBranch() when invokedFrom is empty
// or matches no entry, and returns "" when the invoking tree is on a detached
// HEAD (no branch to pre-select).
func invokedBranchFor(ctx context.Context, client *git.Client, invokedFrom string) string {
	if invokedFrom != "" {
		if list, err := client.Worktrees(ctx); err == nil {
			for i := range list {
				if git.SamePath(list[i].Path, invokedFrom) {
					return list[i].Branch
				}
			}
		}
	}

	cur, err := client.CurrentBranch()
	if err != nil {
		return ""
	}

	return cur
}

// ErrBranchLockedForReview is returned by reviewPreflight when the review of
// the branch is in progress. Use errors.Is to detect it.
var ErrBranchLockedForReview = errors.New("review in progress")

// ErrReviewChangesRequested is returned by reviewPreflight when the reviewer
// has requested changes. Use errors.Is to detect it.
var ErrReviewChangesRequested = errors.New("reviewer requested changes")

// ErrApprovalNotSigned is returned by reviewPreflight when review.require-signed
// is set and no approval of the approved commit carries a signature git trusts.
var ErrApprovalNotSigned = errors.New("no verified approval of the approved commit")

func (i Issue) getCloseCmd() *cobra.Command {
	var (
		pf   cmdutil.PushFlags
		base string
	)
	cmd := &cobra.Command{
		Use:   "close [<id>]",
		Short: "Close an issue by merging its branch",
		Long: `Pick an in-progress branch (the current one is pre-selected), merge it into
the base branch (rebase, squash, or classic), record the branch as merged,
update the remote tracker, then optionally delete the local branch.

With <id>, the branch of that issue is the one merged. <id> is resolved as
git zf issue start <id> resolves it: the full ID of a repository issue, a
unique prefix of at least 4 characters, or the number of a tracker issue. One
branch in progress is picked without the picker; several (variants) are the
only ones the picker offers. An issue with no branch in progress is told so:

    Issue <id> has no branch in progress. To close it without a merge: git zf issue abandon <id>

An ID that is neither an issue nor a branch is an error.

Closing always merges. For a duplicate or an issue that will not be worked
on, git zf issue abandon <id> closes it without a merge. --base, --push and
--no-push apply with or without <id>.

When the branch pushed is the base branch and its history holds a version tag
(v1.2.3 or 1.2.3), the push first offers the next versions, or a name you
type; the tag and the branch are pushed together or not at all. --push asks
nothing and tags nothing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return i.closeRunE(cmd, args, base, pf) },
	}

	cmd.Flags().StringVar(&base, "base", "",
		"merge target branch (default: parent integration branch or base, with an interactive picker)")

	cmdutil.AddPushFlags(cmd, &pf)

	return cmd
}

func (i Issue) closeRunE(cmd *cobra.Command, args []string, base string, pf cmdutil.PushFlags) error {
	ctx := cmd.Context()

	deps, err := buildCloseDeps(ctx, cmdutil.IOForCmd(cmd), i.appConfig)
	if err != nil {
		return err
	}
	deps.baseOverride = base
	deps.push, deps.noPush = pf.Push, pf.NoPush
	if len(args) > 0 {
		deps.issueID = args[0]
	}

	return runClose(ctx, deps, i.closePrompter(deps.client, i.appConfig))
}

// runClose runs the full merge → record → tracker → delete-branch pipeline
// without opening any huh forms directly. All user-facing decisions are
// resolved by prompter. Used by both closeRunE (production) and the E2E
// tests (with a scripted prompter).
//
// Unexported because closeDeps is unexported (no cross-package caller).
func runClose(ctx context.Context, deps closeDeps, prompter ClosePrompter) error {
	// The remote is fetched before anything is asked, compared or created.
	// When it cannot be reached the close stops, whatever the strategy: the
	// remote branch may hold commits this clone never saw.
	stopFetch := deps.client.IO().Spin("Fetching the remote")
	err := deps.client.FetchQuiet(ctx)
	stopFetch()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRemoteUnreachable, err)
	}

	picked, err := getPickedBranch(ctx, deps.client, deps.invokedBranch, deps.issueID, deps.branchName, prompter)
	if err != nil {
		return err
	}

	if picked == nil {
		return nil
	}

	// Every step down to the target picker may ask the remote or the forge.
	stop := deps.client.IO().Spin("Checking the review and the pull request of " + picked.BranchName)
	defer stop()

	// A branch started in another clone (reviewer or teammate closing a branch
	// they never checked out) may exist only on the remote: materialize it, at
	// the tip just fetched, so the rest of the flow behaves exactly as for a
	// locally-started branch.
	createdBranch, err := issueflow.MaterializeBranch(ctx, deps.client, picked.BranchName)
	if err != nil {
		return err //nolint:wrapcheck // already names the branch
	}

	// Roll back the just-materialized branch when the close ends before the
	// merge commit lands (conflict dry-run, cancel at the confirm prompt, any
	// preflight error), so an aborted reviewer-initiated close leaves the
	// clone exactly as it found it. The abort may have left HEAD on the
	// materialized branch (rebase/classic preflight checkout, review
	// fast-forward), so delete via the base-switching helper; the abort may
	// also stem from a canceled context, so detach the cleanup from it.
	mergeCommitted := false
	defer func() {
		if !createdBranch || mergeCommitted {
			return
		}
		cleanupCtx := context.WithoutCancel(ctx)
		if delErr := deps.client.DeleteLocalBranchSafe(cleanupCtx, picked.BranchName, deps.cfg.Branch.Base); delErr != nil {
			fmt.Fprintf(deps.client.IO().Err, "warning: rollback materialized branch %q: %v\n",
				picked.BranchName, delErr)

			return
		}
		fmt.Fprintf(deps.client.IO().Err, "Rolled back: materialized branch %q removed\n", picked.BranchName)
	}()

	// A branch started as a worktree is checked out there, and git refuses to
	// check it out (or delete it) from the main tree. Hand the engine a client
	// on that worktree; the worktree itself is only touched after the commit.
	srcClient, wt, err := mergeflow.SourceTree(ctx, deps.client, picked.BranchName)
	if err != nil {
		return err
	}

	// The remote branch moved: the close offers to take its commits and stops.
	if err := checkRemoteBranch(ctx, deps, cmp.Or(srcClient, deps.client), picked, prompter, stop); err != nil {
		return err
	}

	reviewCleanup, err := reviewPreflight(ctx, deps, picked, srcClient)
	if err != nil {
		return err
	}

	// The review is marked closed only once the merge commit has landed.
	defer func() {
		if mergeCommitted && reviewCleanup != nil {
			stop := deps.client.IO().Spin("Closing the review")
			defer stop()
			reviewCleanup(context.WithoutCancel(ctx))
		}
	}()

	// A branch with an open pull request is merged by the forge, against the
	// pull request's base: no target picker. The branch must be the one the
	// forge shows.
	head := issueflow.PullRequestHead(deps.client, &deps.cfg.IssueTracker, picked.BranchName)
	forge, pr := issueflow.ForgePullRequest(ctx, deps.tracker, deps.client.IO().Err, head)
	stop()

	if pr != nil {
		if deps.baseOverride != "" && deps.baseOverride != pr.Base {
			return fmt.Errorf("pull request #%s targets %q, not %q", pr.Number, pr.Base, deps.baseOverride)
		}
		if err := issueflow.CheckPushed(ctx, deps.client, picked.BranchName); err != nil {
			return err //nolint:wrapcheck // says what to do
		}
	}

	var base string
	var forgeMerge *mergeflow.ForgeMerge
	if pr != nil {
		fmt.Fprintf(deps.client.IO().Out, "Pull request #%s %s against %q\n", pr.Number, pr.URL, pr.Base)
		base = pr.Base
		forgeMerge = &mergeflow.ForgeMerge{
			Forge: forge, Number: pr.Number,
			Upstream: issueflow.ForkUpstream(deps.client, &deps.cfg.IssueTracker),
		}
	} else {
		// Smart-default merge target, pre-selected in the picker: the configured
		// base (or DefaultBaseBranch), redirected to the parent integration branch
		// when the picked issue has a parent.
		base, err = issueflow.ResolveParentBranch(ctx, deps.client, picked.IssueSlug, deps.cfg.Branch.Base)
		if err != nil {
			return err
		}

		base, err = chooseMergeTarget(ctx, deps, picked, base, prompter)
		if err != nil {
			return err
		}
	}

	// Parent issue: block close until all children are merged. A child closed
	// in a sibling clone was fetched with the chains by getPickedBranch.
	if open, err := openSubTasks(ctx, deps.client, picked.IssueSlug); err != nil {
		return fmt.Errorf("check children: %w", err)
	} else if len(open) > 0 {
		return fmt.Errorf("issue %q has open sub-tasks: %v — close all sub-tasks before closing the parent",
			picked.IssueSlug, open)
	}

	// The issue-flavored commit-message prefill is the one thing the shared
	// engine cannot know: it is built from this issue's slug/type/title. A
	// repo issue mirrored with the tracker is referred to by its tracker
	// number, not by the short hash the branch is named after.
	prefill := func(s commit.MergeStrategy, sourceTip, targetTip git.Hash) map[string]any {
		return commit.IssueHint{
			IssueID:      cmp.Or(issuepkg.TrackerNumber(ctx, deps.client, picked.IssueID), picked.IssueSlug),
			BranchType:   picked.Type,
			IssueSubject: picked.Title,
			Closing:      &commit.IssueCloseInfo{FromHash: sourceTip, ToHash: targetTip, Strategy: s},
		}.Prefill(deps.cfg.CommitMessage)
	}

	res, err := mergeflow.Run(ctx, deps.client, mergeflow.Params{
		Source:             picked.BranchName,
		Target:             base,
		SourceMaterialized: createdBranch,
		SourceClient:       srcClient,
		PullRequest:        forgeMerge,
	}, prompter, prefill)
	if err != nil {
		return err
	}

	if res.Aborted {
		fmt.Fprintln(deps.client.IO().Out, "Aborted.")

		return nil
	}

	// The merge commit landed. Failures past this point are non-fatal: warn
	// and continue.
	mergeCommitted = true

	updateClosedStatus(ctx, deps, picked, prompter)

	worktreeRemoved := false
	if wt != nil {
		worktreeRemoved, err = mergeflow.RemoveWorktreeStep(
			ctx, deps.client, wt, deps.invokedFrom, prompter.ConfirmRemoveWorktree)
		if err != nil {
			return err
		}
	}

	if err := doDeleteBranch(ctx, deps.client, picked, res.Strategy, prompter, wt != nil && !worktreeRemoved); err != nil {
		return err
	}

	if res.ViaForge {
		fmt.Fprintf(deps.client.IO().Out, "Branch %q merged into %q by pull request #%s and closed.\n",
			picked.BranchName, base, pr.Number)
	} else {
		fmt.Fprintf(deps.client.IO().Out, "Branch %q merged into %q and closed.\n", picked.BranchName, base)
	}

	// After a merge by the forge the tag belongs where it merged, never on a
	// fork, even when the fork still has to get the merge. The head tells a
	// fork; ForgeMerge.Upstream does not: it is "" too for a fork whose
	// upstream URL cannot be derived.
	var tag *pushflow.TagOffer
	if !res.ViaForge || head == picked.BranchName {
		tag = pushflow.NewTagOffer(deps.client, deps.tagForms, res.ViaForge)
	}

	return proposeClosePush(ctx, &deps, base, tag)
}

// openSubTasks returns the slugs of the sub-tasks of slug that are not done: a
// child issue is done when every one of its branches is merged.
func openSubTasks(ctx context.Context, client *git.Client, slug string) ([]string, error) {
	states, _, err := branch.List(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("list branch refs: %w", err)
	}

	var (
		open     []string
		children = branch.Children(states, slug)
	)
	for i := range children {
		notMerged := func(e branch.Entry) bool { return e.Status != branch.StatusMerged }
		if slices.ContainsFunc(children[i].Entries, notMerged) {
			open = append(open, children[i].Slug)
		}
	}

	return open, nil
}

// chooseMergeTarget refines the smart-default base into the final merge target.
// When deps.baseOverride is set (from --base) it is validated and used directly.
// Otherwise, when more than one candidate branch exists, the picker is shown
// with defaultBase pre-selected; with a single candidate the default is used
// unchanged. The branch being closed is never a candidate.
func chooseMergeTarget(
	ctx context.Context,
	deps closeDeps,
	picked *branch.Row,
	defaultBase string,
	prompter ClosePrompter) (string, error) {
	if deps.baseOverride != "" {
		if deps.baseOverride == picked.BranchName {
			format := "--base %q is the branch being closed; choose a different merge target"
			return "", fmt.Errorf(format, deps.baseOverride)
		}

		ok, err := baseBranchResolves(deps.client, deps.baseOverride)
		if err != nil {
			return "", fmt.Errorf("validate --base %q: %w", deps.baseOverride, err)
		}
		if !ok {
			return "", fmt.Errorf("--base %q does not resolve to a local or remote branch", deps.baseOverride)
		}

		return deps.baseOverride, nil
	}

	locals, err := deps.client.LocalBranchNames()
	if err != nil {
		return "", fmt.Errorf("list local branches: %w", err)
	}

	candidates := mergeTargetCandidates(locals, picked.BranchName, defaultBase)
	if len(candidates) <= 1 {
		return defaultBase, nil
	}

	chosen, err := prompter.PickBaseBranch(ctx, defaultBase, candidates)
	if err != nil {
		return "", err //nolint:wrapcheck // prompter error already wrapped
	}

	return chosen, nil
}

// mergeTargetCandidates returns the branches offerable as merge targets: every
// local branch except the one being closed, with
// defaultBase guaranteed present (it may be a remote-only parent integration
// branch absent from locals). defaultBase is placed first so it leads the
// picker list.
func mergeTargetCandidates(locals []string, closing, defaultBase string) []string {
	out := make([]string, 0, len(locals)+1)
	seen := make(map[string]bool)
	add := func(name string) {
		if name == "" || name == closing || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}

	add(defaultBase)
	for _, name := range locals {
		add(name)
	}

	return out
}

// baseBranchResolves reports whether name is a usable merge target: a local
// branch, or <remote>/<name> when a remote is configured.
func baseBranchResolves(c *git.Client, name string) (bool, error) {
	exists, err := c.BranchExists(name)
	if err != nil {
		return false, fmt.Errorf("branch exists %q: %w", name, err)
	}
	if exists {
		return true, nil
	}

	remote, err := c.Remote()
	if err != nil {
		return false, fmt.Errorf("resolve remote: %w", err)
	}
	if remote != "" {
		if _, err := c.ResolveRef("refs/remotes/" + remote + "/" + name); err == nil {
			return true, nil
		}
	}

	return false, nil
}

// reviewPreflight applies the review of the issue to the close of picked. It
// returns an error when the close is refused, and changes nothing: neither
// the branch, nor the index, nor the working tree.
//
// Only the branch the review covers is gated; another variant of the issue
// closes whatever the review says, and the review stays open. For the reviewed
// branch, an approved review lets through the approved commit alone (rule A).
//
// The returned closure (nil when no review is to be closed) marks the review
// closed; runClose calls it once the merge commit has landed.
//
// The review chain (refs/zf/reviews/<ID>) is synced first, so the developer
// never has to fetch before closing.
func reviewPreflight(
	ctx context.Context, deps closeDeps, picked *branch.Row, _ *git.Client,
) (func(context.Context), error) {
	// Sync reviews (best-effort) so we see the reviewer's latest decision even
	// if the developer has not fetched since submitting for review.
	if err := reviewpkg.Sync(ctx, deps.client); err != nil {
		fmt.Fprintf(deps.client.IO().Err, "warning: sync review refs: %v\n", err)
	}

	// Read the chain — authoritative source of truth.
	ref, refErr := reviewpkg.Load(ctx, deps.client, picked.IssueSlug)
	if errors.Is(refErr, reviewpkg.ErrLegacyReview) {
		// Not treated as "no review": the blob may be a review in progress.
		drop := "git update-ref -d refs/zf/reviews/" + picked.IssueSlug
		if remote, _ := deps.client.Remote(); remote != "" {
			drop += " && git push " + remote + " --delete refs/zf/reviews/" + picked.IssueSlug
		}

		return nil, fmt.Errorf(
			"issue %q has a review written by an older git-zf.\n"+
				"Run `git zf review request` to restart it, or drop it with:\n  %s\n%w",
			picked.IssueSlug, drop, refErr)
	}
	if refErr != nil {
		return nil, fmt.Errorf("read review ref: %w", refErr)
	}

	if ref != nil {
		for _, w := range ref.Warnings {
			fmt.Fprintln(deps.client.IO().Err, w)
		}
	}

	if ref == nil || ref.Closed {
		// No open review — either none was submitted, or the issue was
		// already closed once. Proceed.
		return nil, nil
	}

	// Another variant of the issue: the review is not about this branch.
	reviewed, err := issueflow.ReviewedBranch(ctx, deps.client, ref)
	if err != nil {
		return nil, err //nolint:wrapcheck // says what failed
	}
	if reviewed != picked.BranchName {
		return nil, nil
	}

	switch ref.Status {
	case reviewpkg.StatusInReview:
		return nil, fmt.Errorf(
			"branch %q is in review (issue %q, round %d) — awaiting the reviewer's decision.\n"+
				"Run `git zf review list` to check review status: %w",
			picked.BranchName, picked.IssueSlug, ref.Round, ErrBranchLockedForReview)

	case reviewpkg.StatusChangesRequested:
		return nil, fmt.Errorf(
			"reviewer requested changes on issue %q (round %d).\n"+
				"Address feedback and run `git zf review request` for round %d: %w",
			picked.IssueSlug, ref.Round, ref.Round+1, ErrReviewChangesRequested)

	case reviewpkg.StatusApproved:
		approved, err := issueflow.ApprovedCommit(ctx, deps.client, ref.Approvals)
		if err != nil {
			return nil, err //nolint:wrapcheck // the message the user reads
		}
		if deps.cfg.Review.RequireSigned {
			if err := checkSignedApproval(ctx, deps.client, ref, approved); err != nil {
				return nil, err
			}
		}
		if err := issueflow.CheckApprovedTip(ctx, deps.client, picked.BranchName, approved); err != nil {
			return nil, err //nolint:wrapcheck // the message the user reads
		}

		// The review is kept as an audit trail and marked closed.
		return func(ctx context.Context) {
			closeOp := &reviewpkg.Op{Type: reviewpkg.OpClose}
			if err := reviewpkg.Append(ctx, deps.client, picked.IssueSlug, closeOp, false); err != nil {
				fmt.Fprintf(deps.client.IO().Err, "warning: mark review closed: %v\n", err)
			} else if err := reviewpkg.Push(ctx, deps.client, picked.IssueSlug); err != nil {
				fmt.Fprintf(deps.client.IO().Err, "warning: push review ref: %v\n", err)
			}
		}, nil
	}

	return nil, nil
}

// getPickedBranch returns (nil, nil) when there are no closable branches
// (no tracked in-progress branch resolves locally or on the remote).
//
// invokedBranch is the branch checked out in the tree the command was typed in
// (closeDeps.invokedBranch). It drives the picker's pre-selection and the
// `branch merge` nudge; client is the main-tree client, so its CurrentBranch()
// would name the wrong branch when the user is inside a linked worktree.
func getPickedBranch(
	ctx context.Context,
	client *git.Client, invokedBranch, issueID, branchName string, prompter ClosePrompter) (*branch.Row, error) {
	// Stopped before every picker; what is printed meanwhile goes above it.
	stop := client.IO().Spin("Fetching the branches and the issues")
	defer stop()

	// A branch closed or started in a sibling clone is only on the remote's
	// chains until they are fetched (best-effort).
	if err := branch.Fetch(ctx, client); err != nil {
		fmt.Fprintf(client.IO().Err, "warning: fetch branch refs: %v\n", err)
	}

	branches, err := issueflow.CloseCandidates(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("list close candidates: %w", err)
	}

	if issueID != "" {
		// The user named the issue: its branches are the only candidates, and
		// one needs no picker.
		issueflow.FetchIssues(ctx, client)
		slugs, known, err := issueSlugsOf(ctx, client, issueID)
		stop()
		if err != nil {
			return nil, err
		}
		branches = slices.DeleteFunc(branches, func(r branch.Row) bool { return !slices.Contains(slugs, r.IssueSlug) })
		if branchName != "" {
			branches = slices.DeleteFunc(branches, func(r branch.Row) bool { return r.BranchName != branchName })
			if len(branches) == 0 {
				return nil, fmt.Errorf("branch %q of issue %s is not in progress", branchName, issueID)
			}
		}
		switch len(branches) {
		case 0:
			if !known {
				// Neither an issue nor a branch chain carries the ID: a typo or
				// a stale number, not an issue waiting for a branch.
				return nil, fmt.Errorf("no issue or in-progress branch matches %q", issueID)
			}
			fmt.Fprintf(client.IO().Out, noBranchHint, issueID, issueID)

			return nil, nil
		case 1:
			return &branches[0], nil
		}

		return prompter.PickBranch(ctx, branches, invokedBranch) //nolint:wrapcheck // prompter error already wrapped
	}
	stop()

	if len(branches) == 0 {
		// Best-effort nudge: a user standing on a non-issue branch that still
		// has unmerged commits almost certainly wants `branch merge`, not
		// `issue close`. Any probe error degrades to the plain message.
		if cur := invokedBranch; cur != "" {
			// Only nudge when cur is genuinely NOT an issue branch. An issue
			// branch git-zf does not track (a fresh local branch made with
			// plain git) also lands here with zero
			// candidates — but the nudge's claim would be false, and `branch
			// merge` refuses issue branches on the same branch.Parse gate,
			// bouncing the user straight back to `issue close`. Match that gate.
			if _, parseErr := branch.Parse(cur); parseErr != nil {
				if base, baseErr := client.DefaultBaseBranch(); baseErr == nil {
					if merged, mErr := client.IsMergedInto(cur, base); mErr == nil && !merged {
						fmt.Fprintf(client.IO().Out,
							"You're on %q, which has unmerged commits but isn't an issue branch.\n"+
								"To merge it:  git zf branch merge\n", cur)

						return nil, nil
					}
				}
			}
		}

		fmt.Fprintln(client.IO().Out, "No branches available to close.")

		return nil, nil
	}

	picked, err := prompter.PickBranch(ctx, branches, invokedBranch)
	if err != nil {
		//nolint:wrapcheck // prompter error already wrapped by huhPrompter
		return nil, err
	}

	return picked, nil
}

// noBranchHint is printed by `issue close <id>` when the issue has no branch
// in progress: closing always merges, abandon is the way out.
const noBranchHint = "Issue %s has no branch in progress. To close it without a merge: git zf issue abandon %s\n"

// issueSlugsOf returns the chain slugs a branch of id may sit under: the
// display ID and the short ID of the repository issue id resolves to (a
// branch started before the export sits under the short hash), or id itself
// when the repository has no issue for it (a tracker issue with the mirror
// off, a bare slug). known reports whether an issue was found.
func issueSlugsOf(ctx context.Context, client *git.Client, id string) (slugs []string, known bool, err error) {
	rec, err := issuepkg.Resolve(ctx, client, id)
	if errors.Is(err, git.ErrIssueNotFound) {
		return []string{id}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("resolve issue %s: %w", id, err)
	}

	return slices.Compact([]string{rec.DisplayID(), rec.ShortID()}), true, nil
}

// updateClosedStatus records the branch as merged on its chain and, when a
// tracker is configured, drives the status-picker form. Every error here is
// non-fatal: the merge already committed, so the operator must be able to
// clean up drift manually. With the issue mirror on, the record and the
// tracker issue are reconciled afterwards.
func updateClosedStatus(ctx context.Context, deps closeDeps, picked *branch.Row, prompter ClosePrompter) {
	stop := deps.client.IO().Spin("Recording the merge of " + picked.BranchName)
	defer func() { stop() }() //nolint:gocritic // stop is replaced after the status picker

	// Pushed so sibling developers on other clones see this close. The same
	// chain also carries the repo issue and the tracker origin used below.
	if err := branch.SetStatus(ctx, deps.client, picked.IssueSlug, picked.BranchName, branch.StatusMerged); err != nil {
		fmt.Fprintf(deps.client.IO().Err, "warning: update branch status: %v\n", err)
	} else if err := branch.Push(ctx, deps.client, picked.IssueSlug); err != nil {
		fmt.Fprintf(deps.client.IO().Err, "warning: push branch ref: %v\n", err)
	}

	existing, _ := branch.Load(ctx, deps.client, picked.IssueSlug)
	mirror := issueflow.MirrorOf(deps.cfg, deps.tracker)
	tracked := existing != nil && existing.TrackerType != ""

	// The issue refs are fetched once, here: whoever closes the branch may
	// never have run an issue command on this clone (a teammate or reviewer
	// closing someone else's branch knows the issue only through the branch
	// chain).
	if existing != nil && (existing.IssueID != "" || mirror != nil) {
		issueflow.FetchIssues(ctx, deps.client)
	}

	// Without a mirror the record is closed before the status picker, as it
	// always was: a Ctrl-C in the picker leaves it closed.
	if mirror == nil {
		closeRepoIssue(ctx, deps.client, existing, nil)
	}

	// A tracker-typed branch follows the tracker: the operator picks the
	// status of its issue. It may carry no issue ID (started from the live
	// "assigned to me" listing) or the ID of a record born from the tracker.
	// A repo-born record can carry the tracker type too (its issue was
	// exported), hence the lookup: with the mirror it is closed below and the
	// reconcile closes the tracker issue, whatever status was picked, and the
	// branch slug need not be the tracker's number. It gets no picker.
	follows := tracked &&
		(mirror == nil || existing.IssueID == "" || trackerBornRecord(ctx, deps.client, existing))

	if follows {
		// The spinner leaves the terminal to the picker.
		pick := func(ctx context.Context, issueID, trackerType string, statuses []string) (string, error) {
			stop()
			selected, err := prompter.PickTrackerStatus(ctx, issueID, trackerType, statuses)
			if err == nil && selected != "" {
				stop = deps.client.IO().Spin("Updating the issue " + issueID)
			}

			return selected, err //nolint:wrapcheck // prompter error already wrapped
		}
		// The spinners replace IO().Err: read it at each write.
		errW := writerFunc(func(p []byte) (int, error) { return deps.client.IO().Err.Write(p) })
		issueflow.ApplyTrackerStatus(ctx, deps.tracker, errW, picked.IssueSlug, deps.cfg.IssueTracker.Type, pick)
	}

	if mirror == nil {
		return
	}

	// The record of a branch that follows the tracker is brought to it by the
	// reconcile: it is never closed directly, so that a status that leaves the
	// issue open (Redmine's "Resolved") is not overridden.
	if follows {
		issueflow.ReconcileIssues(ctx, deps.client, mirror)

		return
	}

	// Any other record is closed here, and the reconcile closes the tracker
	// issue.
	closeRepoIssue(ctx, deps.client, existing, mirror)
}

// writerFunc is an io.Writer made of a func.
type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// trackerBornRecord reports whether the branch's repo issue was imported from
// the tracker. The tracker type on the branch chain is no hint: a repo-born
// issue exported to the tracker carries one too. The caller fetched the
// issue refs.
func trackerBornRecord(ctx context.Context, client *git.Client, ref *branch.State) bool {
	rec, err := issuepkg.Load(ctx, client, ref.IssueID)

	return err == nil && rec.Tracker != nil && rec.Tracker.Born
}

// doDeleteBranch offers to delete the merged feature branch locally and on the
// remote (mirrors branch merge). heldByWorktree is true when the branch is
// still checked out in a linked worktree that was kept: git would refuse the
// local delete, so it is skipped with a warning while the remote delete still
// runs.
func doDeleteBranch(
	ctx context.Context,
	c *git.Client,
	picked *branch.Row,
	strategy commit.MergeStrategy, prompter ClosePrompter, heldByWorktree bool) error {
	shouldDelete, err := prompter.ConfirmDeleteBranch(ctx, picked.BranchName)
	if err != nil {
		//nolint:wrapcheck // prompter error already wrapped by huhPrompter
		return err
	}

	if !shouldDelete {
		return nil
	}
	stop := c.IO().Spin("Deleting the branch " + picked.BranchName)
	defer stop()

	if heldByWorktree {
		fmt.Fprintf(c.IO().Err,
			"warning: branch %q is still checked out in its worktree; delete it after `git worktree remove`\n",
			picked.BranchName)
	} else {
		force := strategy == commit.MergeStrategySquash || strategy == commit.MergeStrategyRebase
		if err := c.DeleteLocalBranch(ctx, picked.BranchName, force); err != nil {
			fmt.Fprintf(c.IO().Err, "warning: delete branch: %v\n", err)
		}
	}

	if c.RemoteBranchExists(ctx, picked.BranchName) {
		if err := c.DeleteRemoteBranch(ctx, picked.BranchName); err != nil {
			fmt.Fprintf(c.IO().Err, "warning: delete remote branch: %v\n", err)
		}
	}

	return nil
}

// proposeClosePush offers to push the merge target (base) after a successful
// close, with the offer of a version tag (nil for none). No-op when no confirm
// was wired (tests) or when gating/skip applies.
func proposeClosePush(ctx context.Context, deps *closeDeps, base string, tag *pushflow.TagOffer) error {
	if deps.pushConfirm == nil {
		return nil
	}
	skip, auto, err := pushflow.ResolveFlags(deps.push, deps.noPush, deps.cfg.Push.Propose)
	if err != nil {
		return err
	}
	return pushflow.Propose(ctx, deps.client, pushflow.Opts{
		Branch:      base,
		Skip:        skip,
		AutoConfirm: auto,
		Tag:         tag,
	}, deps.pushConfirm)
}

// checkSignedApproval enforces review.require-signed: one approval of the
// round that names approved, the approved commit, must carry a signature git
// trusts.
func checkSignedApproval(ctx context.Context, client *git.Client, st *reviewpkg.State, approved string) error {
	lines := make([]string, 0, len(st.Approvals))
	for _, a := range st.Approvals {
		state := reviewpkg.SignatureState(ctx, client, a.Commit)
		if state == reviewpkg.SigVerified && a.ApprovedSHA == approved {
			return nil
		}
		lines = append(lines, fmt.Sprintf("  %s: %s, approved %.7s", a.Author, state, a.ApprovedSHA))
	}

	return fmt.Errorf(
		"issue %q, round %d: no approval of the approved commit %.7s carries a signature git trusts "+
			"(review.require-signed is set).\n%s\n"+
			"The reviewer must sign the approval (`[review] require-signed = true` on the reviewer's clone, "+
			"or commit.gpgsign); verifying an SSH signature needs gpg.ssh.allowedSignersFile on this clone.\n"+
			"Run `git zf review request` for a new round: %w",
		st.Slug, st.Round, approved, strings.Join(lines, "\n"), ErrApprovalNotSigned)
}
