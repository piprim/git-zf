package branch

import (
	"context"
	"errors"
	"fmt"
	"slices"

	branchpkg "github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/mergeflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

func (b Branch) mergeCmd() *cobra.Command {
	var pf cmdutil.PushFlags
	cmd := &cobra.Command{
		Use:   "merge",
		Short: "Merge a branch into another",
		Long: `Pick the branch to merge, then the branch to merge it into, and merge
(rebase, squash, or classic), then optionally delete the merged branch and
push. Any branch can be merged: one git zf created, or a plain git branch
that follows no naming convention. Issue branches are refused — use ` + "`git zf issue close`" + ` for those.

Both lists show the newest commit first. The branch to merge is picked among
the local branches, then the ones that exist only on the remote; the current
branch is in the list and preselected. The branch to merge into is a local
one: the current branch is preselected, or, when the current branch is the
one merged, the closest branch in its history (most often the branch it was
created from). Nothing is checked out before the merge is confirmed: a
refusal or a declined confirmation leaves you where you were, and a merge
leaves you on the branch merged into.

The remote is fetched first. When it does not answer nothing is merged,
whatever the strategy. A source whose remote branch holds commits the local
one lacks is refused too: take them, then run the merge again.

When the branch pushed is the base branch and its history holds a version tag
(v1.2.3 or 1.2.3), the push first offers the next versions, or a name you
type; the tag and the branch are pushed together or not at all. --push asks
nothing and tags nothing.`,
		RunE: func(cmd *cobra.Command, _ []string) error { return b.mergeRunE(cmd, pf) },
	}
	cmdutil.AddPushFlags(cmd, &pf)

	return cmd
}

func (b Branch) mergeRunE(cmd *cobra.Command, pf cmdutil.PushFlags) error {
	ctx := cmd.Context()

	c, err := cmdutil.NewClientForCmd(cmd, b.appConfig)
	if err != nil {
		return err
	}

	return runMerge(ctx, b.mergeDepsFor(c, pf), b.mergePrompter(c, b.appConfig))
}

// mergeDepsFor is the production mergeDeps: pf holds the push flags of
// `branch merge`, and is the zero value for the table.
func (b Branch) mergeDepsFor(c *git.Client, pf cmdutil.PushFlags) mergeDeps {
	d := mergeDeps{
		client: c, cfg: b.appConfig,
		push: pf.Push, noPush: pf.NoPush,
		pushConfirm: pushflow.NewHuhConfirm(), tagForms: pushflow.NewHuhTagForms(),
	}
	if b.appConfig.IssueTracker.Type != "" {
		t, err := tracker.New(b.appConfig.IssueTracker)
		if err != nil {
			fmt.Fprintf(c.IO().Err, "warning: init tracker: %v\n", err)
		} else {
			d.tracker = t
		}
	}

	return d
}

// mergeDeps bundles what runMerge needs; the E2E rig builds it directly.
type mergeDeps struct {
	client       *git.Client
	cfg          *config.AppConfig
	push, noPush bool
	pushConfirm  pushflow.ConfirmFunc
	tagForms     pushflow.TagForms // the zero value never offers a version tag
	tracker      tracker.Tracker   // nil ⇒ no forge
	// pickTarget asks the branch to merge into. nil ⇒ no question: the
	// current branch, which is what m on another row of the table wants.
	pickTarget pickTargetFunc
}

// pickTargetFunc asks which of targets the branch source is merged into, the
// cursor starting on cursor, one of them; huh.ErrUserAborted on esc.
type pickTargetFunc func(ctx context.Context, source string, targets []string, cursor string) (string, error)

// currentBranch is the branch a merge starts from; a detached HEAD is refused.
func currentBranch(ctx context.Context, c *git.Client) (string, error) {
	// Not CurrentBranch, which says "heads/<name>" when a tag has that name.
	name, err := c.HeadBranch(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve current branch: %w", err)
	}
	if name == "" {
		return "", errors.New("checkout a branch before merging (HEAD is detached)")
	}

	return name, nil
}

// runMerge asks the branch to merge, then the branch to merge it into, and
// merges through the shared mergeflow engine. It checks nothing out: the
// engine moves HEAD to the target, once the merge is confirmed.
func runMerge(ctx context.Context, d mergeDeps, prompter MergePrompter) error {
	current, err := currentBranch(ctx, d.client)
	if err != nil {
		return err
	}

	if err := fetchForMerge(ctx, d.client); err != nil {
		return err
	}

	sources, err := collectSources(ctx, d.client, current)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		fmt.Fprintln(d.client.IO().Out, "No other branches to merge.")

		return nil
	}

	// The cursor is a line of the list: the current branch is not one when it
	// is unborn or orphan, or the only local branch.
	cursor := sources[0].Name
	if slices.ContainsFunc(sources, func(s SourceBranch) bool { return s.Name == current }) {
		cursor = current
	}
	source, err := prompter.PickSource(ctx, sources, cursor)
	if err != nil {
		return err //nolint:wrapcheck // prompter already wraps
	}

	d.pickTarget = prompter.PickTarget // d is a copy

	return mergeSource(ctx, d, prompter, current, source)
}

