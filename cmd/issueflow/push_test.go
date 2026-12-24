package issueflow

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
)

// gitIn runs git in dir and returns what it printed.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// newOfferRepo is a repo with master and a branch "feat" one commit ahead.
func newOfferRepo(t *testing.T) *git.Client {
	t.Helper()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "master")
	gitIn(t, dir, "config", "user.name", "Test User")
	gitIn(t, dir, "config", "user.email", "test@test.com")
	gitIn(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "base.txt")
	gitIn(t, dir, "commit", "-m", "chore: init")
	gitIn(t, dir, "switch", "-c", "feat")
	if err := os.WriteFile(filepath.Join(dir, "feat.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "feat.txt")
	gitIn(t, dir, "commit", "-m", "feat: x")

	return clientAt(t, dir)
}

func clientAt(t *testing.T, dir string) *git.Client {
	t.Helper()
	c, err := git.NewClientAt(&pkg.IO{In: bytes.NewReader(nil), Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}

	return c
}

func yesForm(context.Context, string, *PullRequestDraft) (bool, error) { return true, nil }

// pushCfg is a configuration whose base is master and whose tracker is typ.
func pushCfg(typ string) *config.AppConfig {
	cfg := &config.AppConfig{}
	cfg.Branch.Base = "master"
	cfg.IssueTracker.Type = typ

	return cfg
}

// pushRun is one ProposePush in a clone of a bare origin: master is pushed
// and has the tag v0.1.0, HEAD is on a branch one commit ahead of it.
type pushRun struct {
	client      *git.Client
	dir, origin string
	confirms    int
	tagAsked    int
	prAsked     int
}

func newPushRun(t *testing.T, branchName string) *pushRun {
	t.Helper()

	dir := newOfferRepo(t).WorkingTreeRoot()
	r := &pushRun{dir: dir, origin: newBareOrigin(t)}
	gitIn(t, dir, "remote", "add", "origin", r.origin)
	gitIn(t, dir, "push", "-q", "origin", "master")
	gitIn(t, dir, "tag", "--no-sign", "v0.1.0", "master")
	gitIn(t, dir, "push", "-q", "origin", "v0.1.0")
	if branchName == "master" {
		gitIn(t, dir, "switch", "-q", "master")
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat: more")
	} else {
		gitIn(t, dir, "branch", "-m", "feat", branchName)
	}
	r.client = clientAt(t, dir)
	r.client.SetBaseBranch("master")

	return r
}

// step is the proposal of branchName with every question answered yes and
// the tag picked.
func (r *pushRun) step(branchName, tag string) PushStep {
	return PushStep{
		Branch: branchName,
		Confirm: func(context.Context, string) (bool, error) {
			r.confirms++

			return true, nil
		},
		TagForms: pushflow.TagForms{
			Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
				r.tagAsked++

				return tag, false, nil
			},
			Name: func(context.Context, func(string) error) (string, error) { return "", nil },
		},
		PullRequest: func(context.Context, string, *PullRequestDraft) (bool, error) {
			r.prAsked++

			return true, nil
		},
	}
}

func (r *pushRun) out() string { return r.client.IO().Out.(*bytes.Buffer).String() }

// onOrigin is what ref points at on the origin, "" when it has no such ref.
func (r *pushRun) onOrigin(t *testing.T, ref string) string {
	t.Helper()
	hash, _, _ := strings.Cut(gitIn(t, r.dir, "ls-remote", r.origin, ref), "\t")

	return hash
}

func TestProposePush(t *testing.T) {
	t.Parallel()

	t.Run("the base branch goes with its tag, no pull request", func(t *testing.T) {
		t.Parallel()
		r := newPushRun(t, "master")
		if err := ProposePush(t.Context(), r.client, pushCfg("fake"), r.step("master", "v0.1.1")); err != nil {
			t.Fatalf("ProposePush: %v", err)
		}
		head := gitIn(t, r.dir, "rev-parse", "HEAD")
		if r.onOrigin(t, "refs/heads/master") != head || r.onOrigin(t, "refs/tags/v0.1.1") != head {
			t.Errorf("origin: master %q, v0.1.1 %q; want %q", r.onOrigin(t, "refs/heads/master"),
				r.onOrigin(t, "refs/tags/v0.1.1"), head)
		}
		if r.confirms != 1 || r.tagAsked != 1 || r.prAsked != 0 {
			t.Errorf("asked: confirm %d, tag %d, pull request %d", r.confirms, r.tagAsked, r.prAsked)
		}
	})

	t.Run("an issue branch gets the merge line and the pull request", func(t *testing.T) {
		t.Parallel()
		const name = "42@feat@login"
		r := newPushRun(t, name)
		branchtest.Seed(t, r.client, branch.Op{Branch: name, Title: "login"}, branch.StatusInProgress)
		if err := ProposePush(t.Context(), r.client, pushCfg("fake"), r.step(name, "")); err != nil {
			t.Fatalf("ProposePush: %v", err)
		}
		if !strings.Contains(r.out(), "Fast-forwards into master") {
			t.Errorf("output %q, want the merge line", r.out())
		}
		if r.onOrigin(t, "refs/heads/"+name) == "" || r.prAsked != 1 || r.tagAsked != 0 {
			t.Errorf("on origin %q, pull request asked %d, tag asked %d",
				r.onOrigin(t, "refs/heads/"+name), r.prAsked, r.tagAsked)
		}
		if !strings.Contains(r.out(), "Opened pull request #") {
			t.Errorf("output %q, want the pull request opened", r.out())
		}
	})

	t.Run("a plain branch gets the pull request, no merge line", func(t *testing.T) {
		t.Parallel()
		r := newPushRun(t, "spike")
		if err := ProposePush(t.Context(), r.client, pushCfg("fake"), r.step("spike", "")); err != nil {
			t.Fatalf("ProposePush: %v", err)
		}
		if strings.Contains(r.out(), "into master") {
			t.Errorf("output %q, want no merge line", r.out())
		}
		if r.onOrigin(t, "refs/heads/spike") == "" || r.prAsked != 1 {
			t.Errorf("on origin %q, pull request asked %d", r.onOrigin(t, "refs/heads/spike"), r.prAsked)
		}
	})

	t.Run("skip does nothing", func(t *testing.T) {
		t.Parallel()
		r := newPushRun(t, "spike")
		step := r.step("spike", "")
		step.Skip = true
		if err := ProposePush(t.Context(), r.client, pushCfg("fake"), step); err != nil {
			t.Fatalf("ProposePush: %v", err)
		}
		if r.out() != "" || r.onOrigin(t, "refs/heads/spike") != "" || r.confirms != 0 {
			t.Errorf("output %q, on origin %q, confirms %d", r.out(), r.onOrigin(t, "refs/heads/spike"), r.confirms)
		}
	})

	t.Run("explicit says an up-to-date branch is", func(t *testing.T) {
		t.Parallel()
		r := newPushRun(t, "spike")
		gitIn(t, r.dir, "push", "-q", "origin", "spike")
		step := r.step("spike", "")
		step.Explicit = true
		if err := ProposePush(t.Context(), r.client, pushCfg("fake"), step); err != nil {
			t.Fatalf("ProposePush: %v", err)
		}
		if r.out() != "\"spike\" is up to date with origin.\n" || r.prAsked != 0 {
			t.Errorf("output %q, pull request asked %d", r.out(), r.prAsked)
		}
	})
}

func TestMergeParent(t *testing.T) {
	t.Parallel()

	t.Run("non-issue branch → no merge preview", func(t *testing.T) {
		t.Parallel()
		client, _ := newChainRepo(t, "")
		if _, include := mergeParent(t.Context(), client, "main", "main"); include {
			t.Fatal("non-issue branch must not include a merge preview")
		}
	})

	t.Run("issue branch with parent → returns parent integration branch", func(t *testing.T) {
		t.Parallel()
		client, run := newChainRepo(t, "")
		// Parent integration branch (local) + child feature branch.
		run("checkout", "-q", "-b", "X@feat@big")
		run("commit", "-q", "--allow-empty", "-m", "feat: parent")
		run("checkout", "-q", "-b", "X.2@feat@two")
		run("commit", "-q", "--allow-empty", "-m", "feat: child")
		branchtest.Seed(t, client, branch.Op{Branch: "X@feat@big", Title: "big"}, branch.StatusInProgress)
		branchtest.Seed(t, client, branch.Op{Branch: "X.2@feat@two", Parent: "X"}, branch.StatusInProgress)

		parent, include := mergeParent(t.Context(), client, "X.2@feat@two", "main")
		if !include {
			t.Fatal("issue branch with parent must include a merge preview")
		}
		if parent != "X@feat@big" {
			t.Fatalf("parent = %q, want %q", parent, "X@feat@big")
		}
	})
}

func TestPullRequestOffer(t *testing.T) {
	t.Parallel()

	t.Run("no tracker type: no offer", func(t *testing.T) {
		t.Parallel()
		if pullRequestOffer(newOfferRepo(t), pushCfg(""), "feat", yesForm) != nil {
			t.Error("want nil")
		}
	})
	t.Run("the base branch: no offer", func(t *testing.T) {
		t.Parallel()
		if pullRequestOffer(newOfferRepo(t), pushCfg("fake"), "master", yesForm) != nil {
			t.Error("want nil")
		}
	})
	t.Run("a feature branch: yes opens the pull request from the prefill", func(t *testing.T) {
		t.Parallel()
		// tracker.New returns a fresh fake: its recorded create is out of reach.
		client := newOfferRepo(t)
		offer := pullRequestOffer(client, pushCfg("fake"), "feat", yesForm)
		if offer == nil {
			t.Fatal("want an offer")
		}
		if err := offer.Open(t.Context()); err != nil {
			t.Fatalf("Open: %v", err)
		}
		if got := client.IO().Out.(*bytes.Buffer).String(); !strings.Contains(got, "Opened pull request #") {
			t.Errorf("Out = %q", got)
		}
	})
	t.Run("a tracker that cannot be built: Open warns and creates nothing", func(t *testing.T) {
		t.Parallel()
		client := newOfferRepo(t)
		offer := pullRequestOffer(client, pushCfg("nope"), "feat", yesForm)
		if offer == nil {
			t.Fatal("want an offer")
		}
		if err := offer.Open(t.Context()); err != nil {
			t.Fatalf("Open: %v", err)
		}
		if got := client.IO().Err.(*bytes.Buffer).String(); !strings.Contains(got, "warning: init tracker") {
			t.Errorf("Err = %q", got)
		}
	})
}

func TestForgeOf(t *testing.T) {
	t.Parallel()

	t.Run("no tracker type: nil", func(t *testing.T) {
		t.Parallel()
		if forgeOf(&config.AppConfig{}, &bytes.Buffer{}) != nil {
			t.Error("want nil")
		}
	})
	t.Run("the fake tracker is a forge", func(t *testing.T) {
		t.Parallel()
		if forgeOf(pushCfg("fake"), &bytes.Buffer{}) == nil {
			t.Error("want a forge")
		}
	})
	t.Run("an unknown tracker type is a warning, nil", func(t *testing.T) {
		t.Parallel()
		errOut := &bytes.Buffer{}
		if forgeOf(pushCfg("nope"), errOut) != nil || errOut.Len() == 0 {
			t.Errorf("warning %q", errOut.String())
		}
	})
}
