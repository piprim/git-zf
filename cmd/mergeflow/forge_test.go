package mergeflow

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tracker/fake"
)

// newForgeRig is newEngineRig with a bare origin holding master and feature,
// and the client rebuilt so it sees the remote. forgeMerged plays the forge:
// it moves origin/master to feature's tip, as a merge there would.
func newForgeRig(t *testing.T) (*engineRig, *bytes.Buffer) {
	t.Helper()

	rig := newEngineRig(t)
	origin := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", "--bare", "-b", "master", origin).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	gitRun(t, rig.dir, "remote", "add", "origin", origin)
	gitRun(t, rig.dir, "push", "-q", "origin", "master", "feature")

	stderr := &bytes.Buffer{}
	client, err := git.NewClientAt(&pkg.IO{In: bytes.NewReader(nil), Out: rig.stdout, Err: stderr}, rig.dir)
	if err != nil {
		t.Fatalf("git.NewClientAt: %v", err)
	}
	rig.client = client

	return rig, stderr
}

func forgeMerged(t *testing.T, rig *engineRig) {
	t.Helper()

	gitRun(t, rig.dir, "push", "-q", "origin", "feature:master")
}

func TestRun_Forge(t *testing.T) {
	for _, tc := range []struct {
		strategy commit.MergeStrategy
		method   tracker.MergeMethod
	}{
		{commit.MergeStrategyClassic, tracker.MergeMethodMerge},
		{commit.MergeStrategySquash, tracker.MergeMethodSquash},
		{commit.MergeStrategyRebase, tracker.MergeMethodRebase},
	} {
		t.Run(string(tc.strategy)+" merges on the forge and fast-forwards master", func(t *testing.T) {
			rig, _ := newForgeRig(t)
			forgeMerged(t, rig)
			ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}}}
			p := &scriptedMergePrompter{Strategy: tc.strategy, Confirm: true}

			res, err := Run(t.Context(), rig.client, Params{
				Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
			}, p, plainPrefill)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !res.ViaForge || res.Strategy != tc.strategy {
				t.Errorf("result = %+v", res)
			}
			head, err := rig.client.ResolveRef("refs/heads/feature")
			if err != nil {
				t.Fatalf("ResolveRef: %v", err)
			}
			want := fake.Merge{Number: "7", Method: tc.method, Head: string(head)}
			if len(ft.RecordedMerges) != 1 || ft.RecordedMerges[0] != want {
				t.Errorf("RecordedMerges = %+v, want [%+v]", ft.RecordedMerges, want)
			}
			if got := rig.headSubject(t, "master"); got != "feat: feature work" {
				t.Errorf("master head = %q, want the forge's merge", got)
			}
			if rig.statusPorcelain(t) != "" {
				t.Errorf("dirty tree: %q", rig.statusPorcelain(t))
			}
		})
	}

	t.Run("from a fork: master is fetched from the upstream and pushed to the fork", func(t *testing.T) {
		rig, stderr := newForgeRig(t)
		upstream := t.TempDir()
		if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", "--bare", "-b", "master", upstream).CombinedOutput(); err != nil {
			t.Fatalf("git init --bare: %v\n%s", err, out)
		}
		gitRun(t, rig.dir, "push", "-q", upstream, "feature:master") // the forge merged there; origin (the fork) did not move
		ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "fork:feature", Base: "master"}}}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategyClassic, Confirm: true}

		_, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7", Upstream: upstream},
		}, p, plainPrefill)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		gitRun(t, rig.dir, "fetch", "-q", "origin")

		t.Run("local master is the upstream's", func(t *testing.T) {
			if got := rig.headSubject(t, "master"); got != "feat: feature work" {
				t.Errorf("master head = %q", got)
			}
		})
		t.Run("the fork's master is pushed", func(t *testing.T) {
			if got := rig.headSubject(t, "origin/master"); got != "feat: feature work" {
				t.Errorf("origin/master head = %q", got)
			}
		})
		t.Run("no warning", func(t *testing.T) {
			if strings.Contains(stderr.String(), "warning") {
				t.Errorf("stderr = %q", stderr.String())
			}
		})
	})

	t.Run("from a fork: a local master with its own commits is not fast-forwarded", func(t *testing.T) {
		rig, stderr := newForgeRig(t)
		upstream := t.TempDir()
		if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", "--bare", "-b", "master", upstream).CombinedOutput(); err != nil {
			t.Fatalf("git init --bare: %v\n%s", err, out)
		}
		gitRun(t, rig.dir, "push", "-q", upstream, "feature:master")
		writeFile(t, rig.dir, "local.txt", "local\n")
		gitRun(t, rig.dir, "add", "local.txt")
		gitRun(t, rig.dir, "commit", "-m", "chore: local only")
		gitRun(t, rig.dir, "switch", "-q", "feature") // closing from the branch being closed
		ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "fork:feature", Base: "master"}}}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategyClassic, Confirm: true}

		res, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7", Upstream: upstream},
		}, p, plainPrefill)
		if err != nil || !res.ViaForge {
			t.Fatalf("err %v, res %+v", err, res)
		}
		gitRun(t, rig.dir, "fetch", "-q", "origin")

		t.Run("the warning names the fast-forward", func(t *testing.T) {
			if !strings.Contains(stderr.String(), "warning") || !strings.Contains(stderr.String(), "fast-forward") {
				t.Errorf("stderr %q lacks the fast-forward warning", stderr.String())
			}
		})
		t.Run("git is not asked for a merge it would refuse", func(t *testing.T) {
			if strings.Contains(stderr.String(), "fatal") {
				t.Errorf("stderr %q holds git's refusal", stderr.String())
			}
		})
		t.Run("a hint names the commands to run", func(t *testing.T) {
			for _, want := range []string{"hint: ", "git log FETCH_HEAD..master", "git pull --rebase " + upstream + " master"} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr %q lacks %q", stderr.String(), want)
				}
			}
		})
		t.Run("master is checked out: the caller deletes the source next", func(t *testing.T) {
			if cur, err := rig.client.CurrentBranch(); err != nil || cur != "master" {
				t.Errorf("current branch = %q (%v), want master", cur, err)
			}
		})
		t.Run("the local commit is kept", func(t *testing.T) {
			if got := rig.headSubject(t, "master"); got != "chore: local only" {
				t.Errorf("master head = %q, want the local commit kept", got)
			}
		})
		t.Run("the fork's master is not pushed", func(t *testing.T) {
			if got := rig.headSubject(t, "origin/master"); got != "chore: init" {
				t.Errorf("origin/master head = %q, want untouched", got)
			}
		})
	})

	t.Run("the forge's refusal is the error and nothing changes locally", func(t *testing.T) {
		rig, _ := newForgeRig(t)
		ft := &fake.Tracker{
			PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}},
			MergeError:   errors.New("Pull Request is not mergeable"),
		}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: true}

		_, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
		}, p, plainPrefill)
		if err == nil || !strings.Contains(err.Error(), "not mergeable") {
			t.Fatalf("err = %v", err)
		}
		if got := rig.headSubject(t, "master"); got != "chore: init" {
			t.Errorf("master head = %q, want untouched", got)
		}
	})

	t.Run("the fake refuses a moved head", func(t *testing.T) {
		rig, _ := newForgeRig(t)
		ft := &fake.Tracker{
			PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}},
			HeadSHA:      map[string]string{"7": "0000000000000000000000000000000000000000"},
		}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: true}

		_, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
		}, p, plainPrefill)

		t.Run("the error says the head moved", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "head moved") {
				t.Errorf("err = %v", err)
			}
		})
		t.Run("master is untouched", func(t *testing.T) {
			if got := rig.headSubject(t, "master"); got != "chore: init" {
				t.Errorf("master head = %q", got)
			}
		})
	})

	t.Run("a declined confirm merges nothing on the forge", func(t *testing.T) {
		rig, _ := newForgeRig(t)
		ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}}}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: false}

		res, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
		}, p, plainPrefill)
		if err != nil || !res.Aborted || len(ft.RecordedMerges) != 0 {
			t.Errorf("err %v, res %+v, merges %+v", err, res, ft.RecordedMerges)
		}
	})

	t.Run("a local master with its own commits is not fast-forwarded: a warning, the merge stands", func(t *testing.T) {
		rig, stderr := newForgeRig(t)
		forgeMerged(t, rig)
		writeFile(t, rig.dir, "local.txt", "local\n")
		gitRun(t, rig.dir, "add", "local.txt")
		gitRun(t, rig.dir, "commit", "-m", "chore: local only")
		gitRun(t, rig.dir, "switch", "-q", "feature") // closing from the branch being closed
		ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}}}
		p := &scriptedMergePrompter{Strategy: commit.MergeStrategyClassic, Confirm: true}

		res, err := Run(t.Context(), rig.client, Params{
			Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
		}, p, plainPrefill)
		if err != nil || !res.ViaForge {
			t.Fatalf("err %v, res %+v", err, res)
		}
		t.Run("the warning names the fast-forward", func(t *testing.T) {
			if !strings.Contains(stderr.String(), "warning") || !strings.Contains(stderr.String(), "fast-forward") {
				t.Errorf("stderr %q lacks the fast-forward warning", stderr.String())
			}
		})
		t.Run("git is not asked for a merge it would refuse", func(t *testing.T) {
			if strings.Contains(stderr.String(), "fatal") {
				t.Errorf("stderr %q holds git's refusal", stderr.String())
			}
		})
		t.Run("a hint names the commands to run", func(t *testing.T) {
			for _, want := range []string{"hint: ", "git log origin/master..master", "git rebase origin/master"} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr %q lacks %q", stderr.String(), want)
				}
			}
		})
		t.Run("master is checked out: the caller deletes the source next", func(t *testing.T) {
			if cur, err := rig.client.CurrentBranch(); err != nil || cur != "master" {
				t.Errorf("current branch = %q (%v), want master", cur, err)
			}
		})
		t.Run("the local commit is kept", func(t *testing.T) {
			if got := rig.headSubject(t, "master"); got != "chore: local only" {
				t.Errorf("master head = %q, want the local commit kept", got)
			}
		})
	})
}