// ErrRemoteUnreachable is returned by a merge whose fetch failed: what the
// remote holds of the source is unknown, and a squash would merge without it.
var ErrRemoteUnreachable = errors.New("the remote did not answer, nothing was merged")

// fetchForMerge fetches the remote before a merge asks or changes anything.
// No remote is no error; one that does not answer stops the merge, whatever
// the strategy.
func fetchForMerge(ctx context.Context, c *git.Client) error {
	stop := c.IO().Spin("Fetching the remote")
	defer stop()

	if err := c.FetchQuiet(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrRemoteUnreachable, err)
	}
	// The branch chains too: the name of a branch tracked under a free name
	// does not say it is an issue branch, only its record does.
	if err := branchpkg.FetchQuiet(ctx, c); err != nil {
		return fmt.Errorf("%w: %w", ErrRemoteUnreachable, err)
	}

	return nil
}

// ErrRemoteMoved is returned by a merge whose source lacks commits its remote
// branch holds: merging the local copy would leave them out.
var ErrRemoteMoved = errors.New("the remote branch moved, nothing was merged")

// checkSourceRemote refuses a source whose remote branch, just fetched, holds
// commits the local one lacks, and prints the command that takes them. A
// remote-only source is created at the remote's tip and needs no check.
func checkSourceRemote(ctx context.Context, c *git.Client, source SourceBranch) error {
	if source.RemoteOnly {
		return nil
	}
	rel, remoteRef, err := issueflow.RemoteOf(ctx, c, source.Name)
	if err != nil {
		return err //nolint:wrapcheck // names the command
	}

	var take string
	switch rel {
	case issueflow.RemoteBehind:
		take = "git merge --ff-only " + remoteRef
	case issueflow.RemoteDiverged:
		take = "git merge " + remoteRef + "   (or, if the remote branch was rewritten: git rebase " + remoteRef + ")"
	default:
		return nil
	}

	n, err := c.CommitsAhead(ctx, remoteRef, source.Name)
	if err != nil {
		return fmt.Errorf("count the commits of %s: %w", remoteRef, err)
	}
	fmt.Fprintf(c.IO().Out,
		"%s holds %d commit(s) branch %q lacks. Nothing was changed.\n"+
			"Take them on that branch, look at them, then run the merge again:\n  %s\n",
		remoteRef, n, source.Name, take)

	return ErrRemoteMoved
}

// runMergeSource merges source without the source picker: the branch table
// calls it with the row under the cursor. current is the branch the user is
// on, and the target unless d.pickTarget asks for another.
func runMergeSource(ctx context.Context, d mergeDeps, prompter MergePrompter, current string, source SourceBranch) error {
	if err := fetchForMerge(ctx, d.client); err != nil {
		return err
	}

	return mergeSource(ctx, d, prompter, current, source)
}

