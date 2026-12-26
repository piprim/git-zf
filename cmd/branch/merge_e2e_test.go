package branch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tracker/fake"
)

// mergeRig bundles a real on-disk repo for branch-merge E2E
// tests. The repo starts with one commit on master; helpers add local and
// origin-only branches. The client is rebuilt after remote changes so Remote()
// sees them.
type mergeRig struct {
	dir       string
	originDir string
	stdout    *bytes.Buffer
	stderr    *bytes.Buffer
	client    *git.Client
	cfg       *config.AppConfig
}

func newMergeRig(t *testing.T) *mergeRig {
	t.Helper()

	dir := t.TempDir()
	r := &mergeRig{dir: dir, stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}

	r.git(t, "init", "-q", "-b", "master")
	r.git(t, "config", "user.name", "Test User")
	r.git(t, "config", "user.email", "test@test.com")
	r.git(t, "config", "commit.gpgsign", "false")
	mergeWrite(t, dir, "base.txt", "base\n")
	r.git(t, "add", "base.txt")
	r.git(t, "commit", "-m", "chore: init")

	r.cfg = &config.AppConfig{}
	r.cfg.Branch.Base = "master"
	r.cfg.Push.Propose = true // production default; enables the propose-push step

	r.rebuildClient(t)

	return r
}

func (r *mergeRig) rebuildClient(t *testing.T) {
	t.Helper()

	ioStreams := &pkg.IO{In: bytes.NewReader(nil), Out: r.stdout, Err: r.stderr}
	c, err := git.NewClientAt(ioStreams, r.dir)
	if err != nil {
		t.Fatalf("git.NewClientAt: %v", err)
	}
	r.client = c
}

func (r *mergeRig) git(t *testing.T, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = r.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r *mergeRig) gitOK(t *testing.T, args ...string) bool {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = r.dir

	return cmd.Run() == nil
}

