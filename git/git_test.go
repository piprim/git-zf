package git

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/piprim/git-zf/internal/pkg"
)

func TestCommit(t *testing.T) {
	t.Parallel()

	t.Run("creates a commit with the given message", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("hello"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}

		run := func(args ...string) {
			t.Helper()

			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run("add", "file.txt")

		if err := client.Commit(t.Context(), []byte("feat: basic commit"), CommitOptions{}); err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		var buf bytes.Buffer
		logCmd := exec.Command("git", "log", "--format=%s", "-1")
		logCmd.Dir = dir
		logCmd.Stdout = &buf
		_ = logCmd.Run()

		if strings.TrimSpace(buf.String()) != "feat: basic commit" {
			t.Errorf("got subject %q, want %q", strings.TrimSpace(buf.String()), "feat: basic commit")
		}
	})

	t.Run("with All flag stages only tracked files", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		// Modify the tracked file (base.go was in the initial commit).
		if err := os.WriteFile(filepath.Join(dir, "base.go"), []byte("package modified\n"), 0o644); err != nil {
			t.Fatalf("write base.go: %v", err)
		}

		// Create an untracked file — must NOT end up in the commit.
		if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("should not be staged"), 0o644); err != nil {
			t.Fatalf("write untracked.txt: %v", err)
		}

		if err := client.Commit(t.Context(), []byte("chore: all flag"), CommitOptions{All: true}); err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		// Verify untracked.txt is NOT in the commit tree.
		var buf bytes.Buffer
		showCmd := exec.Command("git", "show", "--stat", "HEAD")
		showCmd.Dir = dir
		showCmd.Stdout = &buf
		_ = showCmd.Run()

		if strings.Contains(buf.String(), "untracked.txt") {
			t.Error("untracked.txt must not be in commit")
		}
		if !strings.Contains(buf.String(), "base.go") {
			t.Error("base.go must be in commit")
		}
	})

	t.Run("appends Signed-off-by trailer with signoff option", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}

		cmd := exec.Command("git", "add", "file.txt")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}

		err := client.Commit(t.Context(), []byte("docs: readme"), CommitOptions{
			Signoff: true,
			Author:  "Alice Dev <alice@example.com>",
		})
		if err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		var buf bytes.Buffer
		logCmd := exec.Command("git", "log", "--format=%B", "-1")
		logCmd.Dir = dir
		logCmd.Stdout = &buf
		_ = logCmd.Run()

		// --signoff appends Signed-off-by using the committer identity (git config user.*),
		// not the overridden Author. newDiskRepo configures "Test User <test@test.com>".
		if !strings.Contains(buf.String(), "Signed-off-by: Test User <test@test.com>") {
			t.Errorf("signoff trailer not found in: %q", buf.String())
		}
	})

	t.Run("overrides the author identity", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}

		addCmd := exec.Command("git", "add", "file.txt")
		addCmd.Dir = dir
		if out, err := addCmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}

		err := client.Commit(t.Context(), []byte("fix: author override"), CommitOptions{
			Author: "Bob Builder <bob@example.com>",
		})
		if err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		var buf bytes.Buffer
		logCmd := exec.Command("git", "log", "--format=%an <%ae>", "-1")
		logCmd.Dir = dir
		logCmd.Stdout = &buf
		_ = logCmd.Run()

		got := strings.TrimSpace(buf.String())
		if got != "Bob Builder <bob@example.com>" {
			t.Errorf("author: got %q, want %q", got, "Bob Builder <bob@example.com>")
		}
	})

	t.Run("amend rewrites the tip commit message", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		run := func(args ...string) {
			t.Helper()

			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}

		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		run("add", "file.txt")

		if err := client.Commit(t.Context(), []byte("feat: to be amended"), CommitOptions{}); err != nil {
			t.Fatalf("initial Commit: %v", err)
		}

		var countBuf bytes.Buffer
		countCmd := exec.Command("git", "rev-list", "--count", "HEAD")
		countCmd.Dir = dir
		countCmd.Stdout = &countBuf
		_ = countCmd.Run()
		countBefore := strings.TrimSpace(countBuf.String())

		if err := client.Commit(t.Context(), []byte("feat: amended message"), CommitOptions{Amend: true}); err != nil {
			t.Fatalf("amend error: %v", err)
		}

		var countBuf2 bytes.Buffer
		countCmd2 := exec.Command("git", "rev-list", "--count", "HEAD")
		countCmd2.Dir = dir
		countCmd2.Stdout = &countBuf2
		_ = countCmd2.Run()
		countAfter := strings.TrimSpace(countBuf2.String())

		if countBefore != countAfter {
			t.Errorf("commit count changed %s → %s (expected no change)", countBefore, countAfter)
		}

		var msgBuf bytes.Buffer
		msgCmd := exec.Command("git", "log", "--format=%s", "-1")
		msgCmd.Dir = dir
		msgCmd.Stdout = &msgBuf
		_ = msgCmd.Run()

		if strings.TrimSpace(msgBuf.String()) != "feat: amended message" {
			t.Errorf("tip message after amend: got %q", strings.TrimSpace(msgBuf.String()))
		}
	})
}

func TestLocalBranchNames(t *testing.T) {
	t.Parallel()

	client, _ := newTestClient(t)

	t.Run("lists the single initial branch", func(t *testing.T) {
		names, err := client.LocalBranchNames()
		if err != nil {
			t.Fatalf("LocalBranchNames: %v", err)
		}
		if len(names) != 1 || names[0] != "master" {
			t.Errorf("LocalBranchNames = %v, want [master]", names)
		}
	})

	t.Run("includes a branch created afterwards", func(t *testing.T) {
		if err := client.CreateBranch("feature/x", "master"); err != nil {
			t.Fatalf("CreateBranch: %v", err)
		}

		names, err := client.LocalBranchNames()
		if err != nil {
			t.Fatalf("LocalBranchNames after create: %v", err)
		}
		if !slices.Equal(names, []string{"feature/x", "master"}) {
			t.Errorf("LocalBranchNames = %v, want [feature/x master]", names)
		}
	})
}

