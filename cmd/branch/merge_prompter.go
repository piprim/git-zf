package branch

import (
	"context"
	"fmt"

	"github.com/piprim/git-zf/cmd/mergeflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tui"
)

// SourceBranch is one pickable merge source. RemoteOnly marks a branch that
// exists on origin but not locally, so the picker can label it and runMerge
// knows to materialize it before merging.
type SourceBranch struct {
	Name       string
	RemoteOnly bool
}

// MergePrompter resolves every user-facing decision in the branch-merge flow.
// huhMergePrompter drives huh forms; merge_prompter_test.go provides a scripted
// implementation for the E2E tests.
type MergePrompter interface {
	mergeflow.Prompter // PickStrategy, ConfirmMerge, ComposeMessage
	// PickSource asks the branch to merge; the cursor starts on cursor, the
	// name of one of sources.
	PickSource(ctx context.Context, sources []SourceBranch, cursor string) (SourceBranch, error)
	// PickTarget asks the branch source is merged into; the cursor starts on
	// cursor, one of targets. huh.ErrUserAborted on esc.
	PickTarget(ctx context.Context, source string, targets []string, cursor string) (string, error)
	// ConfirmRemoveWorktree runs after a successful merge, only when the
	// source was checked out in a linked worktree.
	ConfirmRemoveWorktree(ctx context.Context, path string) (remove bool, err error)
	// ConfirmDeleteBranch runs after a successful merge, on the source branch.
	ConfirmDeleteBranch(ctx context.Context, source string) (del bool, err error)
}

var _ MergePrompter = (*huhMergePrompter)(nil)

// huhMergePrompter is the production MergePrompter: the shared merge forms
// plus the source picker.
type huhMergePrompter struct {
	mergeflow.HuhPrompter
}

func newHuhMergePrompter(c *git.Client, cfg *config.AppConfig) *huhMergePrompter {
	return &huhMergePrompter{mergeflow.HuhPrompter{Client: c, Cfg: cfg}}
}

func (*huhMergePrompter) PickSource(ctx context.Context, sources []SourceBranch, cursor string) (SourceBranch, error) {
	opts := make([]tui.MenuOption, len(sources))
	byName := make(map[string]SourceBranch, len(sources))
	for i, s := range sources {
		label := s.Name
		if s.RemoteOnly {
			label = s.Name + " (origin)"
		}
		opts[i] = tui.MenuOption{Label: label, Value: s.Name}
		byName[s.Name] = s
	}

	picked := cursor
	if err := tui.Form(tui.MenuSelect("Branch to merge:", opts, &picked)).RunWithContext(ctx); err != nil {
		return SourceBranch{}, fmt.Errorf("source picker: %w", err)
	}

	return byName[picked], nil
}

func (*huhMergePrompter) PickTarget(ctx context.Context, source string, targets []string, cursor string) (string, error) {
	return pickTargetForm(ctx, source, targets, cursor)
}

// pickTargetForm is the one target picker, of `branch merge` and of m on the
// current row of the branch table. It returns huh's error as it is.
func pickTargetForm(ctx context.Context, source string, targets []string, cursor string) (string, error) {
	opts := make([]tui.MenuOption, len(targets))
	for i, n := range targets {
		opts[i] = tui.MenuOption{Label: n, Value: n}
	}

	picked := cursor
	if err := tui.Form(tui.MenuSelect("Merge "+source+" into", opts, &picked)).RunWithContext(ctx); err != nil {
		return "", err //nolint:wrapcheck // huh.ErrUserAborted must stay detectable
	}

	return picked, nil
}