func (r *mergeRig) gitOut(t *testing.T, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func (r *mergeRig) branchExists(t *testing.T, name string) bool {
	return r.gitOK(t, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
}

func (r *mergeRig) headSubject(t *testing.T, ref string) string {
	return r.gitOut(t, "log", "-1", "--format=%s", ref)
}

// addLocalBranch creates a local branch off master with one commit, then
// returns HEAD to master.
func (r *mergeRig) addLocalBranch(t *testing.T, name string) {
	t.Helper()

	r.git(t, "switch", "-c", name)
	mergeWrite(t, r.dir, name+".txt", name+"\n")
	r.git(t, "add", name+".txt")
	r.git(t, "commit", "-m", "feat: "+name)
	r.git(t, "switch", "master")
}

// addOrigin wires a bare remote and pushes master to it.
func (r *mergeRig) addOrigin(t *testing.T) {
	t.Helper()

	r.originDir = t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", "--bare", "-b", "master", r.originDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	r.git(t, "remote", "add", "origin", r.originDir)
	r.git(t, "push", "-q", "origin", "master")
	r.rebuildClient(t)
}

// addOriginOnlyBranch creates a branch (off base) that exists only on origin.
func (r *mergeRig) addOriginOnlyBranch(t *testing.T, name, base string) {
	t.Helper()

	r.git(t, "switch", "-c", name, base)
	mergeWrite(t, r.dir, name+".txt", name+"\n")
	r.git(t, "add", name+".txt")
	r.git(t, "commit", "-m", "feat: "+name)
	r.git(t, "push", "-q", "origin", name)
	r.git(t, "switch", "master")
	r.git(t, "branch", "-D", name)
	r.rebuildClient(t)
}

func (r *mergeRig) deps(pushConfirm pushflow.ConfirmFunc) mergeDeps {
	return mergeDeps{client: r.client, cfg: r.cfg, pushConfirm: pushConfirm}
}

func mergeWrite(t *testing.T, dir, name, body string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func declinePush(context.Context, string) (bool, error) { return false, nil }
func acceptPush(context.Context, string) (bool, error)  { return true, nil }

func TestRunMerge_HappyPath_Squash(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:       SourceBranch{Name: "feature"},
		Strategy:     commit.MergeStrategySquash,
		Confirm:      true,
		Message:      []byte("chore: merge feature\n"),
		DeleteSource: false,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("commit landed on master", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merge feature" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
	t.Run("source kept when delete declined", func(t *testing.T) {
		if !rig.branchExists(t, "feature") {
			t.Fatal("feature branch was deleted despite decline")
		}
	})
}

func TestRunMerge_UnreachableRemote(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	rig.addOrigin(t)
	rig.git(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	rig.rebuildClient(t)
	before := rig.gitOut(t, "rev-parse", "master")
	newPrompter := func() *scriptedMergePrompter {
		// Squash never fetches on its own.
		return &scriptedMergePrompter{
			Source: SourceBranch{Name: "feature"}, Strategy: commit.MergeStrategySquash,
			Confirm: true, Message: []byte("chore: merge feature\n"),
		}
	}

	t.Run("branch merge is refused", func(t *testing.T) {
		if err := runMerge(t.Context(), rig.deps(declinePush), newPrompter()); !errors.Is(err, ErrRemoteUnreachable) {
			t.Fatalf("runMerge = %v, want ErrRemoteUnreachable", err)
		}
	})
	t.Run("m in the branch table is refused", func(t *testing.T) {
		rig.rebuildClient(t)
		err := runMergeSource(t.Context(), rig.deps(declinePush), newPrompter(), "master", SourceBranch{Name: "feature"})
		if !errors.Is(err, ErrRemoteUnreachable) {
			t.Fatalf("runMergeSource = %v, want ErrRemoteUnreachable", err)
		}
	})
	t.Run("nothing was merged", func(t *testing.T) {
		if got := rig.gitOut(t, "rev-parse", "master"); got != before {
			t.Errorf("master moved: %s -> %s", before, got)
		}
	})
}

func TestRunMerge_SourceBehindRemote(t *testing.T) {
	// The remote's feature holds one commit the local one lacks; diverged, the
	// local one also holds a commit of its own.
	for _, tc := range []struct {
		name     string
		diverged bool
		want     string
	}{
		{name: "behind", want: "git merge --ff-only origin/feature"},
		{name: "diverged", diverged: true, want: "git merge origin/feature"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newMergeRig(t)
			rig.addOrigin(t)
			rig.addLocalBranch(t, "feature")
			rig.git(t, "switch", "feature")
			rig.git(t, "commit", "--allow-empty", "-m", "feat: theirs")
			rig.git(t, "push", "-q", "origin", "feature")
			rig.git(t, "reset", "-q", "--hard", "HEAD~1")
			if tc.diverged {
				rig.git(t, "commit", "--allow-empty", "-m", "feat: mine")
			}
			rig.git(t, "switch", "master")
			rig.rebuildClient(t)
			before := rig.gitOut(t, "rev-parse", "master")
			p := &scriptedMergePrompter{
				Source: SourceBranch{Name: "feature"}, Strategy: commit.MergeStrategySquash,
				Confirm: true, Message: []byte("chore: merge feature\n"),
			}

			err := runMerge(t.Context(), rig.deps(declinePush), p)

			t.Run("the merge is refused", func(t *testing.T) {
				if !errors.Is(err, ErrRemoteMoved) {
					t.Fatalf("runMerge = %v, want ErrRemoteMoved", err)
				}
			})
			t.Run("nothing was merged", func(t *testing.T) {
				if got := rig.gitOut(t, "rev-parse", "master"); got != before {
					t.Errorf("master moved: %s -> %s", before, got)
				}
			})
			t.Run("the command to take the commits is printed", func(t *testing.T) {
				out := rig.stdout.String()
				if !strings.Contains(out, "origin/feature holds 1 commit(s)") || !strings.Contains(out, tc.want) {
					t.Errorf("stdout = %q", out)
				}
			})
		})
	}
}

func TestRunMerge_HappyPath_Classic(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "feature"},
		Strategy: commit.MergeStrategyClassic,
		Confirm:  true,
		Message:  []byte("chore: classic merge feature\n"),
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("merge commit landed on master", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: classic merge feature" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
}

func TestRunMerge_HappyPath_Rebase(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "feature"},
		Strategy: commit.MergeStrategyRebase,
		Confirm:  true,
		Message:  []byte("chore: rebase feature\n"),
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("master fast-forwarded to rebased commit", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: rebase feature" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
}

func TestRunMerge_DeletesSource(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:       SourceBranch{Name: "feature"},
		Strategy:     commit.MergeStrategySquash,
		Confirm:      true,
		Message:      []byte("chore: merge feature\n"),
		DeleteSource: true,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("source branch deleted", func(t *testing.T) {
		if rig.branchExists(t, "feature") {
			t.Fatal("feature branch should have been deleted")
		}
	})
	t.Run("delete was confirmed once", func(t *testing.T) {
		if p.ConfirmDeleteCalls != 1 {
			t.Fatalf("ConfirmDeleteCalls = %d, want 1", p.ConfirmDeleteCalls)
		}
	})
}

func TestRunMerge_RefusesIssueBranchSource(t *testing.T) {
	t.Run("local issue branch is refused", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addLocalBranch(t, "ABC-1@feat@add-thing")
		p := &scriptedMergePrompter{
			Source:   SourceBranch{Name: "ABC-1@feat@add-thing"},
			Strategy: commit.MergeStrategySquash,
			Confirm:  true,
			Message:  []byte("should not commit\n"),
		}

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if got := rig.stdout.String(); !strings.Contains(got, "git zf issue close") {
			t.Fatalf("stdout = %q, want redirect to issue close", got)
		}
		if p.PickStrategyCalls != 0 {
			t.Fatalf("strategy picked %d times, want 0 (refused before merge)", p.PickStrategyCalls)
		}
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Fatalf("master advanced to %q; refusal should not merge", got)
		}
	})

	t.Run("remote-only issue branch is refused without materializing", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addOrigin(t)
		rig.addOriginOnlyBranch(t, "ABC-2@feat@remote", "master")
		p := &scriptedMergePrompter{
			Source:   SourceBranch{Name: "ABC-2@feat@remote", RemoteOnly: true},
			Strategy: commit.MergeStrategySquash,
			Confirm:  true,
			Message:  []byte("should not commit\n"),
		}

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if got := rig.stdout.String(); !strings.Contains(got, "git zf issue close") {
			t.Fatalf("stdout = %q, want redirect to issue close", got)
		}
		if rig.branchExists(t, "ABC-2@feat@remote") {
			t.Fatal("remote-only issue branch was materialized; refusal must happen before materialize")
		}
	})

	t.Run("a plain-named branch tracked in progress is refused", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addLocalBranch(t, "login-work")
		branchtest.SeedAs(t, rig.client, "L1",
			branch.Op{Branch: "login-work", BranchType: "feat"}, branch.StatusInProgress)
		p := &scriptedMergePrompter{
			Source:   SourceBranch{Name: "login-work"},
			Strategy: commit.MergeStrategySquash,
			Confirm:  true,
			Message:  []byte("should not commit\n"),
		}

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if got := rig.stdout.String(); !strings.Contains(got, "git zf issue close") || !strings.Contains(got, "L1") {
			t.Errorf("stdout = %q, want redirect to issue close naming L1", got)
		}
		if p.PickStrategyCalls != 0 {
			t.Errorf("strategy picked %d times, want 0", p.PickStrategyCalls)
		}
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Errorf("master advanced to %q; refusal should not merge", got)
		}
	})

	t.Run("a plain-named branch another clone tracked is refused: the chains are fetched", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addOrigin(t)
		rig.addLocalBranch(t, "login-work")
		branchtest.SeedAs(t, rig.client, "L1",
			branch.Op{Branch: "login-work", BranchType: "feat"}, branch.StatusInProgress)
		if err := branch.Push(t.Context(), rig.client, "L1"); err != nil {
			t.Fatalf("push the chain: %v", err)
		}
		// This clone has not fetched the chain yet.
		rig.git(t, "update-ref", "-d", "refs/zf/branches/L1")
		rig.git(t, "update-ref", "-d", "refs/remotes/origin/zf/branches/L1")
		p := &scriptedMergePrompter{
			Source:   SourceBranch{Name: "login-work"},
			Strategy: commit.MergeStrategySquash,
			Confirm:  true,
			Message:  []byte("should not commit\n"),
		}

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if got := rig.stdout.String(); !strings.Contains(got, "git zf issue close") {
			t.Errorf("stdout = %q, want redirect to issue close", got)
		}
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Errorf("master advanced to %q; refusal should not merge", got)
		}
	})

	t.Run("a plain branch reusing the name of a merged record is merged", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addLocalBranch(t, "login-work")
		branchtest.SeedAs(t, rig.client, "L1",
			branch.Op{Branch: "login-work", BranchType: "feat"}, branch.StatusMerged)
		p := &scriptedMergePrompter{
			Source:   SourceBranch{Name: "login-work"},
			Strategy: commit.MergeStrategySquash,
			Confirm:  true,
			Message:  []byte("feat: login work\n"),
		}

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if p.PickStrategyCalls != 1 {
			t.Errorf("strategy picked %d times, want 1", p.PickStrategyCalls)
		}
		if got := rig.headSubject(t, "master"); got != "feat: login work" {
			t.Errorf("master = %q, want the merge", got)
		}
	})
}