func TestDefaultBaseBranch(t *testing.T) {
	t.Parallel()

	t.Run("falls back to master when no remote HEAD exists", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t)

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "master" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "master")
		}
	})

	t.Run("returns branch from refs/remotes/origin/HEAD", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		// A dangling symref is enough: only the target name is read.
		runGitInDir(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
		client.SetRemote("origin")

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "main" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "main")
		}
	})

	t.Run("keeps slashes in the remote HEAD target", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/release/1.x")
		client.SetRemote("origin")

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "release/1.x" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "release/1.x")
		}
	})

	t.Run("falls back to main when master ref is absent", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "checkout", "-q", "-b", "main")
		runGitInDir(t, dir, "branch", "-D", "master")

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "main" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "main")
		}
	})

	t.Run("uses configured remote instead of origin for HEAD lookup", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "symbolic-ref", "refs/remotes/pi/HEAD", "refs/remotes/pi/develop")
		client.SetRemote("pi")

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "develop" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "develop")
		}
	})

	t.Run("a pinned base wins over the remote HEAD", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
		client.SetRemote("origin")
		client.SetBaseBranch("develop")

		base, err := client.DefaultBaseBranch()
		if err != nil {
			t.Fatalf("DefaultBaseBranch: %v", err)
		}
		if base != "develop" {
			t.Errorf("DefaultBaseBranch = %q, want %q", base, "develop")
		}
	})

	t.Run("errors when neither main nor master exists", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "checkout", "-q", "-b", "trunk")
		runGitInDir(t, dir, "branch", "-D", "master")

		if _, err := client.DefaultBaseBranch(); err == nil {
			t.Fatal("DefaultBaseBranch: want error, got nil")
		}
	})
}

func TestIsMergedInto(t *testing.T) {
	t.Parallel()

	t.Run("returns true after fast-forward merge", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)

		run := func(args ...string) {
			t.Helper()

			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}

		run("checkout", "-b", "feature/y")

		if err := os.WriteFile(filepath.Join(dir, "feat.txt"), []byte("content"), 0o644); err != nil {
			t.Fatalf("write feat.txt: %v", err)
		}
		run("add", "feat.txt")
		run("commit", "-m", "feat: add feature")
		run("checkout", "main")
		run("merge", "--ff-only", "feature/y")

		merged, err := client.IsMergedInto("feature/y", "main")
		if err != nil {
			t.Fatalf("IsMergedInto: %v", err)
		}
		if !merged {
			t.Error("IsMergedInto = false, want true after fast-forward merge")
		}
	})

	t.Run("returns false for an unmerged branch", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)

		run := func(args ...string) {
			t.Helper()

			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}

		run("checkout", "-b", "feature/z")

		if err := os.WriteFile(filepath.Join(dir, "unmerged.txt"), []byte("content"), 0o644); err != nil {
			t.Fatalf("write unmerged.txt: %v", err)
		}
		run("add", "unmerged.txt")
		run("commit", "-m", "feat: unmerged")
		run("checkout", "main")

		merged, err := client.IsMergedInto("feature/z", "main")
		if err != nil {
			t.Fatalf("IsMergedInto: %v", err)
		}
		if merged {
			t.Error("IsMergedInto = true, want false for unmerged branch")
		}
	})

	t.Run("uses configured remote for tracking ref fallback", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)

		// feature and pi/main both point at the initial commit; there is no
		// local main, so the base must resolve through the remote-tracking ref.
		runGitInDir(t, dir, "checkout", "-q", "-b", "feature")
		runGitInDir(t, dir, "update-ref", "refs/remotes/pi/main", "HEAD")
		client.SetRemote("pi")

		merged, err := client.IsMergedInto("feature", "main")
		if err != nil {
			t.Fatalf("IsMergedInto: %v", err)
		}
		if !merged {
			t.Error("IsMergedInto = false, want true")
		}
	})
}

func TestCreateBranch(t *testing.T) {
	t.Parallel()

	t.Run("creates branch and switches HEAD", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t)

		const name = "ABC-42@feat@add-oauth-login@550e8400"
		if err := client.CreateBranch(name, "master"); err != nil {
			t.Fatalf("CreateBranch: %v", err)
		}

		got, err := client.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}
		if got != name {
			t.Errorf("HEAD = %q, want new branch", got)
		}
	})

	t.Run("succeeds even with unstaged working-tree changes", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		writeFile(t, dir, "base.txt", "unstaged change\n")

		const name = "42@fix@some-fix@aabbccdd"
		if err := client.CreateBranch(name, "master"); err != nil {
			t.Fatalf("CreateBranch with unstaged changes: %v", err)
		}

		got, err := client.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}
		if got != name {
			t.Errorf("HEAD = %q, want new branch", got)
		}

		dirty, err := client.IsDirty(t.Context())
		if err != nil {
			t.Fatalf("IsDirty: %v", err)
		}
		if !dirty {
			t.Error("unstaged change was lost by CreateBranch")
		}
	})

	t.Run("starts from a base that exists only as a remote-tracking ref", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "commit", "--allow-empty", "-m", "chore: parent tip")
		runGitInDir(t, dir, "update-ref", "refs/remotes/pi/parent", "HEAD")
		runGitInDir(t, dir, "reset", "-q", "--hard", "HEAD~1")
		client.SetRemote("pi")

		if err := client.CreateBranch("child", "parent"); err != nil {
			t.Fatalf("CreateBranch: %v", err)
		}

		got, err := client.ResolveRef("refs/heads/child")
		if err != nil {
			t.Fatalf("ResolveRef child: %v", err)
		}
		want, err := client.ResolveRef("refs/remotes/pi/parent")
		if err != nil {
			t.Fatalf("ResolveRef pi/parent: %v", err)
		}
		if got != want {
			t.Errorf("child = %s, want pi/parent %s", got, want)
		}
	})
}

