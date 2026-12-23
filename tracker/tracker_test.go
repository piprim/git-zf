package tracker_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/tracker"
)

type stubTracker struct{}

func (s *stubTracker) ListIssues(_ context.Context) ([]tracker.Issue, error)  { return nil, nil }
func (s *stubTracker) ListStatuses(_ context.Context) ([]string, error)       { return nil, nil }
func (s *stubTracker) UpdateIssueStatus(_ context.Context, _, _ string) error { return nil }
func (s *stubTracker) AddComment(_ context.Context, _, _ string) (tracker.Comment, error) {
	return tracker.Comment{}, nil
}
func (s *stubTracker) GetIssue(_ context.Context, _ string) (tracker.Issue, error) {
	return tracker.Issue{}, nil
}
func (s *stubTracker) UpdateIssue(_ context.Context, _, _, _ string) error     { return nil }
func (s *stubTracker) SetLabels(_ context.Context, _ string, _ []string) error { return nil }
func (s *stubTracker) ListLabels(_ context.Context) ([]string, error)          { return nil, nil }
func (s *stubTracker) ListComments(_ context.Context, _ string) ([]tracker.Comment, error) {
	return nil, nil
}
func (s *stubTracker) IsIssueClosed(_ context.Context, _ string) (bool, error) { return false, nil }
func (s *stubTracker) AssignToMe(_ context.Context, _ string) error            { return nil }
func (s *stubTracker) CurrentUser(_ context.Context) (string, error)           { return "", nil }

func TestIssueClean(t *testing.T) {
	got := tracker.Issue{
		ID: "7", Subject: "Fix\x1b[31m\nlogin", Description: "a\r\n\tb", Status: "open\x07", Project: "o/r",
	}.Clean()

	t.Run("the subject is one line without escapes", func(t *testing.T) {
		if got.Subject != "Fix[31m login" {
			t.Errorf("Subject = %q", got.Subject)
		}
	})
	t.Run("the description keeps newlines and tabs", func(t *testing.T) {
		if got.Description != "a\n\tb" {
			t.Errorf("Description = %q", got.Description)
		}
	})
	t.Run("the status loses its control character", func(t *testing.T) {
		if got.Status != "open" {
			t.Errorf("Status = %q", got.Status)
		}
	})
	t.Run("the other fields are untouched", func(t *testing.T) {
		if got.ID != "7" || got.Project != "o/r" {
			t.Errorf("got %+v", got)
		}
	})
}

func TestNew(t *testing.T) {
	// Register is init-time only and not synchronised, so this test stays
	// sequential: the first subtest registers, the second reads.
	t.Run("registered type returns a non-nil tracker", func(t *testing.T) {

		const key = "stub-test-register"
		tracker.Register(key, func(_ config.IssueTrackerConfig) (tracker.Tracker, error) {
			return &stubTracker{}, nil
		})

		tr, err := tracker.New(config.IssueTrackerConfig{Type: key})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if tr == nil {
			t.Error("New returned nil tracker")
		}
	})

	t.Run("unknown type returns error mentioning the type name", func(t *testing.T) {
		_, err := tracker.New(config.IssueTrackerConfig{Type: "no-such-adapter-xyz"})
		if err == nil {
			t.Fatal("expected error for unknown type, got nil")
		}
		if !strings.Contains(err.Error(), "no-such-adapter-xyz") {
			t.Errorf("error should mention the unknown type, got: %v", err)
		}
	})
}

func (s *stubTracker) CreateIssue(_ context.Context, _, _ string) (tracker.Issue, error) {
	return tracker.Issue{}, nil
}
func (s *stubTracker) SetIssueOpen(_ context.Context, _ string, _ bool) error { return nil }

func TestIssueClean_Labels(t *testing.T) {
	t.Parallel()

	t.Run("labels lose their control characters", func(t *testing.T) {
		t.Parallel()

		got := tracker.Issue{Labels: []string{"a\tb", "ok"}}.Clean().Labels
		if !slices.Equal(got, []string{"a b", "ok"}) {
			t.Errorf("Labels = %q", got)
		}
	})
}

