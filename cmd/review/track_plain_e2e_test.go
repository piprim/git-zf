package review

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/issue"
	reviewpkg "github.com/piprim/git-zf/review"
)

// trackForm is the StartPrompter of the track tests: it answers the one form
// TrackPlain opens. Any other method panics on the nil interface: none is
// called.
type trackForm struct {
	issueflow.StartPrompter

	issue *issue.Issue
}

func (p trackForm) PickIssueFromUser(context.Context, string, string, []string) (*issue.Issue, error) {
	return p.issue, nil
}

// A branch pushed with plain git under a free name: tracked under that name,
// then reviewed as any other.
func TestReviewTrack_PlainBranch(t *testing.T) {
	const name = "feat/login"

	rig := newReviewE2ERigWithOrigin(t)
	ctx := t.Context()
	mustRunGit(t, rig.dir, "checkout", "-q", "-b", name)
	mustRunGit(t, rig.dir, "commit", "-q", "--allow-empty", "-m", "feat: login")
	mustRunGit(t, rig.dir, "push", "-q", "origin", name)

	t.Run("without a terminal it is refused as before", func(t *testing.T) {
		err := runTrack(ctx, rig.client, rig.cfg, nil)
		_, e, _ := branch.Find(ctx, rig.client, name)
		if err == nil || !strings.Contains(err.Error(), "does not match the git-zf naming convention") || e != nil {
			t.Fatalf("err = %v, entry = %+v", err, e)
		}
	})
	t.Run("on the remote it is tracked under its own name", func(t *testing.T) {
		typed := &issue.Issue{Type: "feat"}
		typed.ID, typed.Subject = "L1", "login"
		if err := runTrack(ctx, rig.client, rig.cfg, trackForm{issue: typed}); err != nil {
			t.Fatalf("runTrack: %v", err)
		}
		st, e, _ := branch.Find(ctx, rig.client, name)
		if e == nil || st.Slug != "L1" || e.Status != branch.StatusInProgress {
			t.Fatalf("state = %+v, entry = %+v", st, e)
		}
	})
	t.Run("the pickers preselect its issue", func(t *testing.T) {
		if got := currentIssueSlug(ctx, rig.client); got != "L1" {
			t.Errorf("currentIssueSlug = %q, want L1", got)
		}
	})
	t.Run("a request records the plain branch", func(t *testing.T) {
		if err := runReviewRequest(ctx, rig.deps(), "L1", name); err != nil {
			t.Fatalf("runReviewRequest: %v", err)
		}
		st, err := reviewpkg.Load(ctx, rig.client, "L1")
		if err != nil || st == nil || st.Status != reviewpkg.StatusInReview || st.Branch != name {
			t.Fatalf("state = %+v, %v", st, err)
		}
	})
	t.Run("the approval covers its tip", func(t *testing.T) {
		d, err := recordReviewDecision(ctx, rig.deps(), "L1", reviewpkg.StatusApproved, "")
		if err != nil {
			t.Fatalf("recordReviewDecision: %v", err)
		}
		tip, _ := rig.client.ResolveRef("refs/heads/" + name)
		st, _ := reviewpkg.Load(ctx, rig.client, "L1")
		if d.featureBranch != name || st == nil || len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != tip.String() {
			t.Errorf("decision = %+v, state = %+v, tip = %s", d, st, tip)
		}
	})
}

// A detached HEAD reads as the branch "HEAD": it is refused before any form.
func TestReviewTrack_DetachedHead(t *testing.T) {
	rig := newReviewE2ERigWithOrigin(t)
	ctx := t.Context()
	mustRunGit(t, rig.dir, "checkout", "-q", "--detach")
	typed := &issue.Issue{Type: "feat"}
	typed.ID, typed.Subject = "L1", "login"

	for name, sp := range map[string]issueflow.StartPrompter{"with a terminal": trackForm{issue: typed}, "without a terminal": nil} {
		t.Run(name, func(t *testing.T) {
			err := runTrack(ctx, rig.client, rig.cfg, sp)
			_, e, _ := branch.Find(ctx, rig.client, "HEAD")
			if err == nil || !strings.Contains(err.Error(), "HEAD is detached") || e != nil {
				t.Errorf("err = %v, entry = %+v", err, e)
			}
		})
	}
}

// `review track` run as a command: it opens its own client (no tracker) and
// tracks the branch checked out. Not parallel: the command opens the
// repository of the working directory.
func TestReviewCmd_Track(t *testing.T) {
	t.Run("a git-zf branch checked out with plain git is recorded in progress", func(t *testing.T) {
		const name = "X.2@feat@part-two"
		rig := newReviewE2ERig(t)
		gitIn(t, rig.dir, "checkout", "-q", "-b", name)

		if err := runReviewCmd(t, rig.dir, rig.cfg, "track"); err != nil {
			t.Fatalf("track: %v", err)
		}
		if _, e, _ := branch.Find(t.Context(), rig.client, name); e == nil || e.Status != branch.StatusInProgress {
			t.Errorf("entry = %+v", e)
		}
	})

	t.Run("it builds no tracker: a tracker that cannot be built is not even warned about", func(t *testing.T) {
		rig := newReviewE2ERig(t)
		gitIn(t, rig.dir, "checkout", "-q", "77@feat@my-feature")
		cfg := *rig.cfg
		cfg.IssueTracker.Type = "nosuch"
		t.Chdir(rig.dir)
		var stderr bytes.Buffer
		root := New(&cfg).GetRootCmd()
		root.SilenceUsage, root.SilenceErrors = true, true
		root.SetIn(strings.NewReader(""))
		root.SetOut(io.Discard)
		root.SetErr(&stderr)
		root.SetArgs([]string{"track"})

		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("track: %v", err)
		}
		if strings.Contains(stderr.String(), "init tracker") {
			t.Errorf("stderr = %q", stderr.String())
		}
	})

	t.Run("without a terminal a closed free-named branch is reopened", func(t *testing.T) {
		rig := newReviewE2ERig(t)
		gitIn(t, rig.dir, "checkout", "-q", "-b", "spike")
		branchtest.SeedAs(t, rig.client, "L1", branch.Op{Branch: "spike", BranchType: "feat"}, branch.StatusClosed)

		if err := runReviewCmd(t, rig.dir, rig.cfg, "track"); err != nil {
			t.Fatalf("track: %v", err)
		}
		st, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if e == nil || st.Slug != "L1" || e.Status != branch.StatusInProgress {
			t.Errorf("state = %+v, entry = %+v", st, e)
		}
	})

	t.Run("without a terminal a free-named branch is refused by name", func(t *testing.T) {
		rig := newReviewE2ERig(t)
		gitIn(t, rig.dir, "checkout", "-q", "-b", "spike")

		err := runReviewCmd(t, rig.dir, rig.cfg, "track")
		if err == nil || !strings.Contains(err.Error(), `current branch "spike" does not match the git-zf naming convention`) {
			t.Errorf("err = %v", err)
		}
	})
}