// mergeSource is the one sequence of a merge once the remote was fetched:
// the checks of the source, the target, the merge. Nothing is checked out
// before the engine does, so a refusal leaves the user on current.
func mergeSource(ctx context.Context, d mergeDeps, prompter MergePrompter, current string, source SourceBranch) error {
	if ok, err := checkSource(ctx, d, source); err != nil || !ok {
		return err
	}

	target, err := targetFor(ctx, d, current, source)
	if err != nil {
		return err
	}

	return mergeFetched(ctx, d, prompter, target, source)
}

// targetFor returns the branch source is merged into: current without
// d.pickTarget, else the local branch the user picks, newest commit first.
// The cursor starts on current, or on the closest branch in history when
// current is the branch merged.
func targetFor(ctx context.Context, d mergeDeps, current string, source SourceBranch) (string, error) {
	if d.pickTarget == nil {
		return current, nil
	}

	locals, err := d.client.LocalBranchesByDate(ctx)
	if err != nil {
		return "", fmt.Errorf("list local branches: %w", err)
	}
	targets := slices.DeleteFunc(locals, func(n string) bool { return n == source.Name })
	if len(targets) == 0 {
		return "", fmt.Errorf("no local branch to merge %q into", source.Name)
	}

	cursor := current
	// A remote-only source has no local ref for ClosestBranch to read, and
	// is never the current branch (collectSources).
	if !source.RemoteOnly && source.Name == current {
		if cursor, err = d.client.ClosestBranch(ctx, source.Name); err != nil {
			return "", fmt.Errorf("find the branch closest to %q: %w", source.Name, err)
		}
	}
	if !slices.Contains(targets, cursor) { // an unborn or orphan current branch
		cursor = targets[0]
	}

	return d.pickTarget(ctx, source.Name, targets, cursor) // as it is: huh.ErrUserAborted on esc
}

// checkSource says whether source may be merged here, before the target is
// asked: it reads the source alone. A refusal is printed and ok is false; an
// issue branch is refused with no error, as a redirection.
func checkSource(ctx context.Context, d mergeDeps, source SourceBranch) (ok bool, err error) {
	// SAFETY: refuse issue-branch sources — merging one here would bypass the
	// review check, sub-task guard, and tracker update that issue close
	// runs. The gate is branch.Parse, so it also catches remote-only issue
	// branches git-zf does not track here; then the chains, for a branch
	// tracked in progress under a free name.
	if parsed, perr := branchpkg.Parse(source.Name); perr == nil {
		fmt.Fprintf(d.client.IO().Out,
			"%q is an issue branch (%s). Use \"git zf issue close\" to merge it safely —\n"+
				"that runs the review check, the sub-task guard, and the tracker update.\n",
			source.Name, parsed.IssueID())

		return false, nil
	}
	if st, e, ferr := branchpkg.Find(ctx, d.client, source.Name); ferr != nil {
		// Not merged on a guess: the records are what says it is not an issue branch.
		return false, fmt.Errorf("read the branch records: %w", ferr)
	} else if e != nil && e.Status == branchpkg.StatusInProgress {
		fmt.Fprintf(d.client.IO().Out,
			"%q is tracked for issue %s. Use \"git zf issue close\" to merge it safely —\n"+
				"that runs the review check, the sub-task guard, and the tracker update.\n",
			source.Name, st.Slug)

		return false, nil
	}

	if err := checkSourceRemote(ctx, d.client, source); err != nil {
		return false, err
	}

	return true, nil
}