func TestCurrentBranch(t *testing.T) {
	t.Parallel()

	t.Run("returns master for a freshly initialized repo", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t)

		got, err := client.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}
		if got != "master" {
			t.Errorf("CurrentBranch = %q, want %q", got, "master")
		}
	})

	t.Run("returns the issue branch name after CreateBranch", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t)

		const name = "ABC-42@feat@add-oauth-login@a1b2c3d4"
		if err := client.CreateBranch(name, "master"); err != nil {
			t.Fatalf("CreateBranch: %v", err)
		}

		got, err := client.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}
		if got != name {
			t.Errorf("CurrentBranch = %q, want %q", got, name)
		}
	})

	t.Run("returns HEAD on a detached HEAD", func(t *testing.T) {
		t.Parallel()

		client, dir := newTestClient(t)
		runGitInDir(t, dir, "checkout", "-q", "--detach")

		got, err := client.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}
		if got != "HEAD" {
			t.Errorf("CurrentBranch = %q, want %q", got, "HEAD")
		}
	})

	t.Run("returns error for a repo with no commits", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		runGitInDir(t, dir, "init", "-q", "-b", "master")

		client, err := NewClientAt(nil, dir)
		if err != nil {
			t.Fatalf("NewClientAt: %v", err)
		}

		if _, err := client.CurrentBranch(); err == nil {
			t.Error("CurrentBranch on a repo with no commits: expected error, got nil")
		}
	})
}

func TestClientIO_returnsInjectedStreams(t *testing.T) {
	t.Parallel()

	in := bytes.NewBufferString("")
	out := &bytes.Buffer{}
	errW := &bytes.Buffer{}

	c, dir := newDiskRepo(t)
	_ = dir

	c.io = &pkg.IO{In: in, Out: out, Err: errW}

	got := c.IO()
	if got == nil {
		t.Fatal("IO() returned nil")
	}

	if got.In != in || got.Out != out || got.Err != errW {
		t.Errorf("IO() returned a different struct than was injected")
	}
}

func TestIsDirty(t *testing.T) {
	t.Parallel()

	t.Run("returns false for a clean repository", func(t *testing.T) {
		t.Parallel()

		c, _ := newDiskRepo(t)

		dirty, err := c.IsDirty(t.Context())
		if err != nil {
			t.Fatalf("IsDirty: %v", err)
		}

		if dirty {
			t.Error("expected clean repo to report dirty=false")
		}
	})

	t.Run("returns true for a modified tracked file", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		if err := os.WriteFile(filepath.Join(dir, "base.go"), []byte("package other\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}

		dirty, err := c.IsDirty(t.Context())
		if err != nil {
			t.Fatalf("IsDirty: %v", err)
		}

		if !dirty {
			t.Error("expected modified tracked file to report dirty=true")
		}
	})

	t.Run("returns true for a staged change", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}

		stage := exec.CommandContext(t.Context(), "git", "add", "new.go")
		stage.Dir = dir
		if out, err := stage.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}

		dirty, err := c.IsDirty(t.Context())
		if err != nil {
			t.Fatalf("IsDirty: %v", err)
		}

		if !dirty {
			t.Error("expected staged file to report dirty=true")
		}
	})

	t.Run("returns false for untracked files only", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		if err := os.WriteFile(filepath.Join(dir, "scratch.txt"), []byte("note\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}

		dirty, err := c.IsDirty(t.Context())
		if err != nil {
			t.Fatalf("IsDirty: %v", err)
		}

		if dirty {
			t.Error("expected untracked-only repo to report dirty=false")
		}
	})
}

func TestRemote(t *testing.T) {
	t.Parallel()

	addRemote := func(t *testing.T, dir, name string) {
		t.Helper()
		runGitInDir(t, dir, "remote", "add", name, "https://example.com/"+name+".git")
	}

	t.Run("returns empty string for repo with no remotes", func(t *testing.T) {
		t.Parallel()

		c, _ := newTestClient(t)

		remote, err := c.Remote()
		if err != nil {
			t.Fatalf("Remote: %v", err)
		}
		if remote != "" {
			t.Errorf("Remote = %q, want %q", remote, "")
		}
	})

	t.Run("returns the sole remote name", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		addRemote(t, dir, "pi")

		remote, err := c.Remote()
		if err != nil {
			t.Fatalf("Remote: %v", err)
		}
		if remote != "pi" {
			t.Errorf("Remote = %q, want %q", remote, "pi")
		}
	})

	t.Run("returns origin when multiple remotes include origin", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		addRemote(t, dir, "origin")
		addRemote(t, dir, "upstream")

		remote, err := c.Remote()
		if err != nil {
			t.Fatalf("Remote: %v", err)
		}
		if remote != "origin" {
			t.Errorf("Remote = %q, want %q", remote, "origin")
		}
	})

	t.Run("errors when multiple remotes exist with no origin", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		addRemote(t, dir, "pi")
		addRemote(t, dir, "upstream")

		_, err := c.Remote()
		if err == nil {
			t.Fatal("Remote: expected error, got nil")
		}
		if !strings.Contains(err.Error(), "branch.remote") {
			t.Errorf("error %q does not mention branch.remote config key", err.Error())
		}
	})

	t.Run("SetRemote pins the name, bypassing detection", func(t *testing.T) {
		t.Parallel()

		c, _ := newTestClient(t)
		c.SetRemote("pi")

		remote, err := c.Remote()
		if err != nil {
			t.Fatalf("Remote: %v", err)
		}
		if remote != "pi" {
			t.Errorf("Remote = %q, want %q", remote, "pi")
		}
	})

	t.Run("caches result on second call", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		addRemote(t, dir, "pi")

		r1, err := c.Remote()
		if err != nil {
			t.Fatalf("first Remote: %v", err)
		}
		// Simulate the remote disappearing — cache should win.
		runGitInDir(t, dir, "remote", "remove", "pi")
		r2, err := c.Remote()
		if err != nil {
			t.Fatalf("second Remote: %v", err)
		}
		if r1 != r2 {
			t.Errorf("second call = %q, want cached %q", r2, r1)
		}
	})

	t.Run("caches no-remote result on second call", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)

		// First call: no remotes → ("", nil)
		r1, err := c.Remote()
		if err != nil {
			t.Fatalf("first Remote: %v", err)
		}
		if r1 != "" {
			t.Fatalf("first Remote = %q, want empty", r1)
		}

		// Add a remote — second call must return cached "" (not re-detect)
		addRemote(t, dir, "pi")

		r2, err := c.Remote()
		if err != nil {
			t.Fatalf("second Remote: %v", err)
		}
		if r2 != "" {
			t.Errorf("second Remote = %q, want cached empty string", r2)
		}
	})
}

