package branch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

// trackerCandidate is one branch-and-issue pair flagged by discovery for reaping.
type trackerCandidate struct {
	BranchName string
	IssueID    string
	Tracked    *branch.Row // nil → no record in progress (untracked, merged or closed); no status recorded after delete.
}

// trackerPruner is the git surface area prune-tracker depends on. It keeps
// tests off a real repo.
type trackerPruner interface {
	DefaultBaseBranch() (string, error)
	LocalBranchNames() ([]string, error)
	SafeDeleteBranch(name string) error
	ForceDeleteBranch(name string) error
}

// issueResolver is the tracker subset prune-tracker needs.
// Allows test fakes to stub IsIssueClosed without implementing the full tracker.Tracker.
type issueResolver interface {
	IsIssueClosed(ctx context.Context, issueID string) (bool, error)
}

// trackerPruneResult bundles the discovery output (and the warnings discovery emitted).
type trackerPruneResult struct {
	Candidates []trackerCandidate
	Warnings   []string
}

// runDiscoverTracker enumerates local branches, extracts issue IDs, asks the
// resolver which are closed, and produces a sorted candidate list. Warnings
// (tracker errors) are accumulated, not fatal.
//
// trackedByName may be nil; entries are looked up by branch name and copied into
// the candidate's Tracked field (nil → the caller gave no record for it).
//
// w is the user-facing writer for inline warnings (matches the rest of cmd/branch).
func runDiscoverTracker(
	ctx context.Context,
	w io.Writer,
	pr trackerPruner,
	tr issueResolver,
	trackedByName map[string]*branch.Row,
	base string,
) (trackerPruneResult, error) {
	locals, err := pr.LocalBranchNames()
	if err != nil {
		return trackerPruneResult{}, fmt.Errorf("list local branches: %w", err)
	}

	var result trackerPruneResult

	for _, name := range locals {
		if name == base {
			continue
		}

		id, ok := issueflow.ExtractIssueID(name)
		if !ok {
			continue
		}

		closed, err := tr.IsIssueClosed(ctx, id)
		if err != nil {
			switch {
			case errors.Is(err, tracker.ErrIssueNotFound):
				line := fmt.Sprintf("WARN: %s not found in tracker — skipping", id)
				result.Warnings = append(result.Warnings, line)
				fmt.Fprintln(w, line)
			default:
				line := fmt.Sprintf("WARN: %s lookup failed: %v — skipping", id, err)
				result.Warnings = append(result.Warnings, line)
				fmt.Fprintln(w, line)
			}

			continue
		}

		if !closed {
			continue
		}

		result.Candidates = append(result.Candidates, trackerCandidate{
			BranchName: name,
			IssueID:    id,
			Tracked:    trackedByName[name],
		})
	}

	sort.Slice(result.Candidates, func(i, j int) bool {
		return result.Candidates[i].BranchName < result.Candidates[j].BranchName
	})

	return result, nil
}

// updateStatusFn records the new status of a tracked branch. A function, so
// that runExecuteTracker is tested without a repository.
type updateStatusFn func(ctx context.Context, name, status string) error

// runExecuteTracker iterates candidates in input order, performs the per-branch
// ref action requested by decisions[name], and records the branch as closed
// when it is tracked and the ref action succeeded (or was skipped).
//
// Returns warnings accumulated during execution: a delete git refused or
// failed, safe or forced, keeps the branch and its record, and the next
// candidate is still handled. A returned error means a fatal failure (a record
// that could not be written).
//
// w receives inline warnings + the final summary line.
func runExecuteTracker(
	ctx context.Context,
	w io.Writer,
	pr trackerPruner,
	updateStatus updateStatusFn,
	candidates []trackerCandidate,
	decisions map[string]string,
) ([]string, error) {
	var (
		warnings                    []string
		nSafe, nForce, nSkip, nKept int
	)

	for _, c := range candidates {
		action := decisions[c.BranchName]
		record := true

		switch action {
		case "safe":
			if err := pr.SafeDeleteBranch(c.BranchName); err != nil {
				var line string
				if errors.Is(err, git.ErrBranchNotMerged) {
					line = fmt.Sprintf("WARN: kept %s — git refused safe-delete (branch not fully merged into HEAD or upstream)", c.BranchName)
				} else {
					line = fmt.Sprintf("WARN: kept %s — safe-delete failed: %v", c.BranchName, err)
				}

				warnings = append(warnings, line)
				fmt.Fprintln(w, line)
				nKept++
				record = false
			} else {
				nSafe++
			}
		case "force":
			if err := pr.ForceDeleteBranch(c.BranchName); err != nil {
				line := fmt.Sprintf("WARN: kept %s — force-delete failed: %v", c.BranchName, err)
				warnings = append(warnings, line)
				fmt.Fprintln(w, line)
				nKept++
				record = false
			} else {
				nForce++
			}
		case "skip":
			nSkip++
		default:
			return warnings, fmt.Errorf("internal: unknown action %q for %s", action, c.BranchName)
		}

		if !record || c.Tracked == nil {
			continue
		}

		if err := updateStatus(ctx, c.BranchName, branch.StatusClosed); err != nil {
			return warnings, fmt.Errorf("flip status for %s: %w", c.BranchName, err)
		}
	}

	fmt.Fprintf(w, "Tracker-pruned: %d safe, %d forced, %d skipped, %d kept (not deleted).\n",
		nSafe, nForce, nSkip, nKept)

	return warnings, nil
}

