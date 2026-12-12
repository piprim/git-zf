package branch

import (
	"context"

	"github.com/piprim/git-zf/cmd/issueflow"
)

// scriptedPullRequestForm answers the form with Open, after an optional edit
// of the draft, and keeps what it was shown.
type scriptedPullRequestForm struct {
	Open  bool
	Edit  func(*issueflow.PullRequestDraft)
	Err   error
	Calls int
	Seen  issueflow.PullRequestDraft
	Name  string
}

func (s *scriptedPullRequestForm) form() issueflow.PullRequestForm {
	return func(_ context.Context, branchName string, draft *issueflow.PullRequestDraft) (bool, error) {
		s.Calls++
		s.Name, s.Seen = branchName, *draft
		if s.Err != nil {
			return false, s.Err
		}
		if s.Edit != nil {
			s.Edit(draft)
		}

		return s.Open, nil
	}
}