func TestCheckout(t *testing.T) {
	t.Parallel()

	t.Run("switches HEAD to the target branch", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		newBranch := exec.CommandContext(t.Context(), "git", "checkout", "-b", "feature-x")
		newBranch.Dir = dir
		if out, err := newBranch.CombinedOutput(); err != nil {
			t.Fatalf("create feature-x: %v\n%s", err, out)
		}

		if err := c.Checkout(t.Context(), "main"); err != nil {
			t.Fatalf("Checkout main: %v", err)
		}

		got, err := c.CurrentBranch()
		if err != nil {
			t.Fatalf("CurrentBranch: %v", err)
		}

		if got != "main" {
			t.Errorf("CurrentBranch = %q, want %q", got, "main")
		}
	})

	t.Run("does not fire post-checkout hook when already on target branch", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		hookPath := filepath.Join(dir, ".git", "hooks", "post-checkout")
		markerPath := filepath.Join(dir, "post-checkout-fired")
		hook := "#!/bin/sh\ntouch " + markerPath + "\n"
		if err := os.WriteFile(hookPath, []byte(hook), 0o755); err != nil {
			t.Fatalf("write post-checkout hook: %v", err)
		}

		if err := c.Checkout(t.Context(), "main"); err != nil {
			t.Fatalf("Checkout main (already on main): %v", err)
		}

		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Errorf("post-checkout hook should NOT fire when already on target branch, stat err = %v", err)
		}
	})
}

func TestRepoName(t *testing.T) {
	t.Parallel()

	t.Run("returns last segment of HTTPS remote URL without .git suffix", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run("remote", "add", "origin", "https://github.com/piprim/git-zf.git")

		name, err := c.RepoName()
		if err != nil {
			t.Fatalf("RepoName: %v", err)
		}
		if name != "git-zf" {
			t.Errorf("got %q, want %q", name, "git-zf")
		}
	})

	t.Run("returns last segment of SSH remote URL without .git suffix", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run("remote", "add", "origin", "git@github.com:piprim/git-zf.git")

		name, err := c.RepoName()
		if err != nil {
			t.Fatalf("RepoName: %v", err)
		}
		if name != "git-zf" {
			t.Errorf("got %q, want %q", name, "git-zf")
		}
	})

	t.Run("falls back to directory name when no remote", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)

		name, err := c.RepoName()
		if err != nil {
			t.Fatalf("RepoName: %v", err)
		}
		if name != filepath.Base(dir) {
			t.Errorf("got %q, want %q", name, filepath.Base(dir))
		}
	})
}

func TestCreateWorktree(t *testing.T) {
	t.Parallel()

	t.Run("worktrees inside the repo are excluded from the main tree once", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)
		for _, b := range []string{"feat/9-a", "feat/9-b"} {
			if err := c.CreateWorktree(t.Context(), b, "main", filepath.Join(dir, ".worktrees", filepath.Base(b))); err != nil {
				t.Fatalf("CreateWorktree %s: %v", b, err)
			}
		}

		out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
		if err != nil {
			t.Fatalf("git status: %v", err)
		}
		if len(out) != 0 {
			t.Errorf("main tree is not clean:\n%s", out)
		}

		exclude, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
		if err != nil {
			t.Fatalf("read exclude: %v", err)
		}
		if n := strings.Count(string(exclude), "/.worktrees/\n"); n != 1 {
			t.Errorf("exclude has %d /.worktrees/ lines, want 1:\n%s", n, exclude)
		}
	})

	t.Run("creates a linked worktree at the given path", func(t *testing.T) {
		t.Parallel()

		c, dir := newDiskRepo(t)
		worktreePath := filepath.Join(t.TempDir(), "myrepo--feat-123-thing")

		if err := c.CreateWorktree(t.Context(), "feat/123-thing", "main", worktreePath); err != nil {
			t.Fatalf("CreateWorktree: %v", err)
		}

		// The worktree directory must exist.
		if _, err := os.Stat(worktreePath); err != nil {
			t.Fatalf("worktree dir not created: %v", err)
		}

		// The branch must exist in the main repo.
		var buf bytes.Buffer
		cmd := exec.Command("git", "branch", "--list", "feat/123-thing")
		cmd.Dir = dir
		cmd.Stdout = &buf
		if err := cmd.Run(); err != nil {
			t.Fatalf("git branch --list: %v", err)
		}
		if !strings.Contains(buf.String(), "feat/123-thing") {
			t.Errorf("branch feat/123-thing not found in main repo")
		}
	})

	t.Run("returns error when branch already exists", func(t *testing.T) {
		t.Parallel()

		c, _ := newDiskRepo(t)
		// "main" already exists.
		err := c.CreateWorktree(t.Context(), "main", "main", filepath.Join(t.TempDir(), "conflict"))
		if err == nil {
			t.Fatal("expected error for duplicate branch, got nil")
		}
	})
}

func TestBranchExists(t *testing.T) {
	t.Parallel()

	client, _ := newTestClient(t)

	if err := client.CreateBranch("feat-x", "master"); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	t.Run("existing branch returns true", func(t *testing.T) {
		t.Parallel()

		ok, err := client.BranchExists("feat-x")
		if err != nil {
			t.Fatalf("BranchExists: %v", err)
		}
		if !ok {
			t.Error("BranchExists(feat-x) = false, want true")
		}
	})

	t.Run("missing branch returns false", func(t *testing.T) {
		t.Parallel()

		ok, err := client.BranchExists("does-not-exist")
		if err != nil {
			t.Fatalf("BranchExists: %v", err)
		}
		if ok {
			t.Error("BranchExists(does-not-exist) = true, want false")
		}
	})
}

func TestSafeDeleteBranch(t *testing.T) {
	t.Parallel()

	t.Run("deletes a fully-merged branch", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		runGitInDir(t, dir, "branch", "feature-merged") // points at HEAD, fully merged into HEAD

		if err := c.SafeDeleteBranch("feature-merged"); err != nil {
			t.Fatalf("SafeDeleteBranch: %v", err)
		}

		names, err := c.LocalBranchNames()
		if err != nil {
			t.Fatalf("LocalBranchNames: %v", err)
		}
		for _, n := range names {
			if n == "feature-merged" {
				t.Fatalf("branch still present: %v", names)
			}
		}
	})

	t.Run("returns ErrBranchNotMerged when branch has unique commits", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		runGitInDir(t, dir, "checkout", "-b", "feature-divergent")
		writeFile(t, dir, "f.txt", "x")
		runGitInDir(t, dir, "add", "f.txt")
		runGitInDir(t, dir, "commit", "-m", "divergent")
		runGitInDir(t, dir, "checkout", "master")

		err := c.SafeDeleteBranch("feature-divergent")
		if !errors.Is(err, ErrBranchNotMerged) {
			t.Fatalf("got %v, want ErrBranchNotMerged", err)
		}
	})
}