func TestCommentClean(t *testing.T) {
	t.Parallel()

	t.Run("author and ID are one line, the body keeps newlines", func(t *testing.T) {
		t.Parallel()

		got := tracker.Comment{ID: "7\x07", Author: "bob\n", Body: "a\nb\x1b[0m"}.Clean()
		if got.ID != "7" || got.Author != "bob " || got.Body != "a\nb[0m" {
			t.Errorf("Clean = %+v", got)
		}
	})
}

type singleLabelTracker struct {
	tracker.Tracker
	single bool
}

func (s singleLabelTracker) SingleLabel() bool { return s.single }

func TestSingleLabel(t *testing.T) {
	t.Parallel()

	t.Run("a tracker without the method is not single-label", func(t *testing.T) {
		t.Parallel()

		if tracker.SingleLabel(nil) || tracker.SingleLabel(struct{ tracker.Tracker }{}) {
			t.Error("want false")
		}
	})
	t.Run("a tracker with the method answers for itself", func(t *testing.T) {
		t.Parallel()

		if !tracker.SingleLabel(singleLabelTracker{single: true}) || tracker.SingleLabel(singleLabelTracker{single: false}) {
			t.Error("want the method's answer")
		}
	})
}

// prTracker is a stub with the pull request capability.
type prTracker struct{ *stubTracker }

func (prTracker) FindPullRequest(_ context.Context, _ string) (tracker.PullRequest, error) {
	return tracker.PullRequest{}, tracker.ErrNoPullRequest
}

func (prTracker) CreatePullRequest(_ context.Context, _, _, _, _ string) (tracker.PullRequest, error) {
	return tracker.PullRequest{}, nil
}

func (prTracker) MergePullRequest(_ context.Context, _ string, _ tracker.MergeMethod, _ string) error {
	return nil
}

func TestPullRequestsOf(t *testing.T) {
	t.Parallel()

	t.Run("nil and a tracker without the methods have no capability", func(t *testing.T) {
		t.Parallel()

		if tracker.PullRequestsOf(nil) != nil || tracker.PullRequestsOf(&stubTracker{}) != nil {
			t.Error("want nil")
		}
	})
	t.Run("a wrapped tracker hides the methods", func(t *testing.T) {
		t.Parallel()

		if tracker.PullRequestsOf(struct{ tracker.Tracker }{prTracker{}}) != nil {
			t.Error("want nil")
		}
	})
	t.Run("a tracker with the methods is returned", func(t *testing.T) {
		t.Parallel()

		if tracker.PullRequestsOf(prTracker{}) == nil {
			t.Error("want the capability")
		}
	})
}

func TestPullRequestClean(t *testing.T) {
	t.Parallel()

	got := tracker.PullRequest{Number: "7\n", URL: "https://x/pull/7\x1b[31m", Head: "feat\x07", Base: "main\r"}.Clean()

	for _, c := range []struct{ field, got, want string }{
		{"Number", got.Number, "7"},
		{"URL", got.URL, "https://x/pull/7[31m"},
		{"Head", got.Head, "feat"},
		{"Base", got.Base, "main"},
	} {
		t.Run(c.field+" is one line without control characters", func(t *testing.T) {
			t.Parallel()

			if c.got != c.want {
				t.Errorf("%s = %q, want %q", c.field, c.got, c.want)
			}
		})
	}
}

func TestIssueClean_AuthorAndAssignees(t *testing.T) {
	t.Parallel()

	in := tracker.Issue{Author: "al\x1bice", Assignees: []string{"b\x1bob"}}
	out := in.Clean()

	t.Run("control characters are dropped", func(t *testing.T) {
		t.Parallel()

		if out.Author != "alice" || !slices.Equal(out.Assignees, []string{"bob"}) {
			t.Errorf("Author = %q, Assignees = %q", out.Author, out.Assignees)
		}
	})
	t.Run("the input's slice is not written to", func(t *testing.T) {
		t.Parallel()

		if in.Assignees[0] != "b\x1bob" {
			t.Errorf("input Assignees = %q", in.Assignees)
		}
	})
}