func TestRunMerge_DetachedHead_Errors(t *testing.T) {
	rig := newMergeRig(t)
	rig.git(t, "checkout", "--detach")
	p := &scriptedMergePrompter{}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("returns an error about checking out a branch", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "checkout a branch") {
			t.Fatalf("err = %v, want a 'checkout a branch' error", err)
		}
	})
}

func TestRunMerge_NoOtherBranches(t *testing.T) {
	rig := newMergeRig(t)
	p := &scriptedMergePrompter{}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("prints the no-branches message", func(t *testing.T) {
		if got := rig.stdout.String(); !strings.Contains(got, "No other branches to merge") {
			t.Fatalf("stdout = %q", got)
		}
	})
	t.Run("never opened the source picker", func(t *testing.T) {
		if p.PickSourceCalls != 0 {
			t.Fatalf("PickSourceCalls = %d, want 0", p.PickSourceCalls)
		}
	})
}

func TestRunMerge_AbortAtConfirm(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "feature"},
		Strategy: commit.MergeStrategySquash,
		Confirm:  false,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("prints Aborted and leaves master unchanged", func(t *testing.T) {
		if got := rig.stdout.String(); !strings.Contains(got, "Aborted.") {
			t.Fatalf("stdout = %q, want 'Aborted.'", got)
		}
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Fatalf("master advanced to %q on abort", got)
		}
	})
}

func TestRunMerge_RemoteOnlySource_Materializes(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "spike", "master")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "spike", RemoteOnly: true},
		Strategy: commit.MergeStrategySquash,
		Confirm:  true,
		Message:  []byte("chore: merge spike\n"),
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("commit landed on master", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merge spike" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
	t.Run("remote-only source was materialized locally", func(t *testing.T) {
		if !rig.branchExists(t, "spike") {
			t.Fatal("spike should have been materialized as a local branch")
		}
	})
}

func TestRunMerge_RemoteOnlySource_AbortRollsBackMaterialized(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "spike", "master")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "spike", RemoteOnly: true},
		Strategy: commit.MergeStrategySquash,
		Confirm:  false, // decline at confirm → engine aborts before committing
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("prints Aborted", func(t *testing.T) {
		if got := rig.stdout.String(); !strings.Contains(got, "Aborted.") {
			t.Fatalf("stdout = %q, want 'Aborted.'", got)
		}
	})
	t.Run("materialized branch rolled back (no orphan)", func(t *testing.T) {
		if rig.branchExists(t, "spike") {
			t.Fatal("materialized spike should have been rolled back on abort")
		}
	})
}

// A rebase whose commit cannot land on the target merged nothing: the merge
// fails and the branch materialized for it is removed, as on any abort. The
// hook reports the first checkout of master (the fast-forward's) as failed.
func TestRunMerge_RemoteOnlyRebase_FailedFastForwardRollsBackMaterialized(t *testing.T) {
	// The rollback leaves the materialized branch for the target: it must
	// not need a base branch that is a local one.
	for _, base := range []string{"master", "gone"} {
		t.Run("branch.base = "+base, func(t *testing.T) {
			rig := newMergeRig(t)
			rig.addOrigin(t)
			rig.addOriginOnlyBranch(t, "spike", "master")
			rig.cfg.Branch.Base = base
			masterTip := rig.gitOut(t, "rev-parse", "master")
			hooks := filepath.Join(rig.dir, ".git", "hooks")
			if err := os.MkdirAll(hooks, 0o750); err != nil {
				t.Fatal(err)
			}
			body := "#!/bin/sh\n[ \"$(git symbolic-ref --short HEAD)\" != master ] || [ -e .git/ff-failed ] || " +
				"{ touch .git/ff-failed; exit 1; }\n"
			//nolint:gosec // a hook must be executable
			if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			rig.git(t, "config", "--local", "core.hooksPath", ".git/hooks")
			p := &scriptedMergePrompter{
				Source:   SourceBranch{Name: "spike", RemoteOnly: true},
				Strategy: commit.MergeStrategyRebase,
				Confirm:  true,
				Message:  []byte("feat: spike\n"),
			}

			err := runMerge(t.Context(), rig.deps(declinePush), p)

			t.Run("the merge fails saying nothing was merged", func(t *testing.T) {
				if err == nil || !strings.Contains(err.Error(), "nothing was merged") {
					t.Fatalf("runMerge = %v", err)
				}
			})
			t.Run("master untouched", func(t *testing.T) {
				if got := rig.gitOut(t, "rev-parse", "master"); got != masterTip {
					t.Fatalf("master = %s, want %s", got, masterTip)
				}
			})
			t.Run("materialized branch removed", func(t *testing.T) {
				if rig.branchExists(t, "spike") {
					t.Fatal("materialized spike should have been removed")
				}
			})
		})
	}
}

// The rollback of a materialized source leaves HEAD on the target, also when
// the base branch is another local branch.
func TestRunMerge_RemoteOnlyRebase_RollbackLandsOnTarget(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "spike", "master")
	rig.addLocalBranch(t, "epic")
	rig.git(t, "push", "-q", "origin", "epic")
	hooks := filepath.Join(rig.dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}
	// The first checkout of epic, the fast-forward's, fails.
	body := "#!/bin/sh\n[ \"$(git symbolic-ref --short HEAD)\" != epic ] || [ -e .git/ff-failed ] || " +
		"{ touch .git/ff-failed; exit 1; }\n"
	//nolint:gosec // a hook must be executable
	if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	rig.git(t, "config", "--local", "core.hooksPath", ".git/hooks")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "spike", RemoteOnly: true},
		Target:   "epic",
		Strategy: commit.MergeStrategyRebase,
		Confirm:  true,
		Message:  []byte("feat: spike\n"),
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("the merge fails saying nothing was merged", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "nothing was merged") {
			t.Fatalf("runMerge = %v", err)
		}
	})
	t.Run("materialized branch removed", func(t *testing.T) {
		if rig.branchExists(t, "spike") {
			t.Fatal("materialized spike should have been removed")
		}
	})
	t.Run("HEAD is on the target, not on the base branch", func(t *testing.T) {
		if got := rig.head(t); got != "epic" {
			t.Fatalf("HEAD on %q, want epic", got)
		}
	})
}

