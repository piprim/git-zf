package branch

import (
	"context"
	"errors"
	"fmt"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

// prDeps bundles what runPr needs; the E2E rig builds it directly.
type prDeps struct {
	client            *git.Client
	cfg               *config.AppConfig
	forge             tracker.PullRequests // nil ⇒ the tracker has no pull requests
	trackerType       string               // "" ⇒ no tracker configured
	push, noPush, yes bool
	pushConfirm       pushflow.ConfirmFunc
	form              issueflow.PullRequestForm
}

func (b Branch) prCmd() *cobra.Command {
	var (
		pf  cmdutil.PushFlags
		yes bool
	)
	cmd := &cobra.Command{
		Use:   "pr [branch]",
		Short: "Open a pull request for a branch on the forge",
		Long: `Open a pull request for the branch (the current one by default) on the
issue tracker's forge, GitHub or Forgejo. The branch is pushed first when it
is not on the remote. A branch that already has an open pull request gets its
URL printed.

The form is prefilled from the branch's issue: its title, its parent branch as
the base, and "Closes #N" when the issue is mirrored with the tracker.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := cmdutil.NewClientForCmd(cmd, b.appConfig)
			if err != nil {
				return err //nolint:wrapcheck // already names the cause
			}
			d, err := b.prDepsFor(c, pf, yes)
			if err != nil {
				return err
			}

			name := ""
			if len(args) == 1 {
				name = args[0]
			}

			return runPr(cmd.Context(), d, name)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "non-interactive: refused, a pull request needs a title")
	cmdutil.AddPushFlags(cmd, &pf)

	return cmd
}

// prDepsFor is the production prDeps: pf and yes hold the flags of `branch
// pr`, and are the zero values for the table.
func (b Branch) prDepsFor(c *git.Client, pf cmdutil.PushFlags, yes bool) (prDeps, error) {
	d := prDeps{
		client: c, cfg: b.appConfig, trackerType: b.appConfig.IssueTracker.Type,
		pushConfirm: pushflow.NewHuhConfirm(), form: issueflow.HuhPullRequestForm(),
	}
	d.push, d.noPush, d.yes = pf.Push, pf.NoPush, yes
	if d.trackerType != "" {
		t, err := tracker.New(b.appConfig.IssueTracker)
		if err != nil {
			return d, fmt.Errorf("init tracker: %w", err)
		}
		d.forge = tracker.PullRequestsOf(t)
	}

	return d, nil
}

// runPr opens a pull request for branchName (the current branch when "").
func runPr(ctx context.Context, d prDeps, branchName string) error {
	switch {
	case d.trackerType == "":
		return errors.New("no issue tracker is configured: a pull request needs a forge (github or forgejo)")
	case d.forge == nil:
		return fmt.Errorf("the issue tracker %q has no pull requests", d.trackerType)
	case d.yes:
		return errors.New("a pull request needs a title: run without --yes")
	}

	if branchName == "" {
		cur, err := d.client.CurrentBranch()
		if err != nil || cur == "" || cur == "HEAD" {
			return errors.New("checkout a branch, or name one: git zf branch pr <branch>")
		}
		branchName = cur
	}
	if ok, err := d.client.BranchExists(branchName); err != nil || !ok {
		return fmt.Errorf("branch %q does not exist in this clone", branchName)
	}

	draft := issueflow.PullRequestDraftFor(ctx, d.client, d.cfg, branchName)
	if branchName == draft.Base {
		return fmt.Errorf("%q is the base branch: a pull request needs a feature branch", branchName)
	}

	remote, err := d.client.Remote()
	if err != nil {
		return fmt.Errorf("resolve remote: %w", err)
	}
	if remote == "" {
		return errors.New("this clone has no remote: a pull request needs the branch on the forge")
	}

	// The pull request needs the branch on the forge.
	if _, toPush, err := d.client.PushDryRun(ctx, branchName); err != nil {
		return fmt.Errorf("check %q against %s: %w", branchName, remote, err)
	} else if toPush {
		skip, auto, err := pushflow.ResolveFlags(d.push, d.noPush, true)
		if err != nil {
			return err //nolint:wrapcheck // pushflow already wraps
		}
		if skip {
			return fmt.Errorf("branch %q is not on %s yet: push it first", branchName, remote)
		}
		if err := pushflow.Propose(ctx, d.client, pushflow.Opts{Branch: branchName, AutoConfirm: auto}, d.pushConfirm); err != nil {
			return err //nolint:wrapcheck // pushflow already wraps
		}
		if _, still, _ := d.client.PushDryRun(ctx, branchName); still {
			fmt.Fprintln(d.client.IO().Out, "Aborted.")

			return nil
		}
	}

	//nolint:wrapcheck // issueflow words it
	return issueflow.OpenPullRequest(ctx, d.client.IO().Out, d.forge, branchName, draft, d.form)
}
