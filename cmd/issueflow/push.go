package issueflow

import (
	"context"
	"fmt"
	"io"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tracker"
)

// PushStep is one push proposal of the current branch: what git zf commit
// offers after a commit and what git zf push does.
type PushStep struct {
	// Branch is read by the caller with HeadBranch.
	Branch         string
	Skip           bool
	AutoConfirm    bool
	NonInteractive bool
	// Alone offers the version tag with nothing left to push.
	Alone bool
	// Explicit is pushflow.Opts.Explicit: the push is the command itself.
	Explicit bool

	// The three questions: the push, the version tag, the pull request.
	Confirm     pushflow.ConfirmFunc
	TagForms    pushflow.TagForms
	PullRequest PullRequestForm
}

// ProposePush offers to push step.Branch, with (on a git-zf issue branch) how
// it would merge into its parent, (on the base branch) a version tag, and (on
// any other branch, with a forge) a pull request once it is pushed.
func ProposePush(ctx context.Context, client *git.Client, cfg *config.AppConfig, step PushStep) error {
	parent, includeMerge := mergeParent(ctx, client, step.Branch, cfg.Branch.Base)

	//nolint:wrapcheck // Propose words its own errors
	return pushflow.Propose(ctx, client, pushflow.Opts{
		Branch:              step.Branch,
		Skip:                step.Skip,
		AutoConfirm:         step.AutoConfirm,
		NonInteractive:      step.NonInteractive,
		IncludeMergePreview: includeMerge,
		Parent:              parent,
		PullRequest:         pullRequestOffer(client, cfg, step.Branch, step.PullRequest),
		Tag:                 pushflow.NewTagOffer(client, step.TagForms, step.Alone),
		Explicit:            step.Explicit,
	}, step.Confirm)
}

// mergeParent returns the parent integration branch for the merge-vs-parent
// preview (as a ref IsAncestor/MergeDryRun can use), and whether to show the
// preview at all. include is false when the current branch is not a git-zf
// issue branch, when no distinct parent/base resolves, or on any error — in
// those cases the push preview is shown alone.
func mergeParent(
	ctx context.Context,
	client *git.Client,
	currentBranch, cfgBase string) (string, bool) {
	parsed, err := branch.Parse(currentBranch)
	if err != nil {
		return "", false // not a git-zf issue branch
	}

	parentBranch, err := ResolveParentBranch(ctx, client, parsed.IssueID(), cfgBase)
	if err != nil || parentBranch == "" || parentBranch == currentBranch {
		return "", false
	}

	// Resolve to a ref the read-only preview primitives can read: the local head,
	// or <remote>/<parent> when the parent is remote-only.
	return client.LocalOrRemoteRef(parentBranch), true
}

// forgeOf builds the tracker and returns its pull request capability: nil
// without a tracker, without the capability, or when the tracker cannot be
// built (a warning: the commit and the push do not depend on it).
func forgeOf(cfg *config.AppConfig, errOut io.Writer) tracker.PullRequests {
	if cfg.IssueTracker.Type == "" {
		return nil
	}
	t, err := tracker.New(cfg.IssueTracker)
	if err != nil {
		fmt.Fprintf(errOut, "warning: init tracker: %v\n", err)

		return nil
	}

	return tracker.PullRequestsOf(t)
}

// pullRequestOffer is the push step's offer for branchName: nil without a
// tracker type, or when the branch is the base itself. The forge is built
// lazily by Open (a commit that never pushes never builds the tracker), which
// does nothing when it cannot be built. Open prefills from the branch chain
// and asks form, one yes/no question in production.
func pullRequestOffer(
	client *git.Client, cfg *config.AppConfig, branchName string, form PullRequestForm,
) *pushflow.PullRequestOffer {
	if cfg.IssueTracker.Type == "" {
		return nil
	}
	base := cfg.Branch.Base
	if base == "" {
		base, _ = client.DefaultBaseBranch()
	}
	if branchName == base {
		return nil
	}

	return &pushflow.PullRequestOffer{Open: func(ctx context.Context) error {
		forge := forgeOf(cfg, client.IO().Err)
		if forge == nil {
			return nil
		}
		draft := PullRequestDraftFor(ctx, client, cfg, branchName)

		return OpenPullRequest(ctx, client.IO().Out, forge, branchName, draft, form)
	}}
}
