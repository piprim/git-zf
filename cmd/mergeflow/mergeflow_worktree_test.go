package mergeflow

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/git"
)

// worktreeRig: master in the main tree, "feature" one commit ahead checked out
// in a linked worktree, and a second client opened on that worktree.
type worktreeRig struct {
	*engineRig
	wtDir string
	src   *git.Client
}

func newWorktreeRig(t *testing.T) *worktreeRig {
	t.Helper()

	rig := initRepo(t)
	wtDir := filepath.Join(t.TempDir(), "repo--feature")
	gitRun(t, rig.dir, "worktree", "add", "-q", "-b", "feature", wtDir, "master")
	writeFile(t, wtDir, "base.txt", "base\nfeature\n")
	gitRun(t, wtDir, "add", "base.txt")
	gitRun(t, wtDir, "commit", "-m", "feat: feature work")

	src, err := git.NewClientAt(rig.client.IO(), wtDir)
	if err != nil {
		t.Fatalf("NewClientAt(worktree): %v", err)
	}

	return &worktreeRig{engineRig: rig, wtDir: wtDir, src: src}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func hasMergeHead(t *testing.T, dir string) bool {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	cmd.Dir = dir

	return cmd.Run() == nil
}

func (r *worktreeRig) assertWorktreeIntact(t *testing.T) {
	t.Helper()

	t.Run("worktree directory still exists", func(t *testing.T) {
		if _, err := os.Stat(r.wtDir); err != nil {
			t.Fatalf("worktree gone: %v", err)
		}
	})
	t.Run("worktree still on feature", func(t *testing.T) {
		if got := gitOut(t, r.wtDir, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature" {
			t.Fatalf("worktree HEAD = %q", got)
		}
	})
	t.Run("main tree still on master", func(t *testing.T) {
		if got := gitOut(t, r.dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "master" {
			t.Fatalf("main HEAD = %q", got)
		}
	})
	t.Run("no merge in progress in either tree", func(t *testing.T) {
		if hasMergeHead(t, r.dir) || hasMergeHead(t, r.wtDir) {
			t.Fatal("MERGE_HEAD left behind")
		}
	})
}

func TestRun_Worktree_Squash(t *testing.T) {
	rig := newWorktreeRig(t)
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategySquash, Confirm: true,
		Message: []byte("chore: squash feature into master\n"),
	}

	res, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	})
	t.Run("strategy reported", func(t *testing.T) {
		if res.Strategy != commit.MergeStrategySquash {
			t.Fatalf("Strategy = %q", res.Strategy)
		}
	})
	t.Run("master carries the squash commit", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: squash feature into master" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
	t.Run("the message is composed for the main tree, which commits", func(t *testing.T) {
		if prompter.ComposeTree == nil || prompter.ComposeTree.WorkingTreeRoot() != rig.client.WorkingTreeRoot() {
			t.Fatalf("ComposeTree = %v, want the main tree", prompter.ComposeTree)
		}
	})
	rig.assertWorktreeIntact(t)
}

func TestRun_Worktree_Classic(t *testing.T) {
	rig := newWorktreeRig(t)
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyClassic, Confirm: true,
		Message: []byte("chore: merge feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	})
	t.Run("master carries a merge commit with two parents", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: merge feature into master" {
			t.Fatalf("master HEAD subject = %q", got)
		}
		if parents := gitOut(t, rig.dir, "log", "-1", "--format=%P", "master"); len(strings.Fields(parents)) != 2 {
			t.Fatalf("parents = %q, want two", parents)
		}
	})
	rig.assertWorktreeIntact(t)
}

