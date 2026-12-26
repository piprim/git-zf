package branch

import (
	"context"

	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tui"
)

var _ MergePrompter = (*scriptedMergePrompter)(nil)

// scriptedMergePrompter returns canned answers instead of opening huh forms.
type scriptedMergePrompter struct {
	// Source answers PickSource; the zero value answers the first offered.
	Source SourceBranch
	// Target answers PickTarget, TargetErr first when set; with neither it
	// answers the cursor it was given, as a user pressing enter does.
	Target    string
	TargetErr error
	// What the two pickers were given.
	SourcesOffered []SourceBranch
	SourceCursor   string
	TargetsOffered []string
	TargetCursor   string
	// OnConfirm runs when the merge asks its confirmation, before the answer.
	OnConfirm func(source, target string)

	Strategy     commit.MergeStrategy
	Confirm      bool
	Message      []byte
	DeleteSource bool

	RemoveWorktree bool

	PickSourceCalls     int
	PickTargetCalls     int
	PickStrategyCalls   int
	ConfirmDeleteCalls  int
	RemoveWorktreeCalls int
}

func (s *scriptedMergePrompter) PickSource(_ context.Context, sources []SourceBranch, cursor string) (SourceBranch, error) {
	s.PickSourceCalls++
	s.SourcesOffered, s.SourceCursor = sources, cursor
	if s.Source == (SourceBranch{}) {
		return sources[0], nil
	}

	return s.Source, nil
}

func (s *scriptedMergePrompter) PickTarget(_ context.Context, _ string, targets []string, cursor string) (string, error) {
	s.PickTargetCalls++
	s.TargetsOffered, s.TargetCursor = targets, cursor
	switch {
	case s.TargetErr != nil:
		return "", s.TargetErr
	case s.Target != "":
		return s.Target, nil
	}

	return cursor, nil
}

func (s *scriptedMergePrompter) PickStrategy(context.Context) (commit.MergeStrategy, error) {
	s.PickStrategyCalls++

	return s.Strategy, nil
}

func (s *scriptedMergePrompter) ConfirmMerge(_ context.Context, source, target string, _ commit.MergeStrategy) (bool, error) {
	if s.OnConfirm != nil {
		s.OnConfirm(source, target)
	}

	return s.Confirm, nil
}

func (s *scriptedMergePrompter) ComposeMessage(
	context.Context, *git.Client, map[string]any,
) ([]byte, tui.CommitOption, error) {
	return s.Message, tui.CommitOption{}, nil
}

func (s *scriptedMergePrompter) ConfirmDeleteBranch(context.Context, string) (bool, error) {
	s.ConfirmDeleteCalls++

	return s.DeleteSource, nil
}

func (s *scriptedMergePrompter) ConfirmRemoveWorktree(context.Context, string) (bool, error) {
	s.RemoveWorktreeCalls++

	return s.RemoveWorktree, nil
}