func TestRunMerge_DeletesRemoteSourceBranch(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	// A branch present both locally and on origin.
	rig.addLocalBranch(t, "feature")
	rig.git(t, "push", "-q", "origin", "feature")
	rig.rebuildClient(t)

	p := &scriptedMergePrompter{
		Source:       SourceBranch{Name: "feature"},
		Strategy:     commit.MergeStrategySquash,
		Confirm:      true,
		Message:      []byte("chore: merge feature\n"),
		DeleteSource: true,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("local source deleted", func(t *testing.T) {
		if rig.branchExists(t, "feature") {
			t.Fatal("local feature should have been deleted")
		}
	})
	t.Run("remote source deleted", func(t *testing.T) {
		if out := rig.gitOut(t, "ls-remote", "origin", "refs/heads/feature"); out != "" {
			t.Fatalf("origin still has feature: %q", out)
		}
	})
}

func TestRunMerge_ProposesPush(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addLocalBranch(t, "feature")
	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "feature"},
		Strategy: commit.MergeStrategySquash,
		Confirm:  true,
		Message:  []byte("chore: merge feature\n"),
	}

	err := runMerge(t.Context(), rig.deps(acceptPush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("origin master advanced to the merged tip", func(t *testing.T) {
		local := rig.gitOut(t, "rev-parse", "master")
		remote := rig.gitOut(t, "ls-remote", "origin", "refs/heads/master")
		if !strings.HasPrefix(remote, local) {
			t.Fatalf("origin master = %q, want it to start with local master %q", remote, local)
		}
	})
}

// A local master with commits origin/master lacks cannot fast-forward to the
// rebased commit: the merge refuses before committing and, the source having
// been materialized for nothing, removes it again.
func TestRunMerge_RemoteOnlyRebase_LocalMasterAheadRefuses(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t) // origin/master = init
	// spike is based on origin/master and lives only on origin.
	rig.addOriginOnlyBranch(t, "spike", "origin/master")
	mergeWrite(t, rig.dir, "local.txt", "local\n")
	rig.git(t, "add", "local.txt")
	rig.git(t, "commit", "-m", "chore: local-only master commit")
	rig.rebuildClient(t)

	p := &scriptedMergePrompter{
		Source:   SourceBranch{Name: "spike", RemoteOnly: true},
		Strategy: commit.MergeStrategyRebase,
		Confirm:  true,
		Message:  []byte("chore: rebase spike\n"),
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("the merge fails naming the push to make", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "git push origin master") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("the materialized branch is rolled back", func(t *testing.T) {
		if rig.branchExists(t, "spike") {
			t.Fatal("spike still exists; a refused merge must remove the materialized branch")
		}
	})
	t.Run("local master is unchanged", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: local-only master commit" {
			t.Fatalf("master HEAD = %q, want it unchanged", got)
		}
	})
}