// The forge merges without the local target: one held by another worktree
// does not stop the merge, its fast-forward is a warning.
func TestRun_Forge_TargetHeldByAnotherWorktree(t *testing.T) {
	rig, stderr := newForgeRig(t)
	gitRun(t, rig.dir, "checkout", "-q", "feature")
	gitRun(t, rig.dir, "worktree", "add", "-q", filepath.Join(t.TempDir(), "repo--master"), "master")
	forgeMerged(t, rig)
	ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", Head: "feature", Base: "master"}}}
	p := &scriptedMergePrompter{Strategy: commit.MergeStrategySquash, Confirm: true}

	res, err := Run(t.Context(), rig.client, Params{
		Source: "feature", Target: "master", PullRequest: &ForgeMerge{Forge: ft, Number: "7"},
	}, p, plainPrefill)

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	})
	t.Run("the forge merged", func(t *testing.T) {
		if !res.ViaForge || len(ft.RecordedMerges) != 1 {
			t.Fatalf("result = %+v, RecordedMerges = %+v", res, ft.RecordedMerges)
		}
	})
	t.Run("the fast-forward is a warning", func(t *testing.T) {
		if !strings.Contains(stderr.String(), `warning: "master" was not fast-forwarded`) {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})
}

func TestMethodOf(t *testing.T) {
	t.Parallel()

	t.Run("classic is merge, squash is squash, rebase is rebase", func(t *testing.T) {
		t.Parallel()
		if methodOf(commit.MergeStrategyClassic) != tracker.MergeMethodMerge ||
			methodOf(commit.MergeStrategySquash) != tracker.MergeMethodSquash ||
			methodOf(commit.MergeStrategyRebase) != tracker.MergeMethodRebase {
			t.Error("wrong mapping")
		}
	})
}