func TestForceDeleteBranch(t *testing.T) {
	t.Parallel()

	t.Run("deletes even when not merged", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)
		runGitInDir(t, dir, "checkout", "-b", "feature-abandoned")
		writeFile(t, dir, "f.txt", "x")
		runGitInDir(t, dir, "add", "f.txt")
		runGitInDir(t, dir, "commit", "-m", "abandoned")
		runGitInDir(t, dir, "checkout", "master")

		if err := c.ForceDeleteBranch("feature-abandoned"); err != nil {
			t.Fatalf("ForceDeleteBranch: %v", err)
		}

		names, err := c.LocalBranchNames()
		if err != nil {
			t.Fatalf("LocalBranchNames: %v", err)
		}
		for _, n := range names {
			if n == "feature-abandoned" {
				t.Fatalf("branch still present: %v", names)
			}
		}
	})

	t.Run("returns error when branch does not exist", func(t *testing.T) {
		t.Parallel()

		c, _ := newTestClient(t)
		if err := c.ForceDeleteBranch("does-not-exist"); err == nil {
			t.Fatal("want error, got nil")
		}
	})
}

func TestGitDir(t *testing.T) {
	t.Run("regular repo returns <root>/.git", func(t *testing.T) {
		c, dir := newTestClient(t)

		got, err := c.GitDir()
		if err != nil {
			t.Fatalf("GitDir: %v", err)
		}

		want := filepath.Join(dir, ".git")
		// Real filesystems may differ in symlink resolution between TempDir and the
		// path git prints. Compare resolved paths to dodge that.
		gotResolved, _ := filepath.EvalSymlinks(got)
		wantResolved, _ := filepath.EvalSymlinks(want)
		if gotResolved != wantResolved {
			t.Fatalf("GitDir = %q, want %q (resolved: %q vs %q)", got, want, gotResolved, wantResolved)
		}
	})

	t.Run("submodule returns parent <root>/.git/modules/<name>", func(t *testing.T) {
		// Create a parent repo + a separate "remote" we can add as a submodule.
		_, parentDir := newTestClient(t)
		_, remoteDir := newTestClient(t)

		// Recent git refuses to add a local-path submodule without this.
		runGitInDir(t, parentDir, "-c", "protocol.file.allow=always",
			"submodule", "add", remoteDir, "sub")
		runGitInDir(t, parentDir, "commit", "-m", "add submodule")

		subDir := filepath.Join(parentDir, "sub")

		// Inside the submodule, <subDir>/.git is a gitlink FILE — verify the
		// premise so this test would fail loudly if git's submodule layout
		// changes in a future version.
		info, err := os.Stat(filepath.Join(subDir, ".git"))
		if err != nil {
			t.Fatalf("stat sub/.git: %v", err)
		}
		if info.IsDir() {
			t.Fatalf("sub/.git is a directory — submodule layout changed; test premise invalid")
		}

		// Construct a Client pointing at the submodule worktree and resolve GitDir.
		c, err := NewClientAt(nil, subDir)
		if err != nil {
			t.Fatalf("NewClientAt(sub): %v", err)
		}

		got, err := c.GitDir()
		if err != nil {
			t.Fatalf("GitDir: %v", err)
		}

		gotResolved, _ := filepath.EvalSymlinks(got)
		wantPrefix, _ := filepath.EvalSymlinks(filepath.Join(parentDir, ".git", "modules"))
		if !strings.HasPrefix(gotResolved, wantPrefix) {
			t.Fatalf("GitDir = %q, want path under %q", got, wantPrefix)
		}

		// And the resolved GitDir is actually a directory (the bug was that
		// downstream code joined ".git" to the worktree and got a file).
		dirInfo, err := os.Stat(got)
		if err != nil {
			t.Fatalf("stat resolved GitDir: %v", err)
		}
		if !dirInfo.IsDir() {
			t.Fatalf("resolved GitDir %q is not a directory", got)
		}
	})
}

func TestHooksDir(t *testing.T) {
	resolved := func(t *testing.T, path string) string {
		t.Helper()

		// The hooks directory may not exist yet: resolve its parent.
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			t.Fatalf("resolve %s: %v", path, err)
		}

		return filepath.Join(parent, filepath.Base(path))
	}

	t.Run("regular repo returns <root>/.git/hooks", func(t *testing.T) {
		c, dir := newTestClient(t)

		got, err := c.HooksDir()
		if err != nil {
			t.Fatalf("HooksDir: %v", err)
		}
		if want := filepath.Join(dir, ".git", "hooks"); resolved(t, got) != resolved(t, want) {
			t.Fatalf("HooksDir = %q, want %q", got, want)
		}
	})

	t.Run("submodule returns parent <root>/.git/modules/<name>/hooks", func(t *testing.T) {
		_, parentDir := newTestClient(t)
		_, remoteDir := newTestClient(t)

		// Recent git refuses to add a local-path submodule without this.
		runGitInDir(t, parentDir, "-c", "protocol.file.allow=always",
			"submodule", "add", remoteDir, "sub")

		c, err := NewClientAt(nil, filepath.Join(parentDir, "sub"))
		if err != nil {
			t.Fatalf("NewClientAt(sub): %v", err)
		}

		got, err := c.HooksDir()
		if err != nil {
			t.Fatalf("HooksDir: %v", err)
		}
		if want := filepath.Join(parentDir, ".git", "modules", "sub", "hooks"); resolved(t, got) != resolved(t, want) {
			t.Fatalf("HooksDir = %q, want %q", got, want)
		}
	})

	t.Run("core.hooksPath relative to the working tree root", func(t *testing.T) {
		c, dir := newTestClient(t)
		runGitInDir(t, dir, "config", "core.hooksPath", ".githooks")

		got, err := c.HooksDir()
		if err != nil {
			t.Fatalf("HooksDir: %v", err)
		}
		if want := filepath.Join(dir, ".githooks"); resolved(t, got) != resolved(t, want) {
			t.Fatalf("HooksDir = %q, want %q", got, want)
		}
	})
}