// mergeFetched merges source into target once the source was checked: the
// pull request, the strategy, the confirmation, the merge, then the delete
// and the push. target need not be the current branch: the engine checks it
// out after the confirmation.
func mergeFetched(
	ctx context.Context, d mergeDeps, prompter MergePrompter, target string, source SourceBranch,
) (err error) {
	// Every step down to the strategy picker may ask the remote or the forge.
	stop := d.client.IO().Spin("Checking the pull request of " + source.Name)
	defer stop()

	mergeCommitted := false
	created := false
	if source.RemoteOnly {
		created, err = issueflow.MaterializeBranch(ctx, d.client, source.Name)
		if err != nil {
			return err
		}
	}

	// An aborted or failed merge leaves no orphaned local branch.
	defer func() {
		if created && !mergeCommitted {
			d.rollbackMaterialized(ctx, source.Name, target)
		}
	}()

	// A source with an open pull request is merged by the forge; the pull
	// request must target the branch picked and the source must be the one
	// the forge shows.
	head := issueflow.PullRequestHead(d.client, &d.cfg.IssueTracker, source.Name)
	forge, pr := issueflow.ForgePullRequest(ctx, d.tracker, d.client.IO().Err, head)
	var forgeMerge *mergeflow.ForgeMerge
	if pr != nil {
		if pr.Base != target {
			return fmt.Errorf("pull request #%s targets %q, not %q", pr.Number, pr.Base, target)
		}
		if err := issueflow.CheckPushed(ctx, d.client, source.Name); err != nil {
			return err //nolint:wrapcheck // says what to do
		}
		fmt.Fprintf(d.client.IO().Out, "Pull request #%s %s against %q\n", pr.Number, pr.URL, pr.Base)
		forgeMerge = &mergeflow.ForgeMerge{
			Forge: forge, Number: pr.Number, Upstream: issueflow.ForkUpstream(d.client, &d.cfg.IssueTracker),
		}
	}

	// A source checked out in a linked worktree cannot be checked out here;
	// give the engine a client on that worktree instead.
	srcClient, wt, err := mergeflow.SourceTree(ctx, d.client, source.Name)
	stop()
	if err != nil {
		return err
	}

	prefill := func(_ commit.MergeStrategy, _, _ git.Hash) map[string]any {
		return map[string]any{"subject": fmt.Sprintf("Merge %q into %q", source.Name, target)}
	}

	res, err := mergeflow.Run(ctx, d.client, mergeflow.Params{
		Source: source.Name, Target: target, SourceMaterialized: created, SourceClient: srcClient, PullRequest: forgeMerge,
	}, prompter, prefill)
	if err != nil {
		return err
	}

	if res.Aborted {
		fmt.Fprintln(d.client.IO().Out, "Aborted.")

		return nil
	}
	mergeCommitted = true

	if err := d.removeSource(ctx, prompter, source.Name, wt, res.Strategy); err != nil {
		return err
	}

	// After a merge by the forge the tag belongs where it merged, never on a
	// fork, even when the fork still has to get the merge. The head tells a
	// fork; ForgeMerge.Upstream does not: it is "" too for a fork whose
	// upstream URL cannot be derived.
	var tag *pushflow.TagOffer
	if !res.ViaForge || head == source.Name {
		tag = pushflow.NewTagOffer(d.client, d.tagForms, res.ViaForge)
	}
	if err := proposeMergePush(ctx, d, target, tag); err != nil {
		return err
	}

	if res.ViaForge {
		fmt.Fprintf(d.client.IO().Out, "Branch %q merged into %q by pull request #%s.\n", source.Name, target, pr.Number)
	} else {
		fmt.Fprintf(d.client.IO().Out, "Branch %q merged into %q.\n", source.Name, target)
	}

	return nil
}

// rollbackMaterialized deletes the branch source, just created from the
// remote for a merge that did not commit. A failed rebase leaves it checked
// out: HEAD then moves to target, a local branch for sure, which the base
// branch is not (none detected, or not local). A failure is a warning.
func (d mergeDeps) rollbackMaterialized(ctx context.Context, source, target string) {
	cleanupCtx := context.WithoutCancel(ctx)
	if err := d.client.DeleteLocalBranchSafe(cleanupCtx, source, target); err != nil {
		fmt.Fprintf(d.client.IO().Err, "warning: rollback materialized branch %q: %v\n", source, err)
	}
}