// addWorktreeBranch creates name one commit ahead of base, checked out in a
// linked worktree, and returns the worktree path.
func (r *mergeRig) addWorktreeBranch(t *testing.T, name, base string) string {
	t.Helper()

	wt := filepath.Join(t.TempDir(), "repo--"+name)
	r.git(t, "worktree", "add", "-q", "-b", name, wt, base)
	mergeWrite(t, wt, name+".txt", name+"\n")
	if out, err := exec.CommandContext(t.Context(), "git", "-C", wt, "add", name+".txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), "git", "-C", wt, "commit", "-m", "feat: "+name).CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	r.rebuildClient(t)

	return wt
}

func TestRunMerge_SourceInWorktree(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	wt := rig.addWorktreeBranch(t, "feature", "master")
	rig.git(t, "push", "-q", "origin", "feature")
	rig.rebuildClient(t)

	p := &scriptedMergePrompter{
		Source:         SourceBranch{Name: "feature"},
		Strategy:       commit.MergeStrategyRebase,
		Confirm:        true,
		Message:        []byte("chore: merge feature\n"),
		RemoveWorktree: true,
		DeleteSource:   true,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("master carries the merge commit", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merge feature" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
	t.Run("remove prompt asked once", func(t *testing.T) {
		if p.RemoveWorktreeCalls != 1 {
			t.Fatalf("RemoveWorktreeCalls = %d", p.RemoveWorktreeCalls)
		}
	})
	t.Run("worktree removed", func(t *testing.T) {
		if _, statErr := os.Stat(wt); !os.IsNotExist(statErr) {
			t.Fatalf("worktree still present: %v", statErr)
		}
	})
	t.Run("local source deleted", func(t *testing.T) {
		if rig.branchExists(t, "feature") {
			t.Fatal("local feature should have been deleted")
		}
	})
	t.Run("remote source deleted", func(t *testing.T) {
		if out := rig.gitOut(t, "ls-remote", "origin", "refs/heads/feature"); out != "" {
			t.Fatalf("origin still has feature: %q", out)
		}
	})
}

func TestRunMerge_SourceInWorktree_DeclinedRemovalKeepsLocalBranch(t *testing.T) {
	rig := newMergeRig(t)
	wt := rig.addWorktreeBranch(t, "feature", "master")

	p := &scriptedMergePrompter{
		Source:         SourceBranch{Name: "feature"},
		Strategy:       commit.MergeStrategySquash,
		Confirm:        true,
		Message:        []byte("chore: merge feature\n"),
		RemoveWorktree: false,
		DeleteSource:   true,
	}

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("worktree kept", func(t *testing.T) {
		if _, statErr := os.Stat(wt); statErr != nil {
			t.Fatalf("worktree missing: %v", statErr)
		}
	})
	t.Run("local source kept with a warning", func(t *testing.T) {
		if !rig.branchExists(t, "feature") {
			t.Fatal("feature should still exist (held by its worktree)")
		}
		if !strings.Contains(rig.stderr.String(), "still checked out in its worktree") {
			t.Fatalf("stderr = %q", rig.stderr.String())
		}
	})
}

// branch merge typed inside a linked worktree, with a source the MAIN tree
// holds: git refuses to check that source out in the worktree, so the engine
// must act on the main tree for the source side (Rebase) and leave the main
// tree in place afterwards.
func TestRunMerge_SourceHeldByMainTree_FromWorktree(t *testing.T) {
	rig := newMergeRig(t)
	wt := rig.addWorktreeBranch(t, "feature", "master")
	// Advance master in the main tree so it has something to merge.
	mergeWrite(t, rig.dir, "master.txt", "master\n")
	rig.git(t, "add", "master.txt")
	rig.git(t, "commit", "-q", "-m", "chore: master work")

	wtClient, err := git.NewClientAt(&pkg.IO{In: bytes.NewReader(nil), Out: rig.stdout, Err: rig.stderr}, wt)
	if err != nil {
		t.Fatalf("git.NewClientAt(worktree): %v", err)
	}
	d := mergeDeps{client: wtClient, cfg: rig.cfg, pushConfirm: declinePush}

	p := &scriptedMergePrompter{
		Source:         SourceBranch{Name: "master"},
		Strategy:       commit.MergeStrategyRebase,
		Confirm:        true,
		Message:        []byte("chore: merge master into feature\n"),
		RemoveWorktree: true,
		DeleteSource:   false,
	}

	err = runMerge(t.Context(), d, p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("feature (the current branch in the worktree) carries the merge commit", func(t *testing.T) {
		if got := rig.headSubject(t, "feature"); got != "chore: merge master into feature" {
			t.Fatalf("feature HEAD subject = %q", got)
		}
	})
	t.Run("feature contains master's work", func(t *testing.T) {
		if out := rig.gitOut(t, "show", "feature:master.txt"); out != "master" {
			t.Fatalf("feature:master.txt = %q", out)
		}
	})
	t.Run("remove prompt never asked for the main tree", func(t *testing.T) {
		if p.RemoveWorktreeCalls != 0 {
			t.Fatalf("RemoveWorktreeCalls = %d, want 0", p.RemoveWorktreeCalls)
		}
	})
	t.Run("main tree still present and on master", func(t *testing.T) {
		if got := rig.gitOut(t, "rev-parse", "--abbrev-ref", "HEAD"); got != "master" {
			t.Fatalf("main tree HEAD = %q", got)
		}
	})
}

func TestRunMerge_PullRequest(t *testing.T) {
	r := newMergeRig(t)
	r.addOrigin(t)
	r.addLocalBranch(t, "feat-x")
	r.git(t, "push", "-q", "origin", "feat-x")
	r.git(t, "push", "-q", "origin", "feat-x:master") // the forge merged
	ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "3", URL: "fake://pr/3", Head: "feat-x", Base: "master"}}}
	d := r.deps(declinePush)
	d.tracker = ft
	p := &scriptedMergePrompter{Source: SourceBranch{Name: "feat-x"}, Strategy: commit.MergeStrategyRebase, Confirm: true}
	head := r.gitOut(t, "rev-parse", "feat-x")

	err := runMerge(t.Context(), d, p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("the forge merged the local tip with the picked strategy", func(t *testing.T) {
		want := fake.Merge{Number: "3", Method: tracker.MergeMethodRebase, Head: head}
		if len(ft.RecordedMerges) != 1 || ft.RecordedMerges[0] != want {
			t.Errorf("RecordedMerges = %+v, want [%+v]", ft.RecordedMerges, want)
		}
	})
	t.Run("master is the forge's", func(t *testing.T) {
		if got := r.headSubject(t, "master"); got != "feat: feat-x" {
			t.Errorf("master head = %q", got)
		}
	})
	t.Run("the closing line names the pull request", func(t *testing.T) {
		if !strings.Contains(r.stdout.String(), "pull request #3") {
			t.Errorf("stdout %q", r.stdout.String())
		}
	})
}

func TestRunMerge_PullRequest_BaseIsNotTheCurrentBranch(t *testing.T) {
	r := newMergeRig(t)
	r.addOrigin(t)
	r.addLocalBranch(t, "feat-x")
	r.git(t, "push", "-q", "origin", "feat-x")
	ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "3", Head: "feat-x", Base: "develop"}}}
	d := r.deps(declinePush)
	d.tracker = ft

	err := runMerge(t.Context(), d, &scriptedMergePrompter{Source: SourceBranch{Name: "feat-x"}, Strategy: commit.MergeStrategyRebase, Confirm: true})

	t.Run("refused: the pull request targets another branch", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "develop") || len(ft.RecordedMerges) != 0 {
			t.Errorf("err %v, merges %+v", err, ft.RecordedMerges)
		}
	})
	t.Run("the error names the target, which may not be the current branch", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), `targets "develop", not "master"`) {
			t.Errorf("err %v", err)
		}
	})
}

func TestRunMergeSource_SkipsThePicker(t *testing.T) {
	t.Run("merges the given source without PickSource", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addLocalBranch(t, "feature")
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: true, Message: []byte("chore: merge feature\n")}

		err := runMergeSource(t.Context(), rig.deps(declinePush), p, "master", SourceBranch{Name: "feature"})
		if err != nil {
			t.Fatalf("runMergeSource: %v", err)
		}
		if got := rig.headSubject(t, "master"); got != "chore: merge feature" || p.PickSourceCalls != 0 {
			t.Errorf("master HEAD = %q, PickSource called %d times", got, p.PickSourceCalls)
		}
		if p.PickTargetCalls != 0 {
			t.Errorf("PickTarget called %d times: no target picker without mergeDeps.pickTarget", p.PickTargetCalls)
		}
	})
	t.Run("refuses an issue branch source", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.addLocalBranch(t, "7@feat@x")
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: true, Message: []byte("no\n")}

		err := runMergeSource(t.Context(), rig.deps(declinePush), p, "master", SourceBranch{Name: "7@feat@x"})
		if err != nil || !strings.Contains(rig.stdout.String(), "issue close") || rig.headSubject(t, "master") != "chore: init" {
			t.Errorf("err = %v, stdout = %q, master = %q", err, rig.stdout.String(), rig.headSubject(t, "master"))
		}
	})
}

