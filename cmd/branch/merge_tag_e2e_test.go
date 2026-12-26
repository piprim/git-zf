package branch

import (
	"context"
	"strings"
	"testing"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/gittest"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tracker/fake"
)

// tagMergeRig is a merge rig with an origin, a branch feat-x to merge, and the
// tag v0.1.0 on the first commit, here and on origin. The push is accepted and
// v0.1.1 is picked, each counted.
type tagMergeRig struct {
	*mergeRig
	pushAsked, tagAsked int
}

func newTagMergeRig(t *testing.T) *tagMergeRig {
	t.Helper()

	r := &tagMergeRig{mergeRig: newMergeRig(t)}
	r.addOrigin(t)
	r.addLocalBranch(t, "feat-x")
	r.git(t, "tag", "--no-sign", "v0.1.0")
	r.git(t, "push", "-q", "origin", "v0.1.0")

	return r
}

// tagDeps are the production deps with the two forms of the push step scripted.
func (r *tagMergeRig) tagDeps() mergeDeps {
	d := New(r.cfg, Actions{}).mergeDepsFor(r.client, cmdutil.PushFlags{})
	d.pushConfirm = func(context.Context, string) (bool, error) {
		r.pushAsked++

		return true, nil
	}
	d.tagForms = pushflow.TagForms{
		Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
			r.tagAsked++

			return "v0.1.1", false, nil
		},
		Name: func(context.Context, func(string) error) (string, error) { return "", nil },
	}

	return d
}

// onOrigin is the commit ref names on origin, "" when it has no such ref.
func (r *tagMergeRig) onOrigin(t *testing.T, ref string) string {
	t.Helper()

	return r.gitOut(t, "--git-dir", r.originDir, "for-each-ref", "--format=%(objectname)", ref)
}

func (r *tagMergeRig) wantAsked(t *testing.T, push, tag int) {
	t.Helper()
	if r.pushAsked != push || r.tagAsked != tag {
		t.Errorf("asked for the push %d times, for the tag %d; want %d and %d", r.pushAsked, r.tagAsked, push, tag)
	}
}

func squashFeatX() *scriptedMergePrompter {
	return &scriptedMergePrompter{
		Source: SourceBranch{Name: "feat-x"}, Strategy: commit.MergeStrategySquash,
		Confirm: true, Message: []byte("chore: merge feat-x\n"),
	}
}