func TestRun_Worktree_Rebase(t *testing.T) {
	rig := newWorktreeRig(t)
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	})
	t.Run("master fast-forwarded to the commit made in the worktree", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: rebase feature into master" {
			t.Fatalf("master HEAD subject = %q", got)
		}
		if a, b := gitOut(t, rig.dir, "rev-parse", "master"), gitOut(t, rig.wtDir, "rev-parse", "feature"); a != b {
			t.Fatalf("master %s != feature %s", a, b)
		}
	})
	// The staged diff of the main tree is empty there: ctrl+g in the form
	// would have nothing to describe.
	t.Run("the message is composed for the linked worktree, which commits", func(t *testing.T) {
		if prompter.ComposeTree == nil || prompter.ComposeTree.WorkingTreeRoot() != rig.src.WorkingTreeRoot() {
			t.Fatalf("ComposeTree = %v, want the linked worktree", prompter.ComposeTree)
		}
		if rig.src.WorkingTreeRoot() == rig.client.WorkingTreeRoot() {
			t.Fatal("the rig's worktree is the main tree")
		}
	})
	rig.assertWorktreeIntact(t)
}

func TestRun_Worktree_RebaseAbortRestoresWorktree(t *testing.T) {
	rig := newWorktreeRig(t)
	origTip := gitOut(t, rig.wtDir, "rev-parse", "feature")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		MessageErr: errors.New("compose cancelled"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("compose error propagates", func(t *testing.T) {
		if err == nil {
			t.Fatal("expected the compose error")
		}
	})
	t.Run("feature restored to its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "rev-parse", "feature"); got != origTip {
			t.Fatalf("feature = %s, want %s", got, origTip)
		}
	})
	t.Run("worktree is clean", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "status", "--porcelain"); got != "" {
			t.Fatalf("worktree dirty:\n%s", got)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
	rig.assertWorktreeIntact(t)
}

func TestRun_Worktree_Rebase_DirtyMainTreeAborts(t *testing.T) {
	rig := newWorktreeRig(t)
	origTip := gitOut(t, rig.wtDir, "rev-parse", "feature")
	writeFile(t, rig.dir, "base.txt", "base\nlocal edit\n")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("error mentions uncommitted modifications", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "uncommitted modifications") {
			t.Fatalf("err = %v, want uncommitted modifications", err)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
	t.Run("feature still at its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "rev-parse", "feature"); got != origTip {
			t.Fatalf("feature = %s, want %s", got, origTip)
		}
	})
	t.Run("main tree edit preserved", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "status", "--porcelain"); !strings.Contains(got, "base.txt") {
			t.Fatalf("status = %q, want base.txt modified", got)
		}
	})
	rig.assertWorktreeIntact(t)
}

func TestRun_Worktree_Rebase_WithPinnedRemote(t *testing.T) {
	rig := newWorktreeRig(t)
	for _, name := range []string{"origin", "upstream"} {
		bare := filepath.Join(t.TempDir(), name+".git")
		gitRun(t, rig.dir, "init", "-q", "--bare", "-b", "master", bare)
		gitRun(t, rig.dir, "remote", "add", name, bare)
		gitRun(t, rig.dir, "push", "-q", name, "master")
	}

	// Remote() caches: rebuild both clients now that the remotes exist.
	client, err := git.NewClientAt(rig.client.IO(), rig.dir)
	if err != nil {
		t.Fatalf("NewClientAt(main): %v", err)
	}
	src, err := git.NewClientAt(rig.client.IO(), rig.wtDir)
	if err != nil {
		t.Fatalf("NewClientAt(worktree): %v", err)
	}
	client.SetRemote("upstream")

	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err = Run(t.Context(), client,
		Params{Source: "feature", Target: "master", SourceClient: src}, prompter, plainPrefill)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	})
	t.Run("source client adopted the pinned remote", func(t *testing.T) {
		if got, _ := src.Remote(); got != "upstream" {
			t.Fatalf("src remote = %q, want upstream", got)
		}
	})
	t.Run("master fast-forwarded to feature tip", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: rebase feature into master" {
			t.Fatalf("master HEAD subject = %q", got)
		}
		if a, b := gitOut(t, rig.dir, "rev-parse", "master"), gitOut(t, rig.wtDir, "rev-parse", "feature"); a != b {
			t.Fatalf("master %s != feature %s", a, b)
		}
	})
}

