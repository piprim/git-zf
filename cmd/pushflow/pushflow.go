// Package pushflow implements the shared "offer to push a branch after the
// action" step used by issue close, commit, and the review lifecycle commands.
package pushflow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
)

// Pusher is the slice of *git.Client the proposal step needs.
type Pusher interface {
	Remote() (string, error)
	PushDryRun(ctx context.Context, branch string) (git.PushOutcome, bool, error)
	PushBranch(ctx context.Context, branch string) error
	IsAncestor(ctx context.Context, child, ancestor string) (bool, error)
	MergeDryRun(ctx context.Context, branchName, baseBranch string) ([]string, error)
	IO() *pkg.IO
}

// Compile-time check that the production client satisfies the role.
var _ Pusher = (*git.Client)(nil)

// ConfirmFunc asks the operator to confirm the push. Production uses a huh
// form (NewHuhConfirm); tests inject a stub.
type ConfirmFunc func(ctx context.Context, summary string) (bool, error)

// Opts configures one Propose call.
type Opts struct {
	// Branch is the branch to push, by its bare name: read the current one with
	// HeadBranch, CurrentBranch says heads/<name> when a tag has that name.
	Branch         string
	Skip           bool // --no-push, or config push.propose=false without --push
	AutoConfirm    bool // --push: push without prompting
	NonInteractive bool // -y / no TTY: skip unless AutoConfirm

	// Merge-vs-parent preview (commit). When IncludeMergePreview is true and
	// Parent is a non-empty branch/ref distinct from Branch, Propose prints how
	// Branch would merge into Parent (fast-forward / merge commit / conflicts /
	// already merged) alongside the push preview.
	IncludeMergePreview bool
	Parent              string

	// PullRequest, when set, is offered after a successful push.
	PullRequest *PullRequestOffer

	// Tag, when set, is offered before the push of the base branch. nil opens
	// no form.
	Tag *TagOffer

	// Explicit says the push is the command itself (git zf push), not a step
	// after another action: what Propose otherwise skips without a word (no
	// remote, a dry run that fails or cannot be read, nothing to push, no one
	// to confirm) is then an error, or a line for a branch that is up to date.
	Explicit bool
}

// PullRequestOffer, set on Opts, offers a pull request once the branch is
// pushed: Open looks the branch up on the forge, asks, and opens one. It is
// not run non-interactively. Its error is a warning: the push already
// happened.
type PullRequestOffer struct {
	Open func(ctx context.Context) error
}

// Propose runs the preview → confirm → push step. It returns nil on every skip
// path (gated off, no remote, nothing to push, unreachable remote, declined).
// With Opts.Explicit only "gated off" and "declined" are still silent.
// A confirmed push that fails returns the wrapped git error; the caller's
// already-completed action is not rolled back.
func Propose(ctx context.Context, c Pusher, opts Opts, confirm ConfirmFunc) error {
	if opts.Skip || opts.Branch == "" {
		return nil
	}

	remote, err := remoteFor(c, &opts)
	if err != nil || remote == "" {
		return err
	}

	stop := c.IO().Spin("Checking what a push of " + opts.Branch + " would send")
	outcome, ok, err := c.PushDryRun(ctx, opts.Branch)
	stop()
	if err != nil {
		if opts.Explicit {
			// Not "the remote did not answer": git does not say which failure it was.
			return fmt.Errorf("check the push: %w", err)
		}

		return nil // unreachable remote → skip silently
	}
	if !ok {
		return nothingToPush(ctx, c, &opts, remote, outcome.Kind == git.PushUpToDate)
	}

	fmt.Fprintf(c.IO().Out, "Push %q to %s — %s\n", opts.Branch, remote, outcome.Summary)

	if opts.IncludeMergePreview && opts.Parent != "" && opts.Parent != opts.Branch {
		if line := mergePreviewLine(ctx, c, opts.Branch, opts.Parent); line != "" {
			fmt.Fprintln(c.IO().Out, line)
		}
	}

	if opts.NonInteractive && !opts.AutoConfirm {
		return nil
	}

	proceed := opts.AutoConfirm
	if !proceed {
		proceed, err = confirm(ctx, fmt.Sprintf("Push %q to %s?", opts.Branch, remote))
		if err != nil {
			return fmt.Errorf("push confirm: %w", err)
		}
	}
	if !proceed {
		return nil
	}

	tag := ""
	if !opts.AutoConfirm && outcome.Kind != git.PushRejected {
		if tag, err = opts.Tag.ask(ctx, c, opts.Branch, remote); err != nil {
			return err
		}
	}

	what := strconv.Quote(opts.Branch)
	push := func() error { return c.PushBranch(ctx, opts.Branch) }
	if tag != "" {
		what += " and tag " + tag
		push = func() error { return opts.Tag.push(ctx, opts.Branch, tag, false) }
	}
	if err := pushAndSay(c, what, remote, push); err != nil {
		return err
	}

	if opts.PullRequest != nil && opts.PullRequest.Open != nil && !opts.NonInteractive {
		if err := opts.PullRequest.Open(ctx); err != nil {
			fmt.Fprintf(c.IO().Err, "warning: pull request: %v\n", err)
		}
	}

	return nil
}