// Not parallel: gittest.SSHRemote sets the environment.
func TestRunMerge_VersionTag(t *testing.T) {
	const picked = "refs/tags/v0.1.1"

	t.Run("mergeDepsFor wires both prompts", func(t *testing.T) {
		r := newMergeRig(t)
		d := New(r.cfg, Actions{}).mergeDepsFor(r.client, cmdutil.PushFlags{})
		if d.pushConfirm == nil || d.tagForms.Pick == nil || d.tagForms.Name == nil {
			t.Error("a prompt is missing")
		}
	})

	// wantMergeAndTag checks that master and the picked tag are the merge
	// commit on origin.
	wantMergeAndTag := func(t *testing.T, r *tagMergeRig) {
		t.Helper()
		if got := r.headSubject(t, "refs/heads/master"); got != "chore: merge feat-x" {
			t.Fatalf("master = %q: nothing was merged", got)
		}
		tip := r.gitOut(t, "rev-parse", "refs/heads/master")
		for _, ref := range []string{"refs/heads/master", picked} {
			if got := r.onOrigin(t, ref); got != tip {
				t.Errorf("origin's %s = %q, want the merge commit %s", ref, got, tip)
			}
		}
		r.wantAsked(t, 1, 1)
	}

	t.Run("the picked tag goes with the merge", func(t *testing.T) {
		r := newTagMergeRig(t)
		if err := runMerge(t.Context(), r.tagDeps(), squashFeatX()); err != nil {
			t.Fatalf("runMerge: %v", err)
		}
		wantMergeAndTag(t, r)
	})

	t.Run("a tag named master", func(t *testing.T) {
		r := newTagMergeRig(t)
		r.git(t, "tag", "--no-sign", "master")
		if err := runMerge(t.Context(), r.tagDeps(), squashFeatX()); err != nil {
			t.Fatalf("runMerge: %v", err)
		}
		wantMergeAndTag(t, r)
	})

	t.Run("merging into another branch asks nothing", func(t *testing.T) {
		r := newTagMergeRig(t)
		r.git(t, "switch", "-q", "-c", "develop")
		if err := runMerge(t.Context(), r.tagDeps(), squashFeatX()); err != nil {
			t.Fatalf("runMerge: %v", err)
		}
		if got, want := r.onOrigin(t, "refs/heads/develop"), r.gitOut(t, "rev-parse", "develop"); got != want {
			t.Errorf("origin's develop = %q, want %s", got, want)
		}
		r.wantAsked(t, 1, 0)
	})

	// The push forms of the table are the real ones, hence no proposal.
	t.Run("from the table, with a tag named master", func(t *testing.T) {
		r := newTagMergeRig(t)
		r.git(t, "tag", "--no-sign", "master")
		r.cfg.Push.Propose = false
		b := New(r.cfg, Actions{})
		b.mergePrompter = func(*git.Client, *config.AppConfig) MergePrompter { return squashFeatX() }

		err := b.tableDepsFor(b.GetRootCmd(), r.client, "origin").merge(t.Context(), SourceBranch{Name: "feat-x"}, nil)
		if err != nil {
			t.Fatalf("merge: %v", err)
		}
		if got := r.headSubject(t, "refs/heads/master"); got != "chore: merge feat-x" {
			t.Errorf("master = %q", got)
		}
	})

	// forgeMerged pushes feat-x and plays the forge, which merged the pull
	// request opened from head.
	forgeMerged := func(t *testing.T, r *tagMergeRig, head string) *fake.Tracker {
		t.Helper()
		r.git(t, "push", "-q", "origin", "feat-x", "feat-x:master")

		return &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "3", Head: head, Base: "master"}}}
	}

	t.Run("through a pull request the tag goes alone", func(t *testing.T) {
		r := newTagMergeRig(t)
		ft := forgeMerged(t, r, "feat-x")
		d := r.tagDeps()
		d.tracker = ft
		if err := runMerge(t.Context(), d, squashFeatX()); err != nil {
			t.Fatalf("runMerge: %v", err)
		}
		if got, want := r.onOrigin(t, picked), r.onOrigin(t, "refs/heads/master"); got != want || len(ft.RecordedMerges) != 1 {
			t.Errorf("origin's tag = %q, want its master %s; merges %+v", got, want, ft.RecordedMerges)
		}
		r.wantAsked(t, 0, 1)
	})

	// The second URL encodes its path: the upstream cannot be derived from it,
	// yet the clone is a fork's.
	for _, tt := range []struct {
		url         string
		hasUpstream bool
	}{
		{"git@github.com:fork/sandbox.git", true},
		{"ssh://git@github.com/fo%72k/sandbox.git", false},
	} {
		t.Run("from the fork "+tt.url+" nothing is asked", func(t *testing.T) {
			r := newTagMergeRig(t)
			ft := forgeMerged(t, r, "fork:feat-x")
			gittest.SSHRemote(t, r.originDir)
			r.git(t, "remote", "set-url", "origin", tt.url)
			r.rebuildClient(t)
			r.cfg.IssueTracker = config.IssueTrackerConfig{
				Type: "fake", URL: "https://github.com", Projects: []config.TrackerProject{{ID: "up/sandbox"}},
			}
			if up := issueflow.ForkUpstream(r.client, &r.cfg.IssueTracker); (up != "") != tt.hasUpstream {
				t.Fatalf("ForkUpstream = %q", up)
			}
			if head := issueflow.PullRequestHead(r.client, &r.cfg.IssueTracker, "feat-x"); head != "fork:feat-x" {
				t.Fatalf("PullRequestHead = %q", head)
			}
			d := r.tagDeps()
			d.tracker = ft
			if err := runMerge(t.Context(), d, squashFeatX()); err != nil {
				t.Fatalf("runMerge: %v\n%s", err, r.stderr)
			}
			if got := r.onOrigin(t, picked); got != "" || len(ft.RecordedMerges) != 1 {
				t.Errorf("the fork's tag = %q, merges %+v", got, ft.RecordedMerges)
			}
			r.wantAsked(t, 0, 0)
		})
	}

	// The fork refuses master once, so the merge leaves it to push: the push is
	// offered, the tag is not.
	t.Run("from a fork that missed the merge the push offers no tag", func(t *testing.T) {
		r := newTagMergeRig(t)
		r.git(t, "push", "-q", "origin", "feat-x")
		upstream := gittest.BareCopy(t, r.originDir)
		r.git(t, "push", "-q", upstream, "feat-x:master")
		gittest.RefuseOnce(t, r.originDir, "refs/heads/master")
		gittest.SSHRemote(t, r.originDir)
		r.git(t, "remote", "set-url", "origin", "git@github.com:fork/sandbox.git")
		r.git(t, "config", "url."+upstream+".insteadOf", "git@github.com:up/sandbox.git")
		r.rebuildClient(t)
		r.cfg.IssueTracker = config.IssueTrackerConfig{
			Type: "fake", URL: "https://github.com", Projects: []config.TrackerProject{{ID: "up/sandbox"}},
		}
		d := r.tagDeps()
		d.tracker = &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "3", Head: "fork:feat-x", Base: "master"}}}
		if err := runMerge(t.Context(), d, squashFeatX()); err != nil {
			t.Fatalf("runMerge: %v\n%s", err, r.stderr)
		}
		if !strings.Contains(r.stderr.String(), "not pushed to origin") {
			t.Fatalf("the fork took the merge: %q", r.stderr)
		}
		if got, want := r.onOrigin(t, "refs/heads/master"), r.gitOut(t, "rev-parse", "refs/heads/feat-x"); got != want {
			t.Errorf("the fork's master = %q, want the merge %s", got, want)
		}
		if got := r.onOrigin(t, picked); got != "" {
			t.Errorf("the fork got the tag, at %s", got)
		}
		r.wantAsked(t, 1, 0)
	})
}