// Spec Part 4, first row: tracked modifications in the SOURCE worktree must
// abort Rebase in preflight. rebasePreflight runs its dirty check on r.src, a
// different argument than the main-tree check covered by
// TestRun_Worktree_Rebase_DirtyMainTreeAborts.
func TestRun_Worktree_Rebase_DirtySourceWorktreeAborts(t *testing.T) {
	rig := newWorktreeRig(t)
	origTip := gitOut(t, rig.wtDir, "rev-parse", "feature")
	writeFile(t, rig.wtDir, "base.txt", "base\nfeature\nwip\n")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("error mentions uncommitted modifications", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "uncommitted modifications") {
			t.Fatalf("err = %v, want uncommitted modifications", err)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
	t.Run("feature still at its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "rev-parse", "feature"); got != origTip {
			t.Fatalf("feature = %s, want %s", got, origTip)
		}
	})
	t.Run("uncommitted edit preserved in the worktree", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "status", "--porcelain"); !strings.Contains(got, "base.txt") {
			t.Fatalf("worktree status = %q, want base.txt still modified", got)
		}
	})
	rig.assertWorktreeIntact(t)
}

// With a remote, MergeRebase merges (and soft-resets onto) origin/master, so
// a LOCAL master carrying a commit origin/master lacks could never fast-forward
// to the rebased commit. The run refuses before any commit is made, on the
// worktree path too, and the feature branch in the worktree is untouched.
func TestRun_Worktree_Rebase_LocalTargetAheadOfRemoteRefuses(t *testing.T) {
	rig := newWorktreeRig(t)

	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, rig.dir, "init", "-q", "--bare", "-b", "master", bare)
	gitRun(t, rig.dir, "remote", "add", "origin", bare)
	gitRun(t, rig.dir, "push", "-q", "origin", "master")

	// Local master now moves ahead of origin/master, touching a file neither
	// the feature branch nor origin/master knows about (so nothing conflicts).
	writeFile(t, rig.dir, "local.txt", "local\n")
	gitRun(t, rig.dir, "add", "local.txt")
	gitRun(t, rig.dir, "commit", "-m", "chore: local-only commit")

	// Remote() caches: rebuild both clients now that origin exists.
	client, err := git.NewClientAt(rig.client.IO(), rig.dir)
	if err != nil {
		t.Fatalf("NewClientAt(main): %v", err)
	}
	src, err := git.NewClientAt(rig.client.IO(), rig.wtDir)
	if err != nil {
		t.Fatalf("NewClientAt(worktree): %v", err)
	}

	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err = Run(t.Context(), client,
		Params{Source: "feature", Target: "master", SourceClient: src}, prompter, plainPrefill)

	t.Run("the run fails naming the push to make", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "git push origin master") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no commit landed on feature in the worktree", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "log", "-1", "--format=%s", "feature"); got != "feat: feature work" {
			t.Fatalf("feature HEAD subject = %q", got)
		}
	})
	t.Run("local master did not move", func(t *testing.T) {
		if got := rig.headSubject(t, "master"); got != "chore: local-only commit" {
			t.Fatalf("master HEAD subject = %q", got)
		}
	})
}

// heldTargetRig: "feature" one commit ahead in the main tree, master checked
// out in a linked worktree. No local strategy can check master out.
func newHeldTargetRig(t *testing.T) (rig *engineRig, wtDir, origTip string) {
	t.Helper()

	rig = initRepo(t)
	gitRun(t, rig.dir, "checkout", "-q", "-b", "feature")
	writeFile(t, rig.dir, "base.txt", "base\nfeature\n")
	gitRun(t, rig.dir, "add", "base.txt")
	gitRun(t, rig.dir, "commit", "-m", "feat: feature work")
	wtDir = filepath.Join(t.TempDir(), "repo--master")
	gitRun(t, rig.dir, "worktree", "add", "-q", wtDir, "master")
	// git lists a worktree by its resolved path (a symlinked TMPDIR).
	if resolved, err := filepath.EvalSymlinks(wtDir); err == nil {
		wtDir = resolved
	}

	return rig, wtDir, gitOut(t, rig.dir, "rev-parse", "feature")
}

