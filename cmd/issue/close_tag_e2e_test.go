package issue

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/gittest"
	"github.com/piprim/git-zf/internal/pkg"
	"github.com/spf13/cobra"
)

// tagCloseRig is a close rig with an origin and the tag v0.1.0 on main. The
// push is accepted and v0.1.1 is picked, each counted.
type tagCloseRig struct {
	*closeTestRig
	originDir           string
	pushAsked, tagAsked int
}

func newTagCloseRig(t *testing.T, rig *closeTestRig) *tagCloseRig {
	t.Helper()

	rig.cfg.Push.Propose = true
	mustRunGitAt(t, rig.dir, "tag", "--no-sign", "v0.1.0")

	out, err := exec.CommandContext(t.Context(), "git", "-C", rig.dir, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatalf("get origin url: %v", err)
	}

	return &tagCloseRig{closeTestRig: rig, originDir: strings.TrimSpace(string(out))}
}

// tagDeps are the rig's deps with the two forms of the push step scripted.
func (r *tagCloseRig) tagDeps() closeDeps {
	d := r.deps()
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
func (r *tagCloseRig) onOrigin(t *testing.T, ref string) string {
	t.Helper()

	out, err := exec.CommandContext(
		t.Context(), "git", "--git-dir", r.originDir, "for-each-ref", "--format=%(objectname)", ref).Output()
	if err != nil {
		t.Fatalf("read %s on origin: %v", ref, err)
	}

	return strings.TrimSpace(string(out))
}

func (r *tagCloseRig) wantAsked(t *testing.T, push, tag int) {
	t.Helper()
	if r.pushAsked != push || r.tagAsked != tag {
		t.Errorf("asked for the push %d times, for the tag %d; want %d and %d", r.pushAsked, r.tagAsked, push, tag)
	}
}

// Not parallel: it changes the working directory, and gittest.SSHRemote sets
// the environment.
func TestClose_VersionTag(t *testing.T) {
	const picked = "refs/tags/v0.1.1"

	wantBoth := func(t *testing.T, d closeDeps) {
		t.Helper()
		if d.pushConfirm == nil || d.tagForms.Pick == nil || d.tagForms.Name == nil {
			t.Error("a prompt is missing")
		}
	}

	t.Run("buildCloseDeps wires both prompts", func(t *testing.T) {
		rig := newCloseRig(t)
		t.Chdir(rig.dir)
		d, err := buildCloseDeps(t.Context(), &pkg.IO{In: bytes.NewReader(nil), Out: rig.stdout, Err: rig.stderr}, rig.cfg)
		if err != nil {
			t.Fatalf("buildCloseDeps: %v", err)
		}
		wantBoth(t, d)
	})

	t.Run("the issue table wires both prompts", func(t *testing.T) {
		rig := newCloseRig(t)
		t.Chdir(rig.dir)
		cmd := &cobra.Command{}
		cmd.SetContext(t.Context())
		infra, err := New(rig.cfg).listInfra(cmd, issueListFlags{})
		if err != nil {
			t.Fatalf("listInfra: %v", err)
		}
		wantBoth(t, infra.close)
	})

	for _, withTag := range []bool{false, true} {
		name := "the picked tag goes with the merge"
		if withTag {
			name = "a tag named main"
		}
		t.Run(name, func(t *testing.T) {
			r := newTagCloseRig(t, newRemoteCloseRig(t))
			if withTag {
				mustRunGitAt(t, r.dir, "tag", "--no-sign", "main")
			}
			was := revParseInDir(t, r.dir, "refs/heads/main")
			if err := runClose(t.Context(), r.tagDeps(), prPrompter(r.closeTestRig, commitpkg.MergeStrategySquash)); err != nil {
				t.Fatalf("runClose: %v", err)
			}
			tip := revParseInDir(t, r.dir, "refs/heads/main")
			if tip == was {
				t.Fatal("main did not move: nothing was merged")
			}
			for _, ref := range []string{"refs/heads/main", picked} {
				if got := r.onOrigin(t, ref); got != tip {
					t.Errorf("origin's %s = %q, want the merge commit %s", ref, got, tip)
				}
			}
			r.wantAsked(t, 1, 1)
		})
	}

	t.Run("closing into another branch asks nothing", func(t *testing.T) {
		r := newTagCloseRig(t, newRemoteCloseRig(t))
		r.addBranch(t, "develop")
		d := r.tagDeps()
		d.baseOverride = "develop"
		if err := runClose(t.Context(), d, prPrompter(r.closeTestRig, commitpkg.MergeStrategySquash)); err != nil {
			t.Fatalf("runClose: %v", err)
		}
		if got, want := r.onOrigin(t, "refs/heads/develop"), revParseInDir(t, r.dir, "develop"); got != want {
			t.Errorf("origin's develop = %q, want %s", got, want)
		}
		r.wantAsked(t, 1, 0)
	})

	t.Run("through a pull request the tag goes alone", func(t *testing.T) {
		r := newTagCloseRig(t, newPrCloseRig(t))
		forgeMerged(t, r.closeTestRig)
		if err := runClose(t.Context(), r.tagDeps(), prPrompter(r.closeTestRig, commitpkg.MergeStrategySquash)); err != nil {
			t.Fatalf("runClose: %v", err)
		}
		got, want := r.onOrigin(t, picked), r.onOrigin(t, "refs/heads/main")
		if got != want || len(r.tracker.RecordedMerges) != 1 {
			t.Errorf("origin's tag = %q, want its main %s; merges %+v", got, want, r.tracker.RecordedMerges)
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
			r := newTagCloseRig(t, newPrCloseRig(t))
			forgeMerged(t, r.closeTestRig)
			r.tracker.PullRequests[0].Head = "fork:" + remoteFeature
			gittest.SSHRemote(t, r.originDir)
			mustRunGitAt(t, r.dir, "remote", "set-url", "origin", tt.url)
			r.rebuildClient(t)
			r.cfg.IssueTracker = config.IssueTrackerConfig{
				Type: "fake", URL: "https://github.com", Projects: []config.TrackerProject{{ID: "up/sandbox"}},
			}
			if up := issueflow.ForkUpstream(r.client, &r.cfg.IssueTracker); (up != "") != tt.hasUpstream {
				t.Fatalf("ForkUpstream = %q", up)
			}
			if head := issueflow.PullRequestHead(r.client, &r.cfg.IssueTracker, remoteFeature); head != "fork:"+remoteFeature {
				t.Fatalf("PullRequestHead = %q", head)
			}
			if err := runClose(t.Context(), r.tagDeps(), prPrompter(r.closeTestRig, commitpkg.MergeStrategySquash)); err != nil {
				t.Fatalf("runClose: %v\n%s", err, r.stderr)
			}
			if got := r.onOrigin(t, picked); got != "" || len(r.tracker.RecordedMerges) != 1 {
				t.Errorf("the fork's tag = %q, merges %+v", got, r.tracker.RecordedMerges)
			}
			r.wantAsked(t, 0, 0)
		})
	}

	// The fork refuses main once, so the close leaves it to push: the push is
	// offered, the tag is not.
	t.Run("from a fork that missed the merge the push offers no tag", func(t *testing.T) {
		r := newTagCloseRig(t, newPrCloseRig(t))
		upstream := gittest.BareCopy(t, r.originDir)
		mustRunGitAt(t, r.dir, "push", "-q", upstream, remoteFeature+":main")
		merged := revParseInDir(t, r.dir, "refs/heads/"+remoteFeature) // deleted by the close
		gittest.RefuseOnce(t, r.originDir, "refs/heads/main")
		gittest.SSHRemote(t, r.originDir)
		mustRunGitAt(t, r.dir, "remote", "set-url", "origin", "git@github.com:fork/sandbox.git")
		mustRunGitAt(t, r.dir, "config", "url."+upstream+".insteadOf", "git@github.com:up/sandbox.git")
		r.rebuildClient(t)
		r.tracker.PullRequests[0].Head = "fork:" + remoteFeature
		r.cfg.IssueTracker = config.IssueTrackerConfig{
			Type: "fake", URL: "https://github.com", Projects: []config.TrackerProject{{ID: "up/sandbox"}},
		}
		if err := runClose(t.Context(), r.tagDeps(), prPrompter(r.closeTestRig, commitpkg.MergeStrategySquash)); err != nil {
			t.Fatalf("runClose: %v\n%s", err, r.stderr)
		}
		if !strings.Contains(r.stderr.String(), "not pushed to origin") {
			t.Fatalf("the fork took the merge: %q", r.stderr)
		}
		if got := r.onOrigin(t, "refs/heads/main"); got != merged {
			t.Errorf("the fork's main = %q, want the merge %s", got, merged)
		}
		if got := r.onOrigin(t, picked); got != "" {
			t.Errorf("the fork got the tag, at %s", got)
		}
		r.wantAsked(t, 1, 0)
	})
}