func TestAuthors(t *testing.T) {
	t.Parallel()

	t.Run("returns the seed author after a single commit", func(t *testing.T) {
		t.Parallel()

		c, _ := newTestClient(t)

		got, err := c.Authors(t.Context())
		if err != nil {
			t.Fatalf("Authors: %v", err)
		}

		want := []string{"Test User <test@test.com>"}
		if !slices.Equal(got, want) {
			t.Errorf("Authors = %q, want %q", got, want)
		}
	})

	t.Run("deduplicates repeated authors", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)

		// Two extra commits by the same seed author.
		runGitInDir(t, dir, "commit", "--allow-empty", "-m", "chore: empty 1")
		runGitInDir(t, dir, "commit", "--allow-empty", "-m", "chore: empty 2")

		got, err := c.Authors(t.Context())
		if err != nil {
			t.Fatalf("Authors: %v", err)
		}

		want := []string{"Test User <test@test.com>"}
		if !slices.Equal(got, want) {
			t.Errorf("Authors = %q, want %q", got, want)
		}
	})

	t.Run("lists every distinct author across the history", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)

		// Two more authors, each with one commit. shortlog -n orders by
		// commit count desc, so the seed (2 commits below) sorts first.
		runGitInDir(t, dir, "commit", "--allow-empty", "-m", "chore: seed extra")
		runGitInDir(t, dir, "commit", "--allow-empty",
			"--author=Alice Example <alice@example.com>", "-m", "chore: alice")
		runGitInDir(t, dir, "commit", "--allow-empty",
			"--author=Bob Example <bob@example.com>", "-m", "chore: bob")

		got, err := c.Authors(t.Context())
		if err != nil {
			t.Fatalf("Authors: %v", err)
		}

		want := []string{
			"Test User <test@test.com>",
			"Alice Example <alice@example.com>",
			"Bob Example <bob@example.com>",
		}
		if !slices.Equal(got, want) {
			t.Errorf("Authors = %q, want %q", got, want)
		}
	})

	t.Run("surfaces authors reachable only from non-HEAD refs (--all)", func(t *testing.T) {
		t.Parallel()

		c, dir := newTestClient(t)

		// Create a sibling branch with a commit by a third party, then
		// switch back. The new commit is NOT in HEAD's ancestry, but
		// shortlog --all must still surface its author.
		runGitInDir(t, dir, "checkout", "-q", "-b", "sidequest")
		runGitInDir(t, dir, "commit", "--allow-empty",
			"--author=Carol Sidequest <carol@example.com>", "-m", "chore: carol")
		runGitInDir(t, dir, "checkout", "-q", "master")

		got, err := c.Authors(t.Context())
		if err != nil {
			t.Fatalf("Authors: %v", err)
		}

		if !slices.Contains(got, "Carol Sidequest <carol@example.com>") {
			t.Errorf("Authors = %q, missing Carol from sidequest branch", got)
		}
	})

	t.Run("succeeds on a repo with no refs and returns only the configured identity", func(t *testing.T) {
		t.Parallel()

		// Brand-new repo with no commits. `git shortlog --all` exits
		// non-zero here; Authors() must swallow that ExitError and fall
		// back to "just the configured identity". Setting local user.*
		// overrides whatever /etc/gitconfig holds on the test machine,
		// so the assertion is deterministic.
		dir := t.TempDir()
		runGitInDir(t, dir, "init", "-q", "-b", "master")
		runGitInDir(t, dir, "config", "user.name", "Empty Repo")
		runGitInDir(t, dir, "config", "user.email", "empty@example.com")

		c, err := NewClientAt(nil, dir)
		if err != nil {
			t.Fatalf("NewClientAt: %v", err)
		}

		got, err := c.Authors(t.Context())
		if err != nil {
			t.Fatalf("Authors: %v", err)
		}

		want := []string{"Empty Repo <empty@example.com>"}
		if !slices.Equal(got, want) {
			t.Errorf("Authors = %q, want %q", got, want)
		}
	})
}

// newTestClient initialises a real on-disk git repo in a temp dir with one
// initial commit on "master" and returns a Client + the repo directory.
// The repo uses "master" (not "main") so it matches the prune-tracker tests
// which branch off master by convention.
func newTestClient(t *testing.T) (*Client, string) {
	t.Helper()

	dir := t.TempDir()

	runGitInDir(t, dir, "init", "-q", "-b", "master")
	runGitInDir(t, dir, "config", "user.name", "Test User")
	runGitInDir(t, dir, "config", "user.email", "test@test.com")
	runGitInDir(t, dir, "config", "commit.gpgsign", "false")

	writeFile(t, dir, "base.txt", "base\n")
	runGitInDir(t, dir, "add", "base.txt")
	runGitInDir(t, dir, "commit", "-m", "chore: init")

	c, err := NewClientAt(nil, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}

	return c, dir
}

// runGitInDir runs git with the given args inside dir, failing the test on
// non-zero exit.
func runGitInDir(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// writeFile writes content to name inside dir, failing the test on error.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("writeFile %s: %v", name, err)
	}
}

func TestCommitsAhead(t *testing.T) {
	t.Parallel()

	client, dir := newDiskRepo(t)

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	t.Run("returns 0 when branches are equal", func(t *testing.T) {
		n, err := client.CommitsAhead(t.Context(), "main", "main")
		if err != nil {
			t.Fatalf("CommitsAhead: %v", err)
		}
		if n != 0 {
			t.Errorf("got %d, want 0", n)
		}
	})

	t.Run("returns count of extra commits on feature branch", func(t *testing.T) {
		run("checkout", "-b", "feature/99")
		run("commit", "--allow-empty", "-m", "commit A")
		run("commit", "--allow-empty", "-m", "commit B")

		n, err := client.CommitsAhead(t.Context(), "feature/99", "main")
		if err != nil {
			t.Fatalf("CommitsAhead: %v", err)
		}
		if n != 2 {
			t.Errorf("got %d, want 2", n)
		}
		run("checkout", "main")
	})

	t.Run("returns 0 when base is ahead of branch", func(t *testing.T) {
		n, err := client.CommitsAhead(t.Context(), "main", "feature/99")
		if err != nil {
			t.Fatalf("CommitsAhead: %v", err)
		}
		if n != 0 {
			t.Errorf("main is not ahead of feature/99 in this direction; got %d, want 0", n)
		}
	})
}

