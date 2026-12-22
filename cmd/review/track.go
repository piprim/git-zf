package review

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// TrackCmd returns the cobra command of `git zf review track`. The root
// registers two more of it, under `issue` and `branch`: one implementation,
// three names.
func TrackCmd(appConfig *config.AppConfig) *cobra.Command {
	return &cobra.Command{
		Use:   "track",
		Short: "Track the current branch with git-zf (for branches created with plain git checkout)",
		Long: `Register the current branch without creating a new branch: it is recorded
as in progress for its issue.

Use this when you checked out a branch with plain 'git checkout' instead of
'git zf issue start'.

A branch with a free name (feat/login) opens a form that asks its issue. When
the branch is on the remote it keeps its name and is recorded under it;
otherwise it is renamed <ID>@<type>@<slug>.

  git checkout -b X.2@feat@part-two origin/X.2@feat@part-two
  git zf review track
  git zf review request`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// track builds no tracker: the client alone.
			c, err := cmdutil.NewClientForCmd(cmd, appConfig)
			if err != nil {
				return err //nolint:wrapcheck // cmdutil words it
			}
			// No terminal, no form: a free-named branch no record binds is refused.
			var sp issueflow.StartPrompter
			if term.IsTerminal(int(os.Stdin.Fd())) {
				sp = issueflow.NewHuhStartPrompter()
			}

			return runTrack(cmd.Context(), c, appConfig, sp)
		},
	}
}

// runTrack tracks the current branch. sp answers the form a free-named branch
// that no record binds needs; nil (no terminal) refuses such a branch.
func runTrack(ctx context.Context, c *git.Client, cfg *config.AppConfig, sp issueflow.StartPrompter) error {
	currentBranch, err := c.CurrentBranch()
	if err != nil {
		return fmt.Errorf("get current branch: %w", err)
	}

	// go-git reports a detached HEAD as the branch name "HEAD".
	if currentBranch == "" || currentBranch == "HEAD" {
		return errors.New("checkout a branch before tracking it (HEAD is detached)")
	}

	err = issueflow.Track(ctx, c, cfg, sp, currentBranch)
	if errors.Is(err, issueflow.ErrNotTrackable) {
		return fmt.Errorf(
			"current branch %q does not match the git-zf naming convention\n"+
				"(expected <ID>@<type>@<slug>)",
			currentBranch)
	}

	return err //nolint:wrapcheck // issueflow words it; huh.ErrUserAborted must stay detectable
}