// The target is checked out in a linked worktree the caller is not in: git
// would refuse to check it out, for the rebase only after its commit on the
// source. Every local strategy refuses before it asks anything.
func TestRun_TargetHeldByAnotherWorktreeRefuses(t *testing.T) {
	for _, strategy := range []commit.MergeStrategy{
		commit.MergeStrategyRebase, commit.MergeStrategyClassic, commit.MergeStrategySquash,
	} {
		t.Run(string(strategy), func(t *testing.T) {
			rig, wtDir, origTip := newHeldTargetRig(t)
			prompter := &scriptedMergePrompter{
				Strategy: strategy, Confirm: true, Message: []byte("chore: feature into master\n"),
			}

			_, err := Run(t.Context(), rig.client,
				Params{Source: "feature", Target: "master"}, prompter, plainPrefill)

			t.Run("error names the worktree and what to do in it", func(t *testing.T) {
				if err == nil || !strings.Contains(err.Error(), wtDir) ||
					!strings.Contains(err.Error(), "check out another branch there") {
					t.Fatalf("err = %v, want one naming %s", err, wtDir)
				}
			})
			t.Run("no strategy was asked", func(t *testing.T) {
				if prompter.PickStrategyCalls != 0 {
					t.Fatalf("PickStrategy called %d times, want 0", prompter.PickStrategyCalls)
				}
			})
			t.Run("no message was composed", func(t *testing.T) {
				if prompter.ComposeTree != nil {
					t.Fatal("ComposeMessage was called")
				}
			})
			t.Run("feature still at its original tip", func(t *testing.T) {
				if got := gitOut(t, rig.dir, "rev-parse", "feature"); got != origTip {
					t.Fatalf("feature = %s, want %s", got, origTip)
				}
			})
			t.Run("master untouched", func(t *testing.T) {
				if got := rig.headSubject(t, "master"); got != "chore: init" {
					t.Fatalf("master HEAD subject = %q", got)
				}
			})
		})
	}
}

func TestRun_TargetHeldByStaleWorktreeEntryRefuses(t *testing.T) {
	rig, wtDir, origTip := newHeldTargetRig(t)
	if err := os.RemoveAll(wtDir); err != nil {
		t.Fatalf("remove worktree dir: %v", err)
	}
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true, Message: []byte("chore: feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master"}, prompter, plainPrefill)

	t.Run("error says to prune", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "git worktree prune") {
			t.Fatalf("err = %v, want the prune hint", err)
		}
	})
	t.Run("feature still at its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "feature"); got != origTip {
			t.Fatalf("feature = %s, want %s", got, origTip)
		}
	})
}

// Source in one linked worktree, target in another, the caller in neither.
func TestRun_Worktree_Rebase_TargetHeldByAnotherWorktreeRefuses(t *testing.T) {
	rig := newWorktreeRig(t)
	origTip := gitOut(t, rig.wtDir, "rev-parse", "feature")
	gitRun(t, rig.dir, "checkout", "-q", "-b", "elsewhere")
	gitRun(t, rig.dir, "worktree", "add", "-q", filepath.Join(t.TempDir(), "repo--master"), "master")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true, Message: []byte("chore: feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("refused", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "is checked out in the worktree") {
			t.Fatalf("err = %v, want the held-target refusal", err)
		}
	})
	t.Run("feature still at its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "rev-parse", "feature"); got != origTip {
			t.Fatalf("feature = %s, want %s", got, origTip)
		}
	})
	t.Run("source worktree clean", func(t *testing.T) {
		if got := gitOut(t, rig.wtDir, "status", "--porcelain"); got != "" {
			t.Fatalf("status = %q", got)
		}
	})
}

