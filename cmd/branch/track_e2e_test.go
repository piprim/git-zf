package branch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
)

// scriptedTrackPrompter is the issueflow.StartPrompter of the track tests:
// only PickIssueFromUser matters.
type scriptedTrackPrompter struct {
	Issue          *issue.Issue
	Err            error
	Opened         bool
	OfferedSubject string
	OfferedID      string
}

func (p *scriptedTrackPrompter) PickIssueFromUser(_ context.Context, id, subject string, _ []string) (*issue.Issue, error) {
	p.Opened, p.OfferedSubject, p.OfferedID = true, subject, id

	return p.Issue, p.Err
}

func (*scriptedTrackPrompter) PickIssueFromTracker(context.Context, []tracker.Issue, []string) (*issue.Issue, error) {
	return nil, nil
}
func (*scriptedTrackPrompter) PickUseWorktree(context.Context) (bool, error) { return false, nil }
func (*scriptedTrackPrompter) PickBaseBranch(context.Context, string, []string) (string, error) {
	return "", nil
}
func (*scriptedTrackPrompter) ConfirmCreateBranch(context.Context, string) (issueflow.ConfirmAnswer, error) {
	return issueflow.ConfirmNo, nil
}
func (*scriptedTrackPrompter) ConfirmCreateWorktree(context.Context, string) (issueflow.ConfirmAnswer, error) {
	return issueflow.ConfirmNo, nil
}
func (*scriptedTrackPrompter) EditBranchSlug(context.Context, string, string, string) (string, bool, error) {
	return "", false, nil
}
func (*scriptedTrackPrompter) PickTrackerStatus(context.Context, string, string, []string) (string, error) {
	return "", nil
}
func (*scriptedTrackPrompter) ResolveBranchConflict(context.Context, *git.Client, *branch.Branch) (*branch.Branch, error) {
	return nil, nil
}

var _ issueflow.StartPrompter = (*scriptedTrackPrompter)(nil)

func trackCfg() *config.AppConfig {
	cfg := &config.AppConfig{}
	cfg.CommitTypes = []config.CommitTypeOption{{Name: "feat"}, {Name: "fix"}}

	return cfg
}

