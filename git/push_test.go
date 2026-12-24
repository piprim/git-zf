package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPushDryRun(t *testing.T) {
	t.Parallel()

	t.Run("no remote → ok=false, no error", func(t *testing.T) {
		t.Parallel()
		c, _ := newDiskRepo(t) // no remote configured
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err != nil {
			t.Fatalf("PushDryRun: %v", err)
		}
		if ok || out.Kind != PushUnknown {
			t.Fatalf("got kind=%v ok=%v, want Unknown/false (no remote)", out.Kind, ok)
		}
	})

	t.Run("unreachable remote → Kind Unknown, ok=false, an error", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, cloneDir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err == nil || ok || out.Kind != PushUnknown {
			t.Fatalf("got kind=%v ok=%v err=%v, want Unknown/false and an error", out.Kind, ok, err)
		}
	})

	t.Run("a tag named as the branch → the branch is previewed", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, cloneDir, "tag", "main")
		commitFile(t, cloneDir, "ahead.txt")
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err != nil || !ok || out.Kind != PushFastForward {
			t.Fatalf("got kind=%v ok=%v err=%v, want FastForward/true", out.Kind, ok, err)
		}
	})

	t.Run("up-to-date main → Kind UpToDate, ok=false", func(t *testing.T) {
		t.Parallel()
		c, _, _ := newDiskRepoWithOrigin(t)
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err != nil {
			t.Fatalf("PushDryRun: %v", err)
		}
		if ok || out.Kind != PushUpToDate {
			t.Fatalf("got kind=%v ok=%v, want UpToDate/false", out.Kind, ok)
		}
	})

	t.Run("new local branch → Kind NewBranch, ok=true", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, cloneDir, "checkout", "-b", "feature-x")
		out, ok, err := c.PushDryRun(t.Context(), "feature-x")
		if err != nil {
			t.Fatalf("PushDryRun: %v", err)
		}
		if !ok || out.Kind != PushNewBranch {
			t.Fatalf("got kind=%v ok=%v, want NewBranch/true", out.Kind, ok)
		}
	})

	t.Run("local ahead of origin → Kind FastForward, ok=true", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, _ := newDiskRepoWithOrigin(t)
		if err := os.WriteFile(filepath.Join(cloneDir, "ahead.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		mustGit(t, cloneDir, "add", "ahead.go")
		mustGit(t, cloneDir, "commit", "-m", "feat: ahead")
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err != nil {
			t.Fatalf("PushDryRun: %v", err)
		}
		if !ok || out.Kind != PushFastForward {
			t.Fatalf("got kind=%v ok=%v, want FastForward/true", out.Kind, ok)
		}
	})

	t.Run("diverged from origin → Kind Rejected, ok=true", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, originDir := newDiskRepoWithOrigin(t)
		// Advance origin/main from a second clone so our clone diverges.
		other := t.TempDir()
		mustGit(t, filepath.Dir(other), "clone", originDir, filepath.Base(other))
		mustGit(t, other, "config", "user.email", "o@o.test")
		mustGit(t, other, "config", "user.name", "Other")
		mustGit(t, other, "config", "commit.gpgsign", "false")
		if err := os.WriteFile(filepath.Join(other, "remote.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		mustGit(t, other, "add", "remote.go")
		mustGit(t, other, "commit", "-m", "feat: remote-side")
		mustGit(t, other, "push", "origin", "main")
		// Our clone makes a different commit without fetching → diverged.
		if err := os.WriteFile(filepath.Join(cloneDir, "local.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		mustGit(t, cloneDir, "add", "local.go")
		mustGit(t, cloneDir, "commit", "-m", "feat: local-side")
		out, ok, err := c.PushDryRun(t.Context(), "main")
		if err != nil {
			t.Fatalf("PushDryRun: %v", err)
		}
		if !ok || out.Kind != PushRejected {
			t.Fatalf("got kind=%v ok=%v, want Rejected/true", out.Kind, ok)
		}
	})
}

func TestPushBranch(t *testing.T) {
	t.Parallel()

	t.Run("advances the branch on origin", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, originDir := newDiskRepoWithOrigin(t)
		mustGit(t, cloneDir, "checkout", "-b", "feature-y")
		if err := os.WriteFile(filepath.Join(cloneDir, "y.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		mustGit(t, cloneDir, "add", "y.go")
		mustGit(t, cloneDir, "commit", "-m", "feat: y")
		if err := c.PushBranch(t.Context(), "feature-y"); err != nil {
			t.Fatalf("PushBranch: %v", err)
		}
		// origin now has refs/heads/feature-y.
		got := exec.Command("git", "-C", originDir, "rev-parse", "refs/heads/feature-y")
		if out, err := got.CombinedOutput(); err != nil {
			t.Fatalf("origin missing feature-y: %v\n%s", err, out)
		}
	})

	for _, branch := range []string{"main", "topic"} { // ahead of the remote, and new on it
		t.Run("a tag named as the branch "+branch, func(t *testing.T) {
			t.Parallel()
			c, cloneDir, originDir := newDiskRepoWithOrigin(t)
			mustGit(t, cloneDir, "tag", branch)
			mustGit(t, cloneDir, "symbolic-ref", "HEAD", "refs/heads/"+branch)
			commitFile(t, cloneDir, "ahead.txt")
			if err := c.PushBranch(t.Context(), branch); err != nil {
				t.Fatalf("PushBranch: %v", err)
			}
			if got, want := refAt(t, originDir, "refs/heads/"+branch), refAt(t, cloneDir, "refs/heads/"+branch); got != want {
				t.Errorf("origin's branch is at %q, want %q", got, want)
			}
			if got := refAt(t, originDir, "refs/tags/"+branch); got != "" {
				t.Errorf("origin got the tag %s, at %s", branch, got)
			}
		})
	}

	t.Run("no remote → no-op, nil error", func(t *testing.T) {
		t.Parallel()
		c, _ := newDiskRepo(t)
		if err := c.PushBranch(t.Context(), "main"); err != nil {
			t.Fatalf("PushBranch with no remote: %v", err)
		}
	})
}

// refAt returns the object ref points to in the repository at dir, "" when the
// repository has no such ref.
func refAt(t *testing.T, dir, ref string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "for-each-ref", "--format=%(objectname)", ref).Output()
	if err != nil {
		t.Fatalf("for-each-ref %s: %v", ref, err)
	}

	return strings.TrimSpace(string(out))
}

// mustGit runs a git command in dir and fails the test on error.
func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(t.Context(), "git", full...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestPushDryRun_Cancelled(t *testing.T) {
	t.Parallel()

	t.Run("cancelled before git starts", func(t *testing.T) {
		t.Parallel()
		c, _, _ := newDiskRepoWithOrigin(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, ok, err := c.PushDryRun(ctx, "main")
		if !errors.Is(err, context.Canceled) || ok {
			t.Fatalf("got ok=%v err=%v, want false and context.Canceled", ok, err)
		}
	})

	t.Run("cancelled while git runs", func(t *testing.T) {
		t.Parallel()
		c, cloneDir, _ := newDiskRepoWithOrigin(t)
		// The kill reaches git alone: sleep keeps git's stderr open.
		mustGit(t, cloneDir, "config", "remote.origin.receivepack", "sh -c 'exec sleep 10'")
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(200*time.Millisecond, cancel)

		start := time.Now()
		_, ok, err := c.PushDryRun(ctx, "main")
		if !errors.Is(err, context.Canceled) || ok {
			t.Errorf("got ok=%v err=%v, want false and context.Canceled", ok, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("returned after %v, want under 5s", took)
		}
	})
}