// head is the branch HEAD is on.
func (r *mergeRig) head(t *testing.T) string {
	t.Helper()

	return r.gitOut(t, "symbolic-ref", "--short", "HEAD")
}

// commitAt commits a file of its own on the branch name, dated unix, and
// returns to the branch it started on: the commits of one test share a
// second, and the pickers order by committer date.
func (r *mergeRig) commitAt(t *testing.T, name string, unix int64) {
	t.Helper()

	start := r.head(t)
	r.git(t, "switch", "-q", name)
	file := strings.NewReplacer("/", "-", "@", "-").Replace(name) + "-" + strconv.FormatInt(unix, 10) + ".txt"
	mergeWrite(t, r.dir, file, name+"\n")
	r.git(t, "add", file)
	cmd := exec.CommandContext(t.Context(), "git", "commit", "-q", "-m", "chore: "+name)
	cmd.Dir = r.dir
	cmd.Env = append(cmd.Environ(), "GIT_COMMITTER_DATE=@"+strconv.FormatInt(unix, 10)+" +0000")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit on %s: %v\n%s", name, err, out)
	}
	r.git(t, "switch", "-q", start)
}

// branchAt creates the branch name at from, with one commit dated unix.
func (r *mergeRig) branchAt(t *testing.T, name, from string, unix int64) {
	t.Helper()

	r.git(t, "branch", name, from)
	r.commitAt(t, name, unix)
}

// originOnlyAt is branchAt for a branch left on the remote alone.
func (r *mergeRig) originOnlyAt(t *testing.T, name string, unix int64) {
	t.Helper()

	r.branchAt(t, name, "master", unix)
	r.git(t, "push", "-q", "origin", name)
	r.git(t, "branch", "-D", name)
}

// squashOf is the usual script: source merged by a squash, confirmed.
func squashOf(source SourceBranch) *scriptedMergePrompter {
	return &scriptedMergePrompter{
		Source: source, Strategy: commit.MergeStrategySquash, Confirm: true, Message: []byte("chore: merged\n"),
	}
}

func TestRunMerge_SourceList(t *testing.T) {
	rig := newMergeRig(t)
	rig.commitAt(t, "master", 100)
	rig.addOrigin(t)
	rig.branchAt(t, "old", "master", 200)
	rig.branchAt(t, "new", "master", 300)
	// The remote's new is newer than the local one.
	rig.commitAt(t, "new", 500)
	rig.git(t, "push", "-q", "origin", "new")
	rig.git(t, "branch", "-f", "new", "new~1")
	rig.originOnlyAt(t, "r-old", 250)
	rig.originOnlyAt(t, "r-new", 400)
	rig.rebuildClient(t)
	p := squashOf(SourceBranch{Name: "old"})

	if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
		t.Fatalf("runMerge: %v", err)
	}

	t.Run("locals newest first, then the remote-only ones", func(t *testing.T) {
		want := []SourceBranch{
			{Name: "new"}, {Name: "old"}, {Name: "master"},
			{Name: "r-new", RemoteOnly: true}, {Name: "r-old", RemoteOnly: true},
		}
		if !slices.Equal(p.SourcesOffered, want) {
			t.Fatalf("sources = %+v, want %+v", p.SourcesOffered, want)
		}
	})
	t.Run("a remote branch with a local one is listed once, as local", func(t *testing.T) {
		var found []SourceBranch
		for _, s := range p.SourcesOffered {
			if s.Name == "new" {
				found = append(found, s)
			}
		}
		if len(found) != 1 || found[0].RemoteOnly {
			t.Fatalf("new is listed as %+v, want once and local", found)
		}
	})
	t.Run("the cursor starts on the current branch", func(t *testing.T) {
		if p.SourceCursor != "master" {
			t.Fatalf("source cursor = %q, want master", p.SourceCursor)
		}
	})
}

func TestRunMerge_TargetList(t *testing.T) {
	t.Run("another source: the source is left out, newest first, cursor on the current branch", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.commitAt(t, "master", 100)
		rig.branchAt(t, "old", "master", 200)
		rig.branchAt(t, "new", "master", 300)
		p := squashOf(SourceBranch{Name: "old"})

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if want := []string{"new", "master"}; !slices.Equal(p.TargetsOffered, want) {
			t.Errorf("targets = %v, want %v", p.TargetsOffered, want)
		}
		if p.TargetCursor != "master" {
			t.Errorf("target cursor = %q, want master", p.TargetCursor)
		}
	})

	t.Run("the current branch as the source: cursor on the closest branch", func(t *testing.T) {
		rig := newMergeRig(t)
		rig.commitAt(t, "master", 100)
		rig.branchAt(t, "epic", "master", 200)
		rig.commitAt(t, "epic", 300)
		rig.branchAt(t, "feature", "epic", 400)
		rig.branchAt(t, "side", "master", 500)
		rig.git(t, "switch", "-q", "feature")
		p := squashOf(SourceBranch{Name: "feature"})

		if err := runMerge(t.Context(), rig.deps(declinePush), p); err != nil {
			t.Fatalf("runMerge: %v", err)
		}

		if want := []string{"side", "epic", "master"}; !slices.Equal(p.TargetsOffered, want) {
			t.Errorf("targets = %v, want %v (no feature)", p.TargetsOffered, want)
		}
		if p.TargetCursor != "epic" {
			t.Errorf("target cursor = %q, want epic", p.TargetCursor)
		}
	})
}

