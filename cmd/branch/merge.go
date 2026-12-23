package branch

import (
	"context"
	"errors"
	"fmt"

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
		Short: "Merge a branch into the current branch",
		Long: `Pick a local or remote branch and merge it into the current branch
(rebase, squash, or classic), then optionally delete it and push. Any branch
can be the source: one git zf created, or a plain git branch that follows no
naming convention. Issue branches are refused — use ` + "`git zf issue close`" + ` for those.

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
}

// runMerge merges a picked source branch into the current branch via the shared
// mergeflow engine, refusing issue-branch sources and running the post-merge
// delete/push steps.
func runMerge(ctx context.Context, d mergeDeps, prompter MergePrompter) (err error) {
	// Not CurrentBranch, which says "heads/<name>" when a tag has that name.
	target, err := d.client.HeadBranch(ctx)
	if err != nil {
		return fmt.Errorf("resolve current branch: %w", err)
	}
	if target == "" {
		return errors.New("checkout a branch before merging into it (HEAD is detached)")
	}

	if err := fetchForMerge(ctx, d.client); err != nil {
		return err
	}

	sources, err := collectSources(d.client, target)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		fmt.Fprintln(d.client.IO().Out, "No other branches to merge.")

		return nil
	}

	source, err := prompter.PickSource(ctx, sources)
	if err != nil {
		return err //nolint:wrapcheck // prompter already wraps
	}

	return mergeFetched(ctx, d, prompter, target, source)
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

// runMergeSource merges source into target (the current branch) without the
// source picker: the branch table calls it with the row under the cursor.
func runMergeSource(ctx context.Context, d mergeDeps, prompter MergePrompter, target string, source SourceBranch) error {
	if err := fetchForMerge(ctx, d.client); err != nil {
		return err
	}

	return mergeFetched(ctx, d, prompter, target, source)
}

// mergeFetched is runMergeSource once the remote was fetched.
func mergeFetched(ctx context.Context, d mergeDeps, prompter MergePrompter, target string, source SourceBranch) (err error) {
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

		return nil
	}
	if st, e, ferr := branchpkg.Find(ctx, d.client, source.Name); ferr != nil {
		// Not merged on a guess: the records are what says it is not an issue branch.
		return fmt.Errorf("read the branch records: %w", ferr)
	} else if e != nil && e.Status == branchpkg.StatusInProgress {
		fmt.Fprintf(d.client.IO().Out,
			"%q is tracked for issue %s. Use \"git zf issue close\" to merge it safely —\n"+
				"that runs the review check, the sub-task guard, and the tracker update.\n",
			source.Name, st.Slug)

		return nil
	}

	if err := checkSourceRemote(ctx, d.client, source); err != nil {
		return err
	}

	// Every step down to the strategy picker may ask the remote or the forge.
	stop := d.client.IO().Spin("Checking the pull request of " + source.Name)
	defer func() { stop() }() //nolint:gocritic // stop is replaced by the delete's spinner

	mergeCommitted := false
	created := false
	if source.RemoteOnly {
		created, err = issueflow.MaterializeBranch(ctx, d.client, source.Name)
		if err != nil {
			return err
		}
	}

	// Roll back a just-materialized source when the merge does not commit, so an
	// aborted/failed merge leaves no orphaned local branch.
	defer func() {
		if !created || mergeCommitted {
			return
		}
		cleanupCtx := context.WithoutCancel(ctx)
		if delErr := d.client.DeleteLocalBranchSafe(cleanupCtx, source.Name, d.cfg.Branch.Base); delErr != nil {
			fmt.Fprintf(d.client.IO().Err, "warning: rollback materialized branch %q: %v\n", source.Name, delErr)
		}
	}()

	// A source with an open pull request is merged by the forge; the pull
	// request must target the current branch and the source must be the one
	// the forge shows.
	head := issueflow.PullRequestHead(d.client, &d.cfg.IssueTracker, source.Name)
	forge, pr := issueflow.ForgePullRequest(ctx, d.tracker, d.client.IO().Err, head)
	var forgeMerge *mergeflow.ForgeMerge
	if pr != nil {
		if pr.Base != target {
			return fmt.Errorf("pull request #%s targets %q, not the current branch %q", pr.Number, pr.Base, target)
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

	// Post-merge: offer to remove the source's worktree (when it has one), then
	// to delete the source (local + remote), then propose push.
	worktreeRemoved := false
	if wt != nil {
		// invokedFrom is "" on purpose: the target is the current branch, so the
		// user cannot be standing in the source's worktree.
		worktreeRemoved, err = mergeflow.RemoveWorktreeStep(ctx, d.client, wt, "", prompter.ConfirmRemoveWorktree)
		if err != nil {
			return err
		}
	}

	if del, derr := prompter.ConfirmDeleteBranch(ctx, source.Name); derr != nil {
		return derr //nolint:wrapcheck // prompter already wraps
	} else if del {
		stop = d.client.IO().Spin("Deleting the branch " + source.Name)
		if wt != nil && !worktreeRemoved {
			fmt.Fprintf(d.client.IO().Err,
				"warning: branch %q is still checked out in its worktree; delete it after `git worktree remove`\n",
				source.Name)
		} else {
			force := res.Strategy == commit.MergeStrategySquash || res.Strategy == commit.MergeStrategyRebase
			if delErr := d.client.DeleteLocalBranch(ctx, source.Name, force); delErr != nil {
				fmt.Fprintf(d.client.IO().Err, "warning: delete branch: %v\n", delErr)
			}
		}
		if d.client.RemoteBranchExists(ctx, source.Name) {
			if rErr := d.client.DeleteRemoteBranch(ctx, source.Name); rErr != nil {
				fmt.Fprintf(d.client.IO().Err, "warning: delete remote branch: %v\n", rErr)
			}
		}
		stop()
	}

	if d.pushConfirm != nil {
		skip, auto, rerr := pushflow.ResolveFlags(d.push, d.noPush, d.cfg.Push.Propose)
		if rerr != nil {
			return rerr //nolint:wrapcheck // pushflow already wraps
		}
		opts := pushflow.Opts{Branch: target, Skip: skip, AutoConfirm: auto}
		// After a merge by the forge the tag belongs where it merged, never on
		// a fork, even when the fork still has to get the merge. The head tells
		// a fork; ForgeMerge.Upstream does not: it is "" too for a fork whose
		// upstream URL cannot be derived.
		if !res.ViaForge || head == source.Name {
			opts.Tag = pushflow.NewTagOffer(d.client, d.tagForms, res.ViaForge)
		}
		if perr := pushflow.Propose(ctx, d.client, opts, d.pushConfirm); perr != nil {
			return perr //nolint:wrapcheck // pushflow already wraps
		}
	}

	if res.ViaForge {
		fmt.Fprintf(d.client.IO().Out, "Branch %q merged into %q by pull request #%s.\n", source.Name, target, pr.Number)
	} else {
		fmt.Fprintf(d.client.IO().Out, "Branch %q merged into %q.\n", source.Name, target)
	}

	return nil
}

// collectSources returns local ∪ remote-only branches minus target, with
// remote-only entries flagged. A RemoteBranchNames error degrades to local-only.
func collectSources(c *git.Client, target string) ([]SourceBranch, error) {
	locals, err := c.LocalBranchNames()
	if err != nil {
		return nil, fmt.Errorf("list local branches: %w", err)
	}

	localSet := make(map[string]bool, len(locals))
	var out []SourceBranch
	for _, n := range locals {
		if n == target {
			continue
		}
		localSet[n] = true
		out = append(out, SourceBranch{Name: n})
	}

	remotes, err := c.RemoteBranchNames()
	if err != nil {
		return out, nil //nolint:nilerr // best-effort: degrade to local-only
	}
	for _, n := range remotes {
		if n == target || localSet[n] {
			continue
		}
		out = append(out, SourceBranch{Name: n, RemoteOnly: true})
	}

	return out, nil
}