func TestConfigUser(t *testing.T) {
	t.Parallel()

	client, _ := newDiskRepo(t)

	t.Run("returns identity from git config", func(t *testing.T) {
		identity, err := client.ConfigUser(t.Context())
		if err != nil {
			t.Fatalf("ConfigUser: %v", err)
		}
		// newDiskRepo sets user.name="Test User" and user.email="test@test.com"
		if identity != "Test User <test@test.com>" {
			t.Errorf("got %q, want %q", identity, "Test User <test@test.com>")
		}
	})
}

func TestCommitIncludeUntracked(t *testing.T) {
	t.Parallel()

	// showStat returns `git show --stat HEAD` output for dir.
	showStat := func(t *testing.T, dir string) string {
		t.Helper()

		var buf bytes.Buffer
		cmd := exec.Command("git", "show", "--stat", "HEAD")
		cmd.Dir = dir
		cmd.Stdout = &buf
		if err := cmd.Run(); err != nil {
			t.Fatalf("git show: %v", err)
		}

		return buf.String()
	}

	t.Run("stages and commits an untracked file", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		writeFile(t, dir, "fresh.go", "package main\n")

		if err := client.Commit(t.Context(), []byte("feat: add fresh"), CommitOptions{IncludeUntracked: true}); err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		if out := showStat(t, dir); !strings.Contains(out, "fresh.go") {
			t.Errorf("fresh.go must be in the commit; got:\n%s", out)
		}
	})

	t.Run("no untracked files is a no-op and the commit still succeeds", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		// Stage a tracked change so the commit has content; no untracked files exist.
		writeFile(t, dir, "base.go", "package changed\n")
		runGitInDir(t, dir, "add", "base.go")

		if err := client.Commit(t.Context(), []byte("chore: no untracked"), CommitOptions{IncludeUntracked: true}); err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		if out := showStat(t, dir); !strings.Contains(out, "base.go") {
			t.Errorf("base.go must be in the commit; got:\n%s", out)
		}
	})

	t.Run("composes with All: tracked edit and untracked file both land in the commit", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		writeFile(t, dir, "base.go", "package modified\n") // tracked, worktree-modified (unstaged)
		writeFile(t, dir, "fresh.go", "package main\n")    // untracked

		err := client.Commit(t.Context(), []byte("feat: all + untracked"), CommitOptions{All: true, IncludeUntracked: true})
		if err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		out := showStat(t, dir)
		if !strings.Contains(out, "base.go") {
			t.Errorf("base.go (tracked edit via --all) must be in the commit; got:\n%s", out)
		}
		if !strings.Contains(out, "fresh.go") {
			t.Errorf("fresh.go (untracked) must be in the commit; got:\n%s", out)
		}
	})

	t.Run("respects .gitignore: an ignored untracked file is not staged", func(t *testing.T) {
		t.Parallel()

		client, dir := newDiskRepo(t)
		client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

		writeFile(t, dir, ".gitignore", "ignored.txt\n")
		writeFile(t, dir, "ignored.txt", "secret\n")
		writeFile(t, dir, "fresh.go", "package main\n")

		if err := client.Commit(t.Context(), []byte("feat: respect gitignore"), CommitOptions{IncludeUntracked: true}); err != nil {
			t.Fatalf("Commit error: %v", err)
		}

		out := showStat(t, dir)
		if !strings.Contains(out, "fresh.go") {
			t.Errorf("fresh.go must be in the commit; got:\n%s", out)
		}
		if strings.Contains(out, "ignored.txt") {
			t.Errorf("ignored.txt must NOT be in the commit; got:\n%s", out)
		}
	})
}

// TestCommitIncludeUntrackedRollback verifies that when --include-untracked
// stages files but the commit then fails (here: a rejecting pre-commit hook),
// the files it staged are rolled back to untracked so the user's next commit
// does not silently include them — while any change that was already staged
// beforehand is left untouched.
func TestCommitIncludeUntrackedRollback(t *testing.T) {
	t.Parallel()

	client, dir := newDiskRepo(t)
	client.io = &pkg.IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

	// Rejecting pre-commit hook so the commit aborts after staging.
	hookDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatalf("mkdir hooks: %v", err)
	}
	writeFile(t, hookDir, "pre-commit", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(hookDir, "pre-commit"), 0o755); err != nil {
		t.Fatalf("chmod hook: %v", err)
	}

	// A change staged BEFORE the commit that must survive the rollback.
	writeFile(t, dir, "prestaged.go", "package main\n")
	runGitInDir(t, dir, "add", "prestaged.go")

	// An untracked file that -u stages and must roll back on failure.
	writeFile(t, dir, "fresh.go", "package main\n")

	err := client.Commit(t.Context(), []byte("feat: will be rejected"), CommitOptions{IncludeUntracked: true})

	var buf bytes.Buffer
	st := exec.CommandContext(t.Context(), "git", "status", "--porcelain")
	st.Dir = dir
	st.Stdout = &buf
	if e := st.Run(); e != nil {
		t.Fatalf("git status: %v", e)
	}
	status := buf.String()

	t.Run("commit returns an error when the hook rejects", func(t *testing.T) {
		if err == nil {
			t.Error("Commit should return an error when the pre-commit hook rejects")
		}
	})

	t.Run("staged untracked file is rolled back to untracked", func(t *testing.T) {
		if !strings.Contains(status, "?? fresh.go") {
			t.Errorf("fresh.go should be untracked again after rollback; status:\n%s", status)
		}
	})

	t.Run("pre-existing staged change is preserved", func(t *testing.T) {
		if !strings.Contains(status, "A  prestaged.go") {
			t.Errorf("prestaged.go should remain staged after rollback; status:\n%s", status)
		}
	})
}