// remoteFor returns the remote to push to, "" when the proposal ends here
// without a word. An explicit push never does: no one to confirm, a remote
// that cannot be chosen and no remote at all are its errors.
func remoteFor(c Pusher, opts *Opts) (string, error) {
	if opts.Explicit && opts.NonInteractive && !opts.AutoConfirm {
		return "", errors.New("nothing is pushed without a confirm")
	}

	remote, err := c.Remote()
	switch {
	case !opts.Explicit:
		if err != nil {
			return "", nil //nolint:nilerr // after another action a push that cannot be offered is skipped
		}

		return remote, nil
	case err != nil:
		return "", err //nolint:wrapcheck // it names the setting to change, as it is
	case remote == "":
		return "", errors.New("no remote to push to")
	default:
		return remote, nil
	}
}

// nothingToPush ends a proposal whose dry run previews no push: the branch is
// up to date, or the dry run could not be read.
func nothingToPush(ctx context.Context, c Pusher, opts *Opts, remote string, upToDate bool) error {
	switch {
	case upToDate && opts.Explicit:
		// Before the tag question: its list then opens with its reason on screen.
		fmt.Fprintf(c.IO().Out, "%q is up to date with %s.\n", opts.Branch, remote)

		return proposeTagAlone(ctx, c, opts, remote)
	case upToDate:
		return proposeTagAlone(ctx, c, opts, remote)
	case opts.Explicit:
		return fmt.Errorf("could not read what a push of %q would send", opts.Branch)
	default:
		return nil
	}
}

// proposeTagAlone offers a tag when the branch has nothing left to push: the
// forge merged a pull request and the remote has the merge already. There is
// no push to confirm, so the tag question is the only one.
func proposeTagAlone(ctx context.Context, c Pusher, opts *Opts, remote string) error {
	if opts.Tag == nil || !opts.Tag.Alone || opts.AutoConfirm || opts.NonInteractive {
		return nil
	}

	tag, err := opts.Tag.ask(ctx, c, opts.Branch, remote)
	if err != nil || tag == "" {
		return err
	}

	return pushAndSay(c, "tag "+tag, remote, func() error { return opts.Tag.push(ctx, opts.Branch, tag, true) })
}

// pushAndSay runs push under a spinner and says that what was pushed.
func pushAndSay(c Pusher, what, remote string, push func() error) error {
	stop := c.IO().Spin("Pushing " + what + " to " + remote)
	err := push()
	stop()
	if err != nil {
		return fmt.Errorf("push %s: %w", what, err)
	}
	fmt.Fprintf(c.IO().Out, "Pushed %s to %s.\n", what, remote)

	return nil
}

// mergePreviewLine describes how current would merge into parent, using the same
// read-only primitives as the close flow (IsAncestor + MergeDryRun via
// git merge-tree). Returns "" when the relationship cannot be determined (e.g.
// MergeDryRun errors), so the caller simply omits the line.
func mergePreviewLine(ctx context.Context, c Pusher, current, parent string) string {
	if merged, err := c.IsAncestor(ctx, current, parent); err == nil && merged {
		return fmt.Sprintf("Already merged into %s", parent)
	}
	if ff, err := c.IsAncestor(ctx, parent, current); err == nil && ff {
		return fmt.Sprintf("Fast-forwards into %s", parent)
	}
	conflicts, err := c.MergeDryRun(ctx, current, parent)
	if err != nil {
		return ""
	}
	if len(conflicts) > 0 {
		return fmt.Sprintf("⚠ Conflicts with %s: %s", parent, strings.Join(conflicts, ", "))
	}
	return fmt.Sprintf("Merges into %s with a merge commit (no conflicts)", parent)
}

// ResolveFlags combines the --push/--no-push flags with the config setting
// ([push] propose) into the (skip, autoConfirm) decision. The two flags are
// mutually exclusive, and --push pushes even when the setting is off: the
// setting turns off the question, not the flag.
func ResolveFlags(push, noPush, propose bool) (skip, autoConfirm bool, err error) {
	if push && noPush {
		return false, false, errors.New("--push and --no-push are mutually exclusive")
	}
	if noPush || (!propose && !push) {
		return true, false, nil
	}

	return false, push, nil
}