// pruneTrackerFlags mirrors the spec's flag list.
type pruneTrackerFlags struct {
	dryRun      bool
	base        string
	safeDelete  bool
	forceDelete bool
	skipDelete  bool
}

func (b Branch) pruneTrackerCmd() *cobra.Command {
	var flags pruneTrackerFlags

	cmd := &cobra.Command{
		Use:   "prune-tracker",
		Short: "Reap branches whose tracker issue is closed",
		Long: `Discover local branches whose issue ID (regex-extracted from the branch name)
is closed in the configured tracker, and offer per-branch reap actions
(safe-delete / force-delete / skip). Successful reaps record the branch as
closed. A review still open on a branch recorded as closed is closed with it.`,
	}

	f := cmd.Flags()
	f.BoolVar(&flags.dryRun, "dry-run", false, "show what would be done without prompting or mutating")
	f.StringVar(&flags.base, "base", "",
		"base branch name to exclude from candidate discovery (default: branch.base, else auto-detected)")
	f.BoolVar(&flags.safeDelete, "safe-delete", false, "non-interactive: apply `git branch -d` to every match")
	f.BoolVar(&flags.forceDelete, "force-delete", false, "non-interactive: apply `git branch -D` to every match")
	f.BoolVar(&flags.skipDelete, "skip-delete", false, "non-interactive: never touch refs; only record the status")

	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		nSet := 0
		for _, name := range []string{"safe-delete", "force-delete", "skip-delete"} {
			if cmd.Flags().Changed(name) {
				nSet++
			}
		}
		if nSet > 1 {
			return fmt.Errorf("--safe-delete, --force-delete, and --skip-delete are mutually exclusive")
		}

		return b.pruneTrackerRunE(cmd, flags)
	}

	return cmd
}

func (b Branch) pruneTrackerRunE(cmd *cobra.Command, flags pruneTrackerFlags) error {
	ctx := cmd.Context()

	c, err := cmdutil.NewClientForCmd(cmd, b.appConfig)
	if err != nil {
		return err
	}

	tr, err := tracker.New(b.appConfig.IssueTracker)
	if err != nil {
		return fmt.Errorf("build tracker: %w", err)
	}

	var prompter TrackerPrunePrompter = &huhTrackerPrunePrompter{}

	switch {
	case flags.safeDelete:
		prompter = newFixedActionPrompter("safe")
	case flags.forceDelete:
		prompter = newFixedActionPrompter("force")
	case flags.skipDelete:
		prompter = newFixedActionPrompter("skip")
	}

	return runPruneTracker(ctx, os.Stdout, c, c, tr, prompter, flags)
}

// runPruneTracker is the top-level orchestrator. Split out so E2E tests can
// invoke it with a fake pruner + fake tracker + scripted prompter.
func runPruneTracker(
	ctx context.Context,
	w io.Writer,
	client *git.Client,
	pr trackerPruner,
	tr issueResolver,
	prompter TrackerPrunePrompter,
	flags pruneTrackerFlags,
) error {
	base := flags.base
	if base == "" {
		var err error
		base, err = pr.DefaultBaseBranch()
		if err != nil {
			return fmt.Errorf("detect base branch: %w", err)
		}
	}

	// What other clones started or closed is on the remote's chains.
	if err := branch.Fetch(ctx, client); err != nil {
		fmt.Fprintf(client.IO().Err, "warning: fetch branch refs: %v\n", err)
	}

	// Only a record in progress is closed: a merged one stays merged, a
	// closed one gets no second op. Their leftover branch is deleted as an
	// untracked one is.
	rows, err := branch.ListRows(ctx, client, branch.StatusInProgress)
	if err != nil {
		return fmt.Errorf("list branches: %w", err)
	}

	trackedByName := make(map[string]*branch.Row, len(rows))
	for i := range rows {
		trackedByName[rows[i].BranchName] = &rows[i]
	}

	result, err := runDiscoverTracker(ctx, w, pr, tr, trackedByName, base)
	if err != nil {
		return err
	}

	if len(result.Candidates) == 0 {
		fmt.Fprintln(w, "Nothing to prune from tracker.")

		return nil
	}

	fmt.Fprintln(w, "Tracker-closed candidates:")
	for _, c := range result.Candidates {
		fmt.Fprintf(w, "  ~ %s (issue %s)\n", c.BranchName, c.IssueID)
	}

	if flags.dryRun {
		return nil
	}

	decisions, err := prompter.DecideReap(ctx, result.Candidates)
	if err != nil {
		return fmt.Errorf("decide reap: %w", err)
	}

	var (
		slugs []string
		ended []endedBranch
	)
	updateStatus := func(ctx context.Context, name, status string) error {
		slug := trackedByName[name].IssueSlug
		if !slices.Contains(slugs, slug) {
			slugs = append(slugs, slug)
		}

		if err := branch.SetStatus(ctx, client, slug, name, status); err != nil {
			return err //nolint:wrapcheck // runExecuteTracker names the branch
		}
		ended = append(ended, endedBranch{slug, name, reasonClosedOutside, ""})

		return nil
	}

	_, err = runExecuteTracker(ctx, w, pr, updateStatus, result.Candidates, decisions)

	// Whatever was recorded before an error is pushed too.
	for _, slug := range slugs {
		if pushErr := branch.Push(ctx, client, slug); pushErr != nil {
			fmt.Fprintf(client.IO().Err, "warning: push branch ref: %v\n", pushErr)
		}
	}

	closeReviews(ctx, client, ended)

	if err != nil {
		return err
	}

	return nil
}
