// Package push holds `git zf push`: the push proposal of the current branch,
// run on its own.
package push

import (
	"errors"
	"fmt"
	"os"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/config"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type Push struct {
	appConfig *config.AppConfig
	// isTTY reports whether stdin is a terminal.
	isTTY func() bool
	// The three questions. Esc leaves the first two with nothing done; the
	// pull request is asked once the branch is pushed, Esc there declines it.
	confirm     pushflow.ConfirmFunc
	tagForms    pushflow.TagForms
	pullRequest issueflow.PullRequestForm
}

func New(appConfig *config.AppConfig) Push {
	return Push{
		appConfig:   appConfig,
		isTTY:       func() bool { return term.IsTerminal(int(os.Stdin.Fd())) },
		confirm:     pushflow.NewEscConfirm(),
		tagForms:    pushflow.NewEscTagForms(),
		pullRequest: issueflow.HuhPullRequestConfirm(),
	}
}

func (p Push) GetRootCmd() *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push the current branch: preview, confirm, version tag, pull request",
		Long: `Push the current branch, with what git zf commit offers after a commit.

It shows what the push would send and asks to confirm. On the base branch it
then offers the next versions: the picked tag is pushed with the branch, or
neither is. A base branch that is pushed already still gets that question, and
the tag is pushed alone. On an issue branch it says how the branch would merge
into its parent, and on any branch but the base it offers a pull request once
the branch is pushed, when the tracker is also the forge.

A branch with nothing to push is said to be up to date; git zf branch pr opens
its pull request.

Esc on the confirm or on the version tag leaves with nothing pushed and no tag
created. The pull request is asked once the branch is pushed: Esc there opens
no pull request and the push stays.

--yes pushes without a question: no confirm, no version tag, no pull request.
It is required when stdin is not a terminal.

The propose setting of the [push] section does not apply here: it is about
the question asked after another command.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return p.run(cmd, yes) },
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "push without a question: no confirm, no version tag, no pull request")

	return cmd
}

// run does its checks before anything is asked of the remote: a terminal or
// --yes, a branch, a commit on it.
func (p Push) run(cmd *cobra.Command, yes bool) error {
	if !yes && !p.isTTY() {
		return errors.New("no terminal to ask on: pass --yes to push without a confirm")
	}

	client, err := cmdutil.NewClientForCmd(cmd, p.appConfig)
	if err != nil {
		return fmt.Errorf("open repository: %w", err)
	}

	// Not CurrentBranch: with a tag of the branch's name it says heads/<name>.
	name, err := client.HeadBranch(cmd.Context())
	if err != nil {
		return fmt.Errorf("read the current branch: %w", err)
	}
	if name == "" {
		return errors.New("detached HEAD: check a branch out to push it")
	}

	// HeadBranch names an unborn branch, and the dry run would fail on it
	// with a message about a refspec.
	born, err := client.BranchExists(name)
	if err != nil {
		return fmt.Errorf("check branch %q: %w", name, err)
	}
	if !born {
		return fmt.Errorf("branch %q has no commit to push", name)
	}

	//nolint:wrapcheck // the step words its errors
	return issueflow.ProposePush(cmd.Context(), client, p.appConfig, issueflow.PushStep{
		Branch:         name,
		AutoConfirm:    yes,
		NonInteractive: yes,
		Alone:          true,
		Explicit:       true,
		Confirm:        p.confirm,
		TagForms:       p.tagForms,
		PullRequest:    p.pullRequest,
	})
}
