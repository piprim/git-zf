package branch

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

// Actions are what the branch table opens in other command groups. The root
// fills them; a nil func removes the entry from the table.
type Actions struct {
	CloseIssue func(ctx context.Context, ioStreams *pkg.IO, issueSlug, branchName string) error
	Log        func(ctx context.Context, c *git.Client, ref string) error
}

// tableDepsFor is the production tableDeps of one run of the table.
func (b Branch) tableDepsFor(cmd *cobra.Command, c *git.Client, remote string) *tableDeps {
	d := &tableDeps{
		client: c, cfg: b.appConfig, remote: remote, stdout: os.Stdout, stderr: os.Stderr,
		pr: func(ctx context.Context, name string) error {
			pd, err := b.prDepsFor(c, cmdutil.PushFlags{}, false)
			if err != nil {
				return err
			}

			return runPr(ctx, pd, name)
		},
		newBranch: func(context.Context) error { return b.newRunE(cmd, "") },
		track: func(ctx context.Context, name string) error {
			return issueflow.Track(ctx, c, b.appConfig, issueflow.NewHuhStartPrompter(), name)
		},
		merge: func(ctx context.Context, source SourceBranch) error {
			target, err := c.CurrentBranch()
			if err != nil {
				return fmt.Errorf("resolve current branch: %w", err)
			}
			if target == "" || target == "HEAD" { //nolint:goconst // go-git's name of a detached HEAD
				return errors.New("checkout a branch before merging into it (HEAD is detached)")
			}

			md := b.mergeDepsFor(c, cmdutil.PushFlags{})

			return runMergeSource(ctx, md, b.mergePrompter(c, b.appConfig), target, source)
		},
		prune: func(ctx context.Context) error {
			return runPrune(ctx, os.Stdout, c, &huhPrunePrompter{}, pruneFlags{})
		},
		pruneTracker: func(ctx context.Context) error {
			if b.appConfig.IssueTracker.Type == "" {
				return errors.New("no issue tracker is configured")
			}
			tr, err := tracker.New(b.appConfig.IssueTracker)
			if err != nil {
				return fmt.Errorf("build tracker: %w", err)
			}

			return runPruneTracker(ctx, os.Stdout, c, c, tr, &huhTrackerPrunePrompter{}, pruneTrackerFlags{})
		},
	}
	if lent := b.actions.Log; lent != nil {
		d.log = func(ctx context.Context, ref string) error { return lent(ctx, c, ref) }
	}
	if lent := b.actions.CloseIssue; lent != nil {
		d.closeIssue = func(ctx context.Context, slug, name string) error {
			// Its own streams: the close spins on them, and c holds another.
			return lent(ctx, cmdutil.IOForCmd(cmd), slug, name)
		}
	}

	return d
}