func TestRunMerge_IntoAnotherTarget(t *testing.T) {
	rig := newMergeRig(t)
	rig.addLocalBranch(t, "feature")
	rig.git(t, "switch", "-q", "feature")
	p := squashOf(SourceBranch{Name: "feature"})
	p.Target, p.DeleteSource = "master", true
	var headAtConfirm, targetAtConfirm string
	p.OnConfirm = func(_, target string) { headAtConfirm, targetAtConfirm = rig.head(t), target }

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("HEAD had not moved when the merge was confirmed", func(t *testing.T) {
		if headAtConfirm != "feature" || targetAtConfirm != "master" {
			t.Fatalf("at the confirm: HEAD on %q, target %q; want feature, master", headAtConfirm, targetAtConfirm)
		}
	})
	t.Run("the commit landed on master", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merged" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
	t.Run("the user is left on the target", func(t *testing.T) {
		if got := rig.head(t); got != "master" {
			t.Fatalf("HEAD on %q, want master", got)
		}
	})
	t.Run("the closing line names the target", func(t *testing.T) {
		if got := rig.stdout.String(); !strings.Contains(got, `merged into "master"`) {
			t.Fatalf("stdout = %q", got)
		}
	})
	t.Run("the source the user stood on is deleted", func(t *testing.T) {
		if rig.branchExists(t, "feature") {
			t.Fatal("feature still exists")
		}
	})
}

func TestRunMerge_SourceRefused_NoTargetAsked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		source  string
		seed    func(t *testing.T, rig *mergeRig)
		wantErr error
	}{
		{
			name: "a git-zf name", source: "7@feat@x",
			seed: func(t *testing.T, rig *mergeRig) {
				t.Helper()
				rig.addLocalBranch(t, "7@feat@x")
			},
		},
		{
			name: "a free name tracked in progress", source: "login-work",
			seed: func(t *testing.T, rig *mergeRig) {
				t.Helper()
				rig.addLocalBranch(t, "login-work")
				branchtest.SeedAs(t, rig.client, "L1",
					branch.Op{Branch: "login-work", BranchType: "feat"}, branch.StatusInProgress)
			},
		},
		{
			name: "a source behind its remote", source: "feature", wantErr: ErrRemoteMoved,
			seed: func(t *testing.T, rig *mergeRig) {
				t.Helper()
				rig.addOrigin(t)
				rig.addLocalBranch(t, "feature")
				rig.commitAt(t, "feature", 500)
				rig.git(t, "push", "-q", "origin", "feature")
				rig.git(t, "branch", "-f", "feature", "feature~1")
				rig.rebuildClient(t)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newMergeRig(t)
			tc.seed(t, rig)
			rig.git(t, "switch", "-q", "-c", "work")
			master, work := rig.gitOut(t, "rev-parse", "master"), rig.gitOut(t, "rev-parse", "work")
			p := squashOf(SourceBranch{Name: tc.source})

			err := runMerge(t.Context(), rig.deps(declinePush), p)

			t.Run("the refusal", func(t *testing.T) {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("runMerge = %v, want %v", err, tc.wantErr)
				}
			})
			t.Run("no target was asked", func(t *testing.T) {
				if p.PickTargetCalls != 0 {
					t.Fatalf("PickTargetCalls = %d, want 0", p.PickTargetCalls)
				}
			})
			t.Run("HEAD is still on the starting branch", func(t *testing.T) {
				if got := rig.head(t); got != "work" {
					t.Fatalf("HEAD on %q, want work", got)
				}
			})
			t.Run("nothing was merged", func(t *testing.T) {
				if got := rig.gitOut(t, "rev-parse", "master"); got != master {
					t.Errorf("master moved: %s -> %s", master, got)
				}
				if got := rig.gitOut(t, "rev-parse", "work"); got != work {
					t.Errorf("work moved: %s -> %s", work, got)
				}
			})
		})
	}
}

func TestRunMerge_StaysPut(t *testing.T) {
	// Started on feature, which is merged into master.
	newRig := func(t *testing.T) (*mergeRig, *scriptedMergePrompter, string) {
		t.Helper()

		rig := newMergeRig(t)
		rig.addLocalBranch(t, "feature")
		rig.git(t, "switch", "-q", "feature")
		p := squashOf(SourceBranch{Name: "feature"})
		p.Target = "master"

		return rig, p, rig.gitOut(t, "rev-parse", "master")
	}

	t.Run("a declined confirm", func(t *testing.T) {
		rig, p, master := newRig(t)
		p.Confirm = false

		err := runMerge(t.Context(), rig.deps(declinePush), p)

		t.Run("prints Aborted", func(t *testing.T) {
			if err != nil || !strings.Contains(rig.stdout.String(), "Aborted.") {
				t.Fatalf("err = %v, stdout = %q", err, rig.stdout.String())
			}
		})
		t.Run("HEAD is still on the starting branch", func(t *testing.T) {
			if got := rig.head(t); got != "feature" {
				t.Fatalf("HEAD on %q, want feature", got)
			}
		})
		t.Run("nothing was merged", func(t *testing.T) {
			if got := rig.gitOut(t, "rev-parse", "master"); got != master {
				t.Fatalf("master moved: %s -> %s", master, got)
			}
		})
	})

	t.Run("a target held by another worktree", func(t *testing.T) {
		rig, p, master := newRig(t)
		wt := filepath.Join(t.TempDir(), "held")
		rig.git(t, "worktree", "add", "-q", wt, "master")

		err := runMerge(t.Context(), rig.deps(declinePush), p)

		t.Run("the error names the worktree", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "checked out in the worktree") ||
				!strings.Contains(err.Error(), "held") {
				t.Fatalf("err = %v, want the worktree holding master", err)
			}
		})
		t.Run("HEAD is still on the starting branch", func(t *testing.T) {
			if got := rig.head(t); got != "feature" {
				t.Fatalf("HEAD on %q, want feature", got)
			}
		})
		t.Run("nothing was merged", func(t *testing.T) {
			if got := rig.gitOut(t, "rev-parse", "master"); got != master {
				t.Fatalf("master moved: %s -> %s", master, got)
			}
		})
	})

	t.Run("a conflict found by the dry run", func(t *testing.T) {
		rig, p, _ := newRig(t)
		rig.git(t, "switch", "-q", "master")
		mergeWrite(t, rig.dir, "feature.txt", "master\n")
		rig.git(t, "add", "feature.txt")
		rig.git(t, "commit", "-q", "-m", "feat: the same file")
		master := rig.gitOut(t, "rev-parse", "master")
		rig.git(t, "switch", "-q", "feature")

		err := runMerge(t.Context(), rig.deps(declinePush), p)

		t.Run("the merge is refused before the strategy is asked", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "conflict") || p.PickStrategyCalls != 0 {
				t.Fatalf("err = %v, PickStrategyCalls = %d", err, p.PickStrategyCalls)
			}
		})
		t.Run("HEAD is still on the starting branch", func(t *testing.T) {
			if got := rig.head(t); got != "feature" {
				t.Fatalf("HEAD on %q, want feature", got)
			}
		})
		t.Run("nothing was merged", func(t *testing.T) {
			if got := rig.gitOut(t, "rev-parse", "master"); got != master {
				t.Fatalf("master moved: %s -> %s", master, got)
			}
		})
	})
}

