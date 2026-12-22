package issueflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/issue"
)

// trackForm is the StartPrompter of TestTrack: it answers the one form
// TrackPlain opens. Any other method panics on the nil interface: none is
// called.
type trackForm struct {
	StartPrompter

	issue *issue.Issue
}

func (p trackForm) PickIssueFromUser(context.Context, string, string, []string) (*issue.Issue, error) {
	return p.issue, nil
}

func TestTrack(t *testing.T) {
	t.Parallel()

	cfg := &config.AppConfig{CommitTypes: []config.CommitTypeOption{{Name: "feat"}}}

	t.Run("a git-zf name is recorded in progress", func(t *testing.T) {
		t.Parallel()
		const name = "X.2@feat@part-two"
		c, run := newChainRepo(t, "")
		run("branch", name)

		if err := Track(t.Context(), c, cfg, nil, name); err != nil {
			t.Fatalf("Track: %v", err)
		}
		if _, e, _ := branch.Find(t.Context(), c, name); e == nil || e.Status != branch.StatusInProgress {
			t.Errorf("entry = %+v", e)
		}
	})

	t.Run("a git-zf name already in progress is left alone", func(t *testing.T) {
		t.Parallel()
		const name = "X.2@feat@part-two"
		c, run := newChainRepo(t, "")
		run("branch", name)

		for range 2 {
			if err := Track(t.Context(), c, cfg, nil, name); err != nil {
				t.Fatalf("Track: %v", err)
			}
		}
		st, err := branch.Load(t.Context(), c, "X.2")
		if err != nil || len(st.Entries) != 1 || st.Entries[0].Status != branch.StatusInProgress {
			t.Errorf("state = %+v, err = %v", st, err)
		}
	})

	t.Run("a plain name without a prompter is ErrNotTrackable", func(t *testing.T) {
		t.Parallel()
		c, _ := newChainRepo(t, "")
		if err := Track(t.Context(), c, cfg, nil, "spike"); !errors.Is(err, ErrNotTrackable) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("a plain name a record binds needs no prompter", func(t *testing.T) {
		t.Parallel()
		for _, status := range []string{branch.StatusClosed, branch.StatusInProgress} {
			t.Run(status, func(t *testing.T) {
				t.Parallel()
				c, run := newChainRepo(t, "")
				run("branch", "spike")
				branchtest.SeedAs(t, c, "77", branch.Op{Branch: "spike", BranchType: "feat"}, status)

				if err := Track(t.Context(), c, cfg, nil, "spike"); err != nil {
					t.Fatalf("Track: %v", err)
				}
				st, e, err := branch.Find(t.Context(), c, "spike")
				if err != nil || e == nil || st.Slug != "77" || e.Status != branch.StatusInProgress {
					t.Errorf("state = %+v, entry = %+v, err = %v", st, e, err)
				}
			})
		}
	})

	t.Run("a review branch name is ErrNotTrackable, and the message offers no review form", func(t *testing.T) {
		t.Parallel()
		c, _ := newChainRepo(t, "")
		err := Track(t.Context(), c, cfg, nil, "42@review")
		if !errors.Is(err, ErrNotTrackable) {
			t.Fatalf("err = %v, want ErrNotTrackable", err)
		}
		if strings.Contains(err.Error(), "@review") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("a plain name with a prompter goes through TrackPlain", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, newBareOrigin(t))
		run("branch", "feat/login")
		typed := &issue.Issue{Type: "feat"}
		typed.ID, typed.Subject = "77", "login"

		if err := Track(t.Context(), c, cfg, trackForm{issue: typed}, "feat/login"); err != nil {
			t.Fatalf("Track: %v", err)
		}
		st, err := branch.Load(t.Context(), c, "77")
		if err != nil || len(st.Entries) != 1 || st.Entries[0].Status != branch.StatusInProgress {
			t.Errorf("state = %+v, err = %v", st, err)
		}
	})
}