func TestTrackPlain(t *testing.T) {
	typed := &issue.Issue{Type: "feat"}
	typed.ID, typed.Subject = "X7", "spike"

	t.Run("renames with a typed ID and records the branch", func(t *testing.T) {
		rig := newTableRig(t)
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: typed}, "spike"); err != nil {
			t.Fatalf("trackPlain: %v", err)
		}
		_, e, _ := branch.Find(t.Context(), rig.client, "X7@feat@spike")
		if !rig.hasBranch(t, "X7@feat@spike") || rig.hasBranch(t, "spike") || e == nil || e.Status != branch.StatusInProgress {
			t.Errorf("new = %v, old = %v, entry = %+v", rig.hasBranch(t, "X7@feat@spike"), rig.hasBranch(t, "spike"), e)
		}
		if st, _, _ := branch.Find(t.Context(), rig.client, "X7@feat@spike"); st.Slug != "X7" {
			t.Errorf("slug = %q", st.Slug)
		}
	})
	t.Run("prefills the subject from the name", func(t *testing.T) {
		rig := newTableRig(t)
		rig.createGitBranch(t, "spike-log-colors")
		p := &scriptedTrackPrompter{Err: huh.ErrUserAborted}
		_ = issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike-log-colors")
		if p.OfferedSubject != "spike log colors" {
			t.Errorf("offered subject = %q", p.OfferedSubject)
		}
	})
	t.Run("an empty ID mints a repo issue linked to the branch", func(t *testing.T) {
		rig := newTableRig(t)
		minted := &issue.Issue{Type: "feat"}
		minted.Subject = "Spike it"
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: minted}, "spike"); err != nil {
			t.Fatalf("trackPlain: %v", err)
		}
		recs, _, err := issue.List(t.Context(), rig.client)
		if err != nil || len(recs) != 1 || recs[0].Title != "Spike it" {
			t.Fatalf("records = %+v, %v", recs, err)
		}
		rows, _ := branch.ListRows(t.Context(), rig.client, branch.StatusInProgress)
		var row *branch.Row
		for i := range rows {
			if strings.HasPrefix(rows[i].BranchName, recs[0].DisplayID()+"@feat@") {
				row = &rows[i]
			}
		}
		if row == nil || row.IssueID != recs[0].ID || !rig.hasBranch(t, row.BranchName) {
			t.Errorf("row = %+v, record = %s", row, recs[0].ID)
		}
	})
	t.Run("a branch on the remote is tracked under its own name", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "push", "-q", "origin", "spike")
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: typed}, "spike")
		if err != nil {
			t.Fatalf("TrackPlain: %v", err)
		}
		st, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if !rig.hasBranch(t, "spike") || rig.hasBranch(t, "X7@feat@spike") ||
			e == nil || st.Slug != "X7" || e.Status != branch.StatusInProgress || e.Type != "feat" {
			t.Errorf("spike = %v, renamed = %v, state = %+v, entry = %+v",
				rig.hasBranch(t, "spike"), rig.hasBranch(t, "X7@feat@spike"), st, e)
		}
		if out := rig.stdout.String(); !strings.Contains(out, "tracked under its own name") {
			t.Errorf("stdout = %q", out)
		}
	})
	t.Run("a local branch is not on the remote because a longer name there ends with it", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "branch", "feat/spike", "spike")
		gitIn(t, rig.dir, "push", "-q", "origin", "feat/spike")
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: typed}, "spike"); err != nil {
			t.Fatalf("TrackPlain: %v", err)
		}
		if rig.hasBranch(t, "spike") || !rig.hasBranch(t, "X7@feat@spike") {
			t.Errorf("spike = %v, renamed = %v", rig.hasBranch(t, "spike"), rig.hasBranch(t, "X7@feat@spike"))
		}
	})
	t.Run("a remote that does not answer, a branch it had at the last fetch: tracked under its own name", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "push", "-q", "origin", "spike")
		gitIn(t, rig.dir, "remote", "set-url", "origin", t.TempDir()+"/gone.git")
		p := &scriptedTrackPrompter{Issue: typed}
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike"); err != nil {
			t.Fatalf("TrackPlain: %v", err)
		}
		st, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if !rig.hasBranch(t, "spike") || rig.hasBranch(t, "X7@feat@spike") || e == nil || st.Slug != "X7" {
			t.Errorf("spike = %v, renamed = %v, entry = %+v", rig.hasBranch(t, "spike"), rig.hasBranch(t, "X7@feat@spike"), e)
		}
	})
	t.Run("a remote that does not answer, a branch never seen on it: nothing is asked, renamed or recorded", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "remote", "set-url", "origin", t.TempDir()+"/gone.git")
		p := &scriptedTrackPrompter{Issue: typed}
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike")
		_, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if err == nil || !strings.Contains(err.Error(), "nothing was changed") ||
			p.Opened || !rig.hasBranch(t, "spike") || rig.hasBranch(t, "X7@feat@spike") || e != nil {
			t.Errorf("err = %v, opened = %v, spike = %v, entry = %+v", err, p.Opened, rig.hasBranch(t, "spike"), e)
		}
	})
	t.Run("a detached HEAD is not a branch: nothing is asked or recorded", func(t *testing.T) {
		// The worst case: the remote does not answer and refs/remotes/origin/HEAD exists.
		rig := newTableRig(t)
		gitIn(t, rig.dir, "push", "-q", "origin", "spike")
		gitIn(t, rig.dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/spike")
		gitIn(t, rig.dir, "remote", "set-url", "origin", t.TempDir()+"/gone.git")
		for _, name := range []string{"HEAD", ""} {
			p := &scriptedTrackPrompter{Issue: typed}
			err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, name)
			_, e, _ := branch.Find(t.Context(), rig.client, name)
			if err == nil || p.Opened || e != nil {
				t.Errorf("%q: err = %v, opened = %v, entry = %+v", name, err, p.Opened, e)
			}
		}
	})
	t.Run("in place, an empty ID mints a repo issue linked to the branch", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "push", "-q", "origin", "spike")
		minted := &issue.Issue{Type: "feat"}
		minted.Subject = "Spike it"
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: minted}, "spike"); err != nil {
			t.Fatalf("TrackPlain: %v", err)
		}
		recs, _, err := issue.List(t.Context(), rig.client)
		if err != nil || len(recs) != 1 || recs[0].Title != "Spike it" {
			t.Fatalf("records = %+v, %v", recs, err)
		}
		st, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if e == nil || st.IssueID != recs[0].ID || st.Slug != recs[0].DisplayID() || !rig.hasBranch(t, "spike") {
			t.Errorf("state = %+v, entry = %+v, record = %s", st, e, recs[0].ID)
		}
	})
	t.Run("the leading issue ID of the name is offered", func(t *testing.T) {
		rig := newTableRig(t)
		rig.createGitBranch(t, "42-login")
		p := &scriptedTrackPrompter{Err: huh.ErrUserAborted}
		_ = issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "42-login")
		if p.OfferedID != "42" {
			t.Errorf("offered ID = %q", p.OfferedID)
		}
	})
	t.Run("an ID the form would refuse is not offered", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "branch", "feat/login@v2")
		p := &scriptedTrackPrompter{Err: huh.ErrUserAborted}
		_ = issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "feat/login@v2")
		if !p.Opened || p.OfferedID != "" {
			t.Errorf("opened = %v, offered ID = %q", p.Opened, p.OfferedID)
		}
	})
	for _, id := range []string{"feat/x", "a@b", "a b"} {
		t.Run("an ID that cannot name a chain is refused, nothing written: "+id, func(t *testing.T) {
			rig := newTableRig(t)
			bad := &issue.Issue{Type: "feat"}
			bad.ID, bad.Subject = id, "spike"
			err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: bad}, "spike")
			recs, _, _ := issue.List(t.Context(), rig.client)
			_, e, _ := branch.Find(t.Context(), rig.client, "spike")
			names, _ := rig.client.LocalBranchNames()
			if err == nil || !strings.Contains(err.Error(), "cannot hold") || !rig.hasBranch(t, "spike") ||
				len(recs) != 0 || e != nil || len(names) != 4 {
				t.Errorf("err = %v, spike = %v, records = %d, entry = %+v, branches = %v",
					err, rig.hasBranch(t, "spike"), len(recs), e, names)
			}
		})
	}
	t.Run("a plain branch already tracked opens no form", func(t *testing.T) {
		rig := newTableRig(t)
		branchtest.SeedAs(t, rig.client, "X7", branch.Op{Branch: "spike", BranchType: "feat"}, branch.StatusInProgress)
		p := &scriptedTrackPrompter{Issue: typed}
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike")
		if err != nil || p.Opened || !strings.Contains(rig.stdout.String(), "already tracked") {
			t.Errorf("err = %v, opened = %v, stdout = %q", err, p.Opened, rig.stdout.String())
		}
	})
	t.Run("a closed plain branch is reopened without the form", func(t *testing.T) {
		rig := newTableRig(t)
		branchtest.SeedAs(t, rig.client, "X7", branch.Op{Branch: "spike", BranchType: "feat"}, branch.StatusClosed)
		p := &scriptedTrackPrompter{Issue: typed}
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike")
		_, e, _ := branch.Find(t.Context(), rig.client, "spike")
		if err != nil || p.Opened || e == nil || e.Status != branch.StatusInProgress {
			t.Errorf("err = %v, opened = %v, entry = %+v", err, p.Opened, e)
		}
	})
	t.Run("a name merged once is tracked anew, under the issue the form gives", func(t *testing.T) {
		rig := newTableRig(t)
		branchtest.SeedAs(t, rig.client, "OLD", branch.Op{Branch: "spike", BranchType: "feat"}, branch.StatusMerged)
		gitIn(t, rig.dir, "push", "-q", "origin", "spike")
		p := &scriptedTrackPrompter{Issue: typed}
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "spike"); err != nil {
			t.Fatalf("TrackPlain: %v", err)
		}
		st, e, _ := branch.Find(t.Context(), rig.client, "spike")
		old, _ := branch.Load(t.Context(), rig.client, "OLD")
		if !p.Opened || e == nil || st.Slug != "X7" || e.Status != branch.StatusInProgress ||
			old == nil || old.Entry("spike").Status != branch.StatusMerged {
			t.Errorf("opened = %v, state = %+v, entry = %+v, old = %+v", p.Opened, st, e, old)
		}
	})
	t.Run("a name clash changes nothing and publishes no issue", func(t *testing.T) {
		rig := newTableRig(t)
		rig.createGitBranch(t, "X7@feat@spike")
		clash := &issue.Issue{Type: "feat"}
		clash.Subject = "spike"
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: typed}, "spike")
		recs, _, _ := issue.List(t.Context(), rig.client)
		if err == nil || !strings.Contains(err.Error(), "already exists") || !rig.hasBranch(t, "spike") || len(recs) != 0 || rig.statusOf(t, "X7@feat@spike") != "" {
			t.Errorf("err = %v, spike = %v, records = %d", err, rig.hasBranch(t, "spike"), len(recs))
		}
	})
	t.Run("a branch held by a worktree is renamed in place", func(t *testing.T) {
		rig := newTableRig(t)
		gitIn(t, rig.dir, "worktree", "add", "-q", t.TempDir()+"/wt", "spike")
		if err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Issue: typed}, "spike"); err != nil {
			t.Fatalf("trackPlain: %v", err)
		}
		if out := gitIn(t, rig.dir, "worktree", "list"); !strings.Contains(out, "[X7@feat@spike]") {
			t.Errorf("worktree list:\n%s", out)
		}
	})
	t.Run("the base branch is refused before the form", func(t *testing.T) {
		rig := newTableRig(t)
		p := &scriptedTrackPrompter{Issue: typed}
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), p, "master")
		if err == nil || !strings.Contains(err.Error(), "base branch") || p.Opened || !rig.hasBranch(t, "master") {
			t.Errorf("err = %v, opened = %v, master = %v", err, p.Opened, rig.hasBranch(t, "master"))
		}
	})
	t.Run("the configured base branch is refused before the form", func(t *testing.T) {
		rig := newTableRig(t)
		cfg := trackCfg()
		cfg.Branch.Base = "spike"
		p := &scriptedTrackPrompter{Issue: typed}
		err := issueflow.TrackPlain(t.Context(), rig.client, cfg, p, "spike")
		if err == nil || !strings.Contains(err.Error(), "base branch") || p.Opened || !rig.hasBranch(t, "spike") {
			t.Errorf("err = %v, opened = %v, spike = %v", err, p.Opened, rig.hasBranch(t, "spike"))
		}
	})
	t.Run("esc on the form leaves the branch alone", func(t *testing.T) {
		rig := newTableRig(t)
		err := issueflow.TrackPlain(t.Context(), rig.client, trackCfg(), &scriptedTrackPrompter{Err: huh.ErrUserAborted}, "spike")
		if !errors.Is(err, huh.ErrUserAborted) || !rig.hasBranch(t, "spike") {
			t.Errorf("err = %v, spike = %v", err, rig.hasBranch(t, "spike"))
		}
	})
	t.Run("a parseable name is tracked without the form", func(t *testing.T) {
		rig := newTableRig(t)
		rig.createGitBranch(t, "9@feat@thing")
		p := &scriptedTrackPrompter{Issue: typed}
		if err := issueflow.Track(t.Context(), rig.client, trackCfg(), p, "9@feat@thing"); err != nil {
			t.Fatalf("Track: %v", err)
		}
		if p.Opened || rig.statusOf(t, "9@feat@thing") != branch.StatusInProgress {
			t.Errorf("opened = %v, status = %q", p.Opened, rig.statusOf(t, "9@feat@thing"))
		}
	})
}