func TestRunMerge_OneLocalAndOneRemoteOnly(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "feat-r", "master")
	p := squashOf(SourceBranch{}) // the first offered

	err := runMerge(t.Context(), rig.deps(declinePush), p)
	if err != nil {
		t.Fatalf("runMerge: %v", err)
	}

	t.Run("the remote-only branch is the only source", func(t *testing.T) {
		if want := []SourceBranch{{Name: "feat-r", RemoteOnly: true}}; !slices.Equal(p.SourcesOffered, want) {
			t.Fatalf("sources = %+v, want %+v", p.SourcesOffered, want)
		}
	})
	t.Run("the source cursor is the first line", func(t *testing.T) {
		if p.SourceCursor != "feat-r" {
			t.Fatalf("source cursor = %q, want feat-r", p.SourceCursor)
		}
	})
	t.Run("the local branch is the only target", func(t *testing.T) {
		if want := []string{"master"}; !slices.Equal(p.TargetsOffered, want) {
			t.Fatalf("targets = %v, want %v", p.TargetsOffered, want)
		}
	})
	t.Run("it merged into master", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merged" {
			t.Fatalf("master HEAD = %q", got)
		}
	})
}

func TestRunMerge_NoLocalTarget(t *testing.T) {
	origin := newMergeRig(t)
	origin.addOrigin(t)
	origin.addOriginOnlyBranch(t, "feat-r", "master")
	// A second clone with no commit: no local branch at all.
	rig := &mergeRig{dir: t.TempDir(), stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, cfg: origin.cfg}
	rig.git(t, "init", "-q", "-b", "empty")
	rig.git(t, "remote", "add", "origin", origin.originDir)
	rig.git(t, "fetch", "-q", "origin")
	rig.rebuildClient(t)
	p := squashOf(SourceBranch{Name: "feat-r", RemoteOnly: true})

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("the error names the source", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), `no local branch to merge "feat-r" into`) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no target picker opened", func(t *testing.T) {
		if p.PickTargetCalls != 0 {
			t.Fatalf("PickTargetCalls = %d, want 0", p.PickTargetCalls)
		}
	})
	t.Run("the source was not materialized", func(t *testing.T) {
		if rig.branchExists(t, "feat-r") {
			t.Fatal("refs/heads/feat-r exists")
		}
	})
}

func TestRunMerge_NoBaseToDetect(t *testing.T) {
	rig := newMergeRig(t)
	rig.git(t, "branch", "-m", "trunk")
	rig.git(t, "branch", "other")
	rig.branchAt(t, "feature", "trunk", 500)
	rig.git(t, "switch", "-q", "feature")
	rig.cfg.Branch.Base = ""
	rig.rebuildClient(t)
	p := squashOf(SourceBranch{Name: "feature"})

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runMerge: %v", err)
		}
	})
	t.Run("the target picker opened", func(t *testing.T) {
		if p.PickTargetCalls != 1 {
			t.Fatalf("PickTargetCalls = %d, want 1", p.PickTargetCalls)
		}
	})
	t.Run("the cursor is a listed branch", func(t *testing.T) {
		if !slices.Contains(p.TargetsOffered, p.TargetCursor) {
			t.Fatalf("cursor %q is not in %v", p.TargetCursor, p.TargetsOffered)
		}
	})
}

func TestRunMerge_OrphanCurrentBranch(t *testing.T) {
	rig := newMergeRig(t)
	rig.commitAt(t, "master", 100)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "lone", "master")
	rig.branchAt(t, "feature", "master", 200)
	rig.branchAt(t, "other", "master", 300)
	// The current branch has no local ref, and the remote has one of its name.
	rig.git(t, "switch", "-q", "--orphan", "lone")
	rig.rebuildClient(t)
	p := squashOf(SourceBranch{Name: "feature"})
	p.TargetErr = huh.ErrUserAborted

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("the source cursor is the first line", func(t *testing.T) {
		if len(p.SourcesOffered) == 0 || p.SourceCursor != p.SourcesOffered[0].Name || p.SourceCursor != "other" {
			t.Fatalf("source cursor = %q, sources = %+v; want the first line, other", p.SourceCursor, p.SourcesOffered)
		}
	})
	t.Run("a remote branch named as the current one is not offered", func(t *testing.T) {
		for _, s := range p.SourcesOffered {
			if s.Name == "lone" {
				t.Fatalf("lone is offered: %+v", p.SourcesOffered)
			}
		}
	})
	t.Run("the target cursor is the first line", func(t *testing.T) {
		if want := []string{"other", "master"}; !slices.Equal(p.TargetsOffered, want) || p.TargetCursor != "other" {
			t.Fatalf("targets = %v, cursor = %q; want %v and other", p.TargetsOffered, p.TargetCursor, want)
		}
	})
	t.Run("the error is the abort", func(t *testing.T) {
		if !errors.Is(err, huh.ErrUserAborted) {
			t.Fatalf("runMerge = %v, want huh.ErrUserAborted", err)
		}
	})
	t.Run("the current branch is still unborn", func(t *testing.T) {
		if rig.branchExists(t, "lone") {
			t.Fatal("refs/heads/lone exists")
		}
	})
}

func TestRunMerge_EscOnTarget(t *testing.T) {
	rig := newMergeRig(t)
	rig.addOrigin(t)
	rig.addOriginOnlyBranch(t, "feat-r", "master")
	master := rig.gitOut(t, "rev-parse", "master")
	p := squashOf(SourceBranch{Name: "feat-r", RemoteOnly: true})
	p.TargetErr = huh.ErrUserAborted

	err := runMerge(t.Context(), rig.deps(declinePush), p)

	t.Run("the abort is returned", func(t *testing.T) {
		if !errors.Is(err, huh.ErrUserAborted) {
			t.Fatalf("runMerge = %v, want huh.ErrUserAborted", err)
		}
	})
	t.Run("no local copy of the source is left", func(t *testing.T) {
		if rig.branchExists(t, "feat-r") {
			t.Fatal("refs/heads/feat-r exists")
		}
	})
	t.Run("master unchanged", func(t *testing.T) {
		if got := rig.gitOut(t, "rev-parse", "master"); got != master {
			t.Fatalf("master moved: %s -> %s", master, got)
		}
	})
}