func TestCreateLocalBranch(t *testing.T) {
	t.Parallel()

	client, cloneDir, originDir := newDiskRepoWithOrigin(t)

	runIn := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
		}
	}

	// Create a feature branch on origin (via a throwaway seed working tree),
	// then make it visible to the clone as a remote-tracking ref only.
	seed := t.TempDir()
	runIn(filepath.Dir(seed), "clone", originDir, filepath.Base(seed))
	runIn(seed, "config", "user.name", "Seed")
	runIn(seed, "config", "user.email", "seed@test.com")
	runIn(seed, "config", "commit.gpgsign", "false")
	runIn(seed, "checkout", "-b", "ABC-1@feat@thing")
	if err := os.WriteFile(filepath.Join(seed, "f.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	runIn(seed, "add", "f.go")
	runIn(seed, "commit", "-m", "feat: thing")
	runIn(seed, "push", "origin", "ABC-1@feat@thing")

	runIn(cloneDir, "fetch", "origin")

	t.Run("before: local branch absent", func(t *testing.T) {
		exists, err := client.BranchExists("ABC-1@feat@thing")
		if err != nil {
			t.Fatalf("BranchExists: %v", err)
		}
		if exists {
			t.Fatalf("expected local branch absent before materialize")
		}
	})

	t.Run("CreateLocalBranch materializes from origin ref", func(t *testing.T) {
		if err := client.CreateLocalBranch(t.Context(), "ABC-1@feat@thing", "origin/ABC-1@feat@thing"); err != nil {
			t.Fatalf("CreateLocalBranch: %v", err)
		}
		local, err := client.ResolveRef("refs/heads/ABC-1@feat@thing")
		if err != nil {
			t.Fatalf("resolve new local branch: %v", err)
		}
		remote, err := client.ResolveRef("refs/remotes/origin/ABC-1@feat@thing")
		if err != nil {
			t.Fatalf("resolve origin ref: %v", err)
		}
		if local != remote {
			t.Errorf("local %s != origin %s", local, remote)
		}
	})
}

func TestCommitterDates(t *testing.T) {
	t.Parallel()

	c, dir := newTestClient(t)
	runGitInDir(t, dir, "checkout", "-q", "-b", "feat-x")
	writeFile(t, dir, "x.txt", "x\n")
	runGitInDir(t, dir, "add", "x.txt")
	runGitInDir(t, dir, "commit", "-q", "-m", "feat: x")

	dates, err := c.CommitterDates(t.Context(), "refs/heads/")

	t.Run("returns no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("CommitterDates: %v", err)
		}
	})
	t.Run("has one entry per local branch", func(t *testing.T) {
		if len(dates) != 2 {
			t.Errorf("len = %d, want 2: %v", len(dates), dates)
		}
	})
	t.Run("keys are full refnames", func(t *testing.T) {
		if _, ok := dates["refs/heads/feat-x"]; !ok {
			t.Errorf("no refs/heads/feat-x in %v", dates)
		}
	})
	t.Run("feat-x is not before master", func(t *testing.T) {
		if dates["refs/heads/feat-x"].Before(dates["refs/heads/master"]) {
			t.Errorf("feat-x %v before master %v", dates["refs/heads/feat-x"], dates["refs/heads/master"])
		}
	})
	t.Run("an unknown prefix gives an empty map and no error", func(t *testing.T) {
		got, err := c.CommitterDates(t.Context(), "refs/nowhere/")
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want empty, nil", got, err)
		}
	})
}

func TestRenameBranch(t *testing.T) {
	t.Parallel()

	t.Run("renames a branch", func(t *testing.T) {
		c, dir := newTestClient(t)
		runGitInDir(t, dir, "branch", "old")
		if err := c.RenameBranch(t.Context(), "old", "new"); err != nil {
			t.Fatalf("RenameBranch: %v", err)
		}
		names, _ := c.LocalBranchNames()
		if !slices.Equal(names, []string{"master", "new"}) {
			t.Errorf("branches = %v", names)
		}
	})
	t.Run("HEAD follows a renamed checked-out branch", func(t *testing.T) {
		c, _ := newTestClient(t)
		if err := c.RenameBranch(t.Context(), "master", "trunk"); err != nil {
			t.Fatalf("RenameBranch: %v", err)
		}
		if cur, _ := c.CurrentBranch(); cur != "trunk" {
			t.Errorf("current = %q", cur)
		}
	})
	t.Run("renaming onto an existing name errors", func(t *testing.T) {
		c, dir := newTestClient(t)
		runGitInDir(t, dir, "branch", "other")
		if err := c.RenameBranch(t.Context(), "other", "master"); err == nil {
			t.Error("no error")
		}
	})
}

func TestHasCommit(t *testing.T) {
	t.Parallel()

	client, _ := newTestClient(t)
	rev := func(name string) string {
		t.Helper()

		h, err := client.ResolveRef(name)
		if err != nil {
			t.Fatalf("resolve %s: %v", name, err)
		}

		return h.String()
	}

	cases := []struct {
		label string
		sha   string
		want  bool
	}{
		{"a commit", rev("HEAD"), true},
		{"a tree", rev("HEAD^{tree}"), false},
		{"empty", "", false},
		{"garbage", "not-a-sha", false},
		{"an option", "--batch", false},
		{"a well-formed SHA no object has", "1234567890123456789012345678901234567890", false},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()

			if got := client.HasCommit(t.Context(), tc.sha); got != tc.want {
				t.Errorf("HasCommit(%q) = %v, want %v", tc.sha, got, tc.want)
			}
		})
	}
}

func TestRefLog(t *testing.T) {
	t.Parallel()

	client, dir := newTestClient(t)
	first, err := client.ResolveRef("HEAD")
	if err != nil {
		t.Fatalf("resolve HEAD: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "git", "-C", dir,
		"-c", "user.name=T", "-c", "user.email=t@t", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", "second")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	second, err := client.ResolveRef("HEAD")
	if err != nil {
		t.Fatalf("resolve HEAD: %v", err)
	}

	t.Run("the positions of a ref, newest first", func(t *testing.T) {
		t.Parallel()

		got := client.RefLog(t.Context(), "HEAD")
		if len(got) < 2 || got[0] != second.String() || got[1] != first.String() {
			t.Errorf("RefLog = %v, want [%s %s ...]", got, second, first)
		}
	})
	t.Run("a ref without a reflog gives nil", func(t *testing.T) {
		t.Parallel()

		if got := client.RefLog(t.Context(), "refs/heads/no-such-branch"); got != nil {
			t.Errorf("RefLog = %v, want nil", got)
		}
	})
}