// The target cannot be fast-forwarded once the commit is made (an untracked
// file of the main tree is in the way): nothing was merged, so the source goes
// back to its tip and the run fails.
func TestRun_Worktree_Rebase_FailedFastForwardRollsBack(t *testing.T) {
	rig := newWorktreeRig(t)
	writeFile(t, rig.wtDir, "new.txt", "from the feature\n")
	gitRun(t, rig.wtDir, "add", "new.txt")
	gitRun(t, rig.wtDir, "commit", "-m", "feat: a new file")
	writeFile(t, rig.dir, "new.txt", "untracked in the main tree\n")
	featureTip := gitOut(t, rig.dir, "rev-parse", "feature")
	masterTip := gitOut(t, rig.dir, "rev-parse", "master")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client,
		Params{Source: "feature", Target: "master", SourceClient: rig.src}, prompter, plainPrefill)

	t.Run("the run fails saying nothing was merged", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "nothing was merged") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("feature restored to its original tip", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "feature"); got != featureTip {
			t.Fatalf("feature = %s, want %s", got, featureTip)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "master"); got != masterTip {
			t.Fatalf("master = %s, want %s", got, masterTip)
		}
	})
	t.Run("the untracked file is kept", func(t *testing.T) {
		if got, _ := os.ReadFile(filepath.Join(rig.dir, "new.txt")); string(got) != "untracked in the main tree\n" {
			t.Fatalf("new.txt = %q", got)
		}
	})
	rig.assertWorktreeIntact(t)
}

// A post-checkout hook that fails on the target leaves the one tree on the
// target with the checkout reported as failed: the rollback must reset the
// source, never the branch it finds checked out.
func TestRun_Rebase_FailedFastForwardNeverResetsTheTarget(t *testing.T) {
	rig := newEngineRig(t)
	postCheckoutHook(t, rig.dir, "[ \"$(git symbolic-ref --short HEAD)\" != master ]")
	featureTip := gitOut(t, rig.dir, "rev-parse", "feature")
	masterTip := gitOut(t, rig.dir, "rev-parse", "master")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client, Params{Source: "feature", Target: "master"}, prompter, plainPrefill)

	t.Run("the run fails saying nothing was merged", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "nothing was merged") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "master"); got != masterTip {
			t.Fatalf("master = %s, want %s", got, masterTip)
		}
	})
	t.Run("feature restored to its original tip, and checked out", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "feature"); got != featureTip {
			t.Fatalf("feature = %s, want %s", got, featureTip)
		}
		if got := gitOut(t, rig.dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature" {
			t.Fatalf("HEAD = %q", got)
		}
	})
}

// postCheckoutHook installs body as the post-checkout hook of dir, whatever the
// host's git config says about hooks.
func postCheckoutHook(t *testing.T, dir, body string) {
	t.Helper()

	hooks := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // a hook must be executable
	if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "--local", "core.hooksPath", ".git/hooks")
}

// Every checkout is reported as failed: the rollback cannot tell the source is
// checked out again and does not reset. The error must say the source was not
// restored, and the target must not have moved.
func TestRun_Rebase_FailedFastForwardAndFailedRollback(t *testing.T) {
	rig := newEngineRig(t)
	gitRun(t, rig.dir, "checkout", "-q", "feature")
	postCheckoutHook(t, rig.dir, "exit 1")
	featureTip := gitOut(t, rig.dir, "rev-parse", "feature")
	masterTip := gitOut(t, rig.dir, "rev-parse", "master")
	prompter := &scriptedMergePrompter{
		Strategy: commit.MergeStrategyRebase, Confirm: true,
		Message: []byte("chore: rebase feature into master\n"),
	}

	_, err := Run(t.Context(), rig.client, Params{Source: "feature", Target: "master"}, prompter, plainPrefill)

	t.Run("the error says the source was not restored", func(t *testing.T) {
		want := `"feature" was not restored to ` + featureTip[:7]
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "nothing was merged") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no rollback is announced", func(t *testing.T) {
		if stderr := fmt.Sprint(rig.client.IO().Err); strings.Contains(stderr, "Rolled back") {
			t.Fatalf("stderr = %q", stderr)
		}
	})
	t.Run("master untouched", func(t *testing.T) {
		if got := gitOut(t, rig.dir, "rev-parse", "master"); got != masterTip {
			t.Fatalf("master = %s, want %s", got, masterTip)
		}
	})
}