// removeSource runs after a merge that committed: it offers to remove the
// worktree holding source (wt, nil when none does), then to delete source,
// local and remote. A delete that fails is a warning: the merge is done.
func (d mergeDeps) removeSource(
	ctx context.Context, prompter MergePrompter, source string, wt *git.Worktree, strategy commit.MergeStrategy,
) error {
	worktreeRemoved := false
	if wt != nil {
		// invokedFrom is "" on purpose: SourceTree returns a worktree only when
		// it is not the caller's, so the user cannot be standing in it.
		var err error
		worktreeRemoved, err = mergeflow.RemoveWorktreeStep(ctx, d.client, wt, "", prompter.ConfirmRemoveWorktree)
		if err != nil {
			return err //nolint:wrapcheck // names the step
		}
	}

	del, err := prompter.ConfirmDeleteBranch(ctx, source)
	if err != nil || !del {
		return err //nolint:wrapcheck // prompter already wraps
	}

	stop := d.client.IO().Spin("Deleting the branch " + source)
	defer stop()

	if wt != nil && !worktreeRemoved {
		fmt.Fprintf(d.client.IO().Err,
			"warning: branch %q is still checked out in its worktree; delete it after `git worktree remove`\n",
			source)
	} else {
		force := strategy == commit.MergeStrategySquash || strategy == commit.MergeStrategyRebase
		if delErr := d.client.DeleteLocalBranch(ctx, source, force); delErr != nil {
			fmt.Fprintf(d.client.IO().Err, "warning: delete branch: %v\n", delErr)
		}
	}
	if d.client.RemoteBranchExists(ctx, source) {
		if rErr := d.client.DeleteRemoteBranch(ctx, source); rErr != nil {
			fmt.Fprintf(d.client.IO().Err, "warning: delete remote branch: %v\n", rErr)
		}
	}

	return nil
}

// proposeMergePush offers the push of target after a merge, with tag as its
// version tag question (nil asks none). No pushConfirm, no proposal.
func proposeMergePush(ctx context.Context, d mergeDeps, target string, tag *pushflow.TagOffer) error {
	if d.pushConfirm == nil {
		return nil
	}

	skip, auto, err := pushflow.ResolveFlags(d.push, d.noPush, d.cfg.Push.Propose)
	if err != nil {
		return err //nolint:wrapcheck // pushflow already wraps
	}

	opts := pushflow.Opts{Branch: target, Skip: skip, AutoConfirm: auto, Tag: tag}

	return pushflow.Propose(ctx, d.client, opts, d.pushConfirm) //nolint:wrapcheck // pushflow already wraps
}

// collectSources returns the branches a merge may take: the local ones,
// newest commit first, then the remote-only ones, newest first and flagged.
// The current branch is one of them. A source needs a target, so a single
// local branch is left out. The remote branch named as current is never
// remote-only: on an unborn or orphan branch, creating it would move HEAD. A
// source named current is therefore the local, checked-out branch. An error
// of the remote listing degrades to the local branches alone.
func collectSources(ctx context.Context, c *git.Client, current string) ([]SourceBranch, error) {
	locals, err := c.LocalBranchesByDate(ctx)
	if err != nil {
		return nil, fmt.Errorf("list local branches: %w", err)
	}

	out := make([]SourceBranch, 0, len(locals))
	if len(locals) > 1 {
		for _, n := range locals {
			out = append(out, SourceBranch{Name: n})
		}
	}

	remotes, err := c.RemoteBranchesByDate(ctx)
	if err != nil {
		return out, nil //nolint:nilerr // best-effort: degrade to local-only
	}
	for _, n := range remotes {
		if n == current || slices.Contains(locals, n) {
			continue
		}
		out = append(out, SourceBranch{Name: n, RemoteOnly: true})
	}

	return out, nil
}
