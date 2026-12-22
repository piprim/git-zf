package commit

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tui"
	"github.com/spf13/cobra"
)

// newIssueRepo returns a repo with one commit on master and a client on it.
func newIssueRepo(t *testing.T) (string, *git.Client) {
	t.Helper()

	dir := t.TempDir()
	initRepoOnDisk(t, dir)

	return dir, clientAt(t, dir)
}

// newUnbornRepo returns a repo with no commit, HEAD on the unborn master.
func newUnbornRepo(t *testing.T) (string, *git.Client) {
	t.Helper()

	dir := t.TempDir()
	mustRun(t, dir, "init", "-q", "--initial-branch=master")
	mustRun(t, dir, "config", "user.name", "Test User")
	mustRun(t, dir, "config", "user.email", "test@example.com")
	mustRun(t, dir, "config", "commit.gpgsign", "false")

	return dir, clientAt(t, dir)
}

func clientAt(t *testing.T, dir string) *git.Client {
	t.Helper()

	c, err := git.NewClientAt(nil, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}

	return c
}

// setKey stores id as the sticky issue of branchName, as a hand would.
func setKey(t *testing.T, dir, branchName, id string) {
	t.Helper()
	mustRun(t, dir, "config", "--local", "branch."+branchName+".zf-issue", id)
}

// appendConfig appends raw text to the clone's config file.
func appendConfig(t *testing.T, dir, text string) {
	t.Helper()

	f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func wantHint(t *testing.T, got, want commitpkg.IssueHint) {
	t.Helper()

	if got.IssueID != want.IssueID || got.BranchType != want.BranchType ||
		got.IssueSubject != want.IssueSubject || got.Closing != nil {
		t.Errorf("hint = %+v, want %+v", got, want)
	}
}

func TestIssueHintFromClient_StickyIssue(t *testing.T) {
	t.Parallel()

	t.Run("the key is read on master", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("the key of the current plain branch is the one read", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "99")
		mustRun(t, dir, "checkout", "-q", "-b", "side")
		setKey(t, dir, "side", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("the key is read on an unborn branch", func(t *testing.T) {
		t.Parallel()
		dir, c := newUnbornRepo(t)
		setKey(t, dir, "master", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("a detached HEAD reads no key, not the one of a branch named HEAD", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "--detach")
		setKey(t, dir, "HEAD", "99")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})

	t.Run("a tag named like the branch: the key of branch.<name> is read", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "tag", "master")
		setKey(t, dir, "master", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("a tag named like the branch: a key under heads/<name> is not read", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "tag", "master")
		setKey(t, dir, "heads/master", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})

	t.Run("a git-zf branch name wins over the key", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "ABC-1@feat@x")
		setKey(t, dir, "ABC-1@feat@x", "99")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "ABC-1", BranchType: "feat"})
	})

	t.Run("an unborn git-zf branch name wins over the key", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "--orphan", "12@feat@x")
		setKey(t, dir, "12@feat@x", "99")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12", BranchType: "feat"})
	})

	t.Run("a free name tracked in progress wins over the key", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "feat/login")
		branchtest.SeedAs(t, c, "L1",
			branch.Op{Branch: "feat/login", BranchType: "feat", Title: "Login"}, branch.StatusInProgress)
		setKey(t, dir, "feat/login", "99")

		wantHint(t, issueHintFromClient(t.Context(), c),
			commitpkg.IssueHint{IssueID: "L1", BranchType: "feat", IssueSubject: "Login"})
	})

	t.Run("a free name whose record is closed reads the key", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "feat/login")
		branchtest.SeedAs(t, c, "L1",
			branch.Op{Branch: "feat/login", BranchType: "feat", Title: "Login"}, branch.StatusClosed)
		setKey(t, dir, "feat/login", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("a repo issue gives its short ID and its title, no branch type", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		rec, err := issue.Create(t.Context(), c, issue.NewIssue{Title: "Boot snapshot", BranchType: "test"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		setKey(t, dir, "master", rec.ShortID())

		wantHint(t, issueHintFromClient(t.Context(), c),
			commitpkg.IssueHint{IssueID: rec.ShortID(), IssueSubject: "Boot snapshot"})
	})

	t.Run("a mirrored repo issue gives the tracker's number", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		ctx := t.Context()
		rec, err := issue.Create(ctx, c, issue.NewIssue{Title: "Boot snapshot", BranchType: "test"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		link := &issue.Op{Type: issue.OpLinkTracker, TrackerType: "fake", Project: "zf", TrackerID: "11"}
		if err := issue.Append(ctx, c, rec.ID, link); err != nil {
			t.Fatalf("Append: %v", err)
		}
		setKey(t, dir, "master", rec.ShortID())

		wantHint(t, issueHintFromClient(ctx, c), commitpkg.IssueHint{IssueID: "11", IssueSubject: "Boot snapshot"})
	})

	t.Run("an unknown ID is kept as typed", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "ZZ-404")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "ZZ-404"})
	})

	t.Run("an ID too short to resolve is kept as typed", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "X1")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "X1"})
	})

	t.Run("an ambiguous prefix is kept as typed", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		rec, err := issue.Create(t.Context(), c, issue.NewIssue{Title: "Twin", BranchType: "feat"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		// The same chain under a second ref sharing a 39-character prefix,
		// as TestResolve_Ambiguous does.
		last := "0"
		if rec.ID[39:] == "0" {
			last = "1"
		}
		mustRun(t, dir, "update-ref", "refs/zf/issues/"+rec.ID[:39]+last, rec.ID)
		setKey(t, dir, "master", rec.ID[:10])

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: rec.ID[:10]})
	})

	t.Run("a key with an empty value is not set", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})

	t.Run("a valueless key is not set", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		appendConfig(t, dir, "[branch \"master\"]\n\tzf-issue\n")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})

	t.Run("a key with two values gives the last", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "12")
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "13")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "13"})
	})

	t.Run("@feat@x is a plain branch: no key, zero hint", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "@feat@x")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})

	t.Run("@feat@x is a plain branch: its key is read, no branch type", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "@feat@x")
		setKey(t, dir, "@feat@x", "12")

		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})
}

// A key in the user's global config must never leak into a clone.
func TestIssueHintFromClient_GlobalKeyIgnored(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[branch \"master\"]\n\tzf-issue = 77\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	_, c := newIssueRepo(t)

	t.Run("the hint on master is blank", func(t *testing.T) {
		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})
}

// issueCmd returns a fresh commit command with args parsed: a command per
// call, so that a flag's Changed state never leaks between cases.
func issueCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()

	cmd := New(&config.AppConfig{}).GetRootCmd()
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags(%v): %v", args, err)
	}

	return cmd
}

// keyOf returns the values the clone's config holds for the sticky issue of
// branchName, nil when the key is not set.
func keyOf(t *testing.T, dir, branchName string) []string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "git", "-C", dir,
		"config", "--local", "--get-all", "branch."+branchName+".zf-issue").Output()
	if err != nil {
		return nil
	}

	return strings.Split(strings.TrimRight(string(out), "\n"), "\n")
}

func wantKey(t *testing.T, dir, branchName string, want ...string) {
	t.Helper()

	if got := keyOf(t, dir, branchName); !slices.Equal(got, want) {
		t.Errorf("key of %s = %v, want %v", branchName, got, want)
	}
}

// checkArgs runs checkIssueFlag as the commit command does for args: --issue
// given or not, and its raw value.
func checkArgs(ctx context.Context, t *testing.T, c *git.Client, args ...string) (issueFlag, error) {
	t.Helper()

	flags := issueCmd(t, args...).Flags()
	raw, err := flags.GetString("issue")
	if err != nil {
		t.Fatalf("read --issue: %v", err)
	}

	return checkIssueFlag(ctx, c, flags.Changed("issue"), raw)
}

// checked runs checkIssueFlag with args and fails the test on a refusal.
func checked(t *testing.T, c *git.Client, args ...string) issueFlag {
	t.Helper()

	f, err := checkArgs(t.Context(), t, c, args...)
	if err != nil {
		t.Fatalf("checkIssueFlag(%v): %v", args, err)
	}

	return f
}

// stored is checked followed by store.
func stored(t *testing.T, c *git.Client, args ...string) issueFlag {
	t.Helper()

	f := checked(t, c, args...)
	if err := f.store(t.Context(), c); err != nil {
		t.Fatalf("store(%v): %v", args, err)
	}

	return f
}

func TestIssueFlag(t *testing.T) {
	t.Parallel()

	t.Run("the check writes nothing, the store writes the key", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)

		f := checked(t, c, "--issue", "12")
		if f != (issueFlag{given: true, branch: "master", id: "12"}) {
			t.Fatalf("flag = %+v", f)
		}
		wantKey(t, dir, "master")
		wantHint(t, f.hint(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})

		if err := f.store(t.Context(), c); err != nil {
			t.Fatalf("store: %v", err)
		}
		wantKey(t, dir, "master", "12")
		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("one leading # is dropped, in the flag and in the config", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)

		if f := stored(t, c, "--issue", "#12"); f.id != "12" {
			t.Errorf("id = %q, want 12", f.id)
		}
		wantKey(t, dir, "master", "12")
	})

	t.Run("the hint of a repo issue holds its title before any key is written", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		rec, err := issue.Create(t.Context(), c, issue.NewIssue{Title: "Boot snapshot", BranchType: "test"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}

		f := checked(t, c, "--issue", rec.ShortID())
		wantHint(t, f.hint(t.Context(), c), commitpkg.IssueHint{IssueID: rec.ShortID(), IssueSubject: "Boot snapshot"})
		wantKey(t, dir, "master")
	})

	t.Run("on an unborn branch", func(t *testing.T) {
		t.Parallel()
		dir, c := newUnbornRepo(t)

		stored(t, c, "--issue", "12")
		wantKey(t, dir, "master", "12")
	})

	t.Run("a second issue replaces the first", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "12")

		stored(t, c, "--issue", "13")
		wantKey(t, dir, "master", "13")
	})

	t.Run("an issue replaces two hand-written values", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "12")
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "14")

		stored(t, c, "--issue", "13")
		wantKey(t, dir, "master", "13")
	})

	t.Run("an empty value forgets: blank hint at once, key gone once stored", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "12")

		f := checked(t, c, "--issue", "")
		if f != (issueFlag{given: true, branch: "master"}) {
			t.Fatalf("flag = %+v", f)
		}
		wantKey(t, dir, "master", "12")
		wantHint(t, f.hint(t.Context(), c), commitpkg.IssueHint{})

		if err := f.store(t.Context(), c); err != nil {
			t.Fatalf("store: %v", err)
		}
		wantKey(t, dir, "master")
	})

	t.Run("an empty value forgets two hand-written values", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "12")
		mustRun(t, dir, "config", "--local", "--add", "branch.master.zf-issue", "14")

		stored(t, c, "--issue", "")
		wantKey(t, dir, "master")
	})

	t.Run("an empty value with no key set is not an error", func(t *testing.T) {
		t.Parallel()
		_, c := newIssueRepo(t)

		stored(t, c, "--issue", "")
	})

	t.Run("a tag named like the branch: the key goes under branch.<name>", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "tag", "master")

		stored(t, c, "--issue", "12")
		wantKey(t, dir, "master", "12")
		wantKey(t, dir, "heads/master")
	})

	t.Run("a free name whose record is closed accepts the flag", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "feat/login")
		branchtest.SeedAs(t, c, "L1",
			branch.Op{Branch: "feat/login", BranchType: "feat", Title: "Login"}, branch.StatusClosed)

		stored(t, c, "--issue", "12")
		wantKey(t, dir, "feat/login", "12")
	})

	t.Run("@feat@x is a plain branch and accepts the flag", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		mustRun(t, dir, "checkout", "-q", "-b", "@feat@x")

		stored(t, c, "--issue", "12")
		wantKey(t, dir, "@feat@x", "12")
	})

	t.Run("without the flag a stored key is left alone and read", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"--amend"}} {
			dir, c := newIssueRepo(t)
			setKey(t, dir, "master", "12")

			f := stored(t, c, args...)
			if f.given {
				t.Errorf("args %v: given = true", args)
			}
			wantKey(t, dir, "master", "12")
			wantHint(t, f.hint(t.Context(), c), commitpkg.IssueHint{IssueID: "12"})
		}
	})

	t.Run("--issue alone does not skip the options form", func(t *testing.T) {
		t.Parallel()

		if commitOptions(issueCmd(t, "--issue", "12"), tui.CommitOption{}).Skip {
			t.Error("Skip = true with --issue alone")
		}
		if !commitOptions(issueCmd(t, "--issue", "12", "--amend"), tui.CommitOption{}).Skip {
			t.Error("Skip = false with --amend")
		}
	})

	t.Run("a linked worktree: the key lands in the clone's shared config", func(t *testing.T) {
		t.Parallel()
		dir, _ := newIssueRepo(t)
		wtDir := filepath.Join(t.TempDir(), "wt")
		mustRun(t, dir, "worktree", "add", "-q", "-b", "side", wtDir)
		wt := clientAt(t, wtDir)

		stored(t, wt, "--issue", "12")
		wantKey(t, dir, "side", "12")
		wantHint(t, issueHintFromClient(t.Context(), wt), commitpkg.IssueHint{IssueID: "12"})
	})

	t.Run("a canceled context is an error, not a detached HEAD", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := checkArgs(ctx, t, c, "--issue", "12")
		if err == nil || strings.Contains(err.Error(), "detached") {
			t.Errorf("err = %v", err)
		}
		wantKey(t, dir, "master")
	})

	t.Run("branch chains that cannot be read stop the flag, not the hint", func(t *testing.T) {
		t.Parallel()
		dir, c := newIssueRepo(t)
		setKey(t, dir, "master", "7")
		// A ref of the branch chains naming an object that does not exist.
		refDir := filepath.Join(dir, ".git", "refs", "zf", "branches")
		if err := os.MkdirAll(refDir, 0o750); err != nil {
			t.Fatal(err)
		}
		missing := strings.Repeat("ab", 20) + "\n"
		if err := os.WriteFile(filepath.Join(refDir, "broken"), []byte(missing), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := branch.Find(t.Context(), c, "master"); err == nil {
			t.Fatal("the rig is wrong: branch.Find does not fail")
		}

		if _, err := checkArgs(t.Context(), t, c, "--issue", "12"); err == nil {
			t.Error("--issue 12 accepted with unreadable branch chains")
		}
		wantKey(t, dir, "master", "7")
		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{IssueID: "7"})
	})
}

func TestIssueFlag_Refusals(t *testing.T) {
	t.Parallel()

	const inProgress = "feat/login"

	tests := []struct {
		name string
		// rig prepares the repo and returns the branch whose key must not move.
		rig     func(t *testing.T, dir string, c *git.Client) string
		value   string
		seeded  string // the key stored before the flag, "" for none
		wantErr string
	}{
		{name: "detached HEAD", rig: detach, value: "12", wantErr: "detached"},
		{name: "detached HEAD, forget", rig: detach, value: "", wantErr: "detached"},
		{name: "slash", value: "a/b", seeded: "7", wantErr: "invalid"},
		{name: "at sign", value: "a@b", seeded: "7", wantErr: "invalid"},
		{name: "space", value: "a b", seeded: "7", wantErr: "invalid"},
		{name: "tab", value: "a\tb", seeded: "7", wantErr: "invalid"},
		{name: "newline", value: "a\nb", seeded: "7", wantErr: "invalid"},
		{name: "leading dash", value: "-12", seeded: "7", wantErr: "invalid"},
		{name: "a lone # is a missing ID, not a forget", value: "#", seeded: "7", wantErr: "invalid"},
		{name: "two #", value: "##12", seeded: "7", wantErr: "invalid"},
		{name: "# then a dash", value: "#-12", seeded: "7", wantErr: "invalid"},
		{name: "# then a space", value: "# 12", seeded: "7", wantErr: "invalid"},
		{name: "git-zf branch name", rig: onBranch("ABC-1@feat@x"), value: "12", wantErr: "ABC-1"},
		{name: "git-zf branch name, forget", rig: onBranch("ABC-1@feat@x"), value: "", wantErr: "ABC-1"},
		{
			name: "unborn git-zf branch name",
			rig: func(t *testing.T, dir string, _ *git.Client) string {
				t.Helper()
				mustRun(t, dir, "checkout", "-q", "--orphan", "12@feat@x")

				return "12@feat@x"
			},
			value: "13", wantErr: "issue 12",
		},
		{
			name: "free name tracked in progress",
			rig: func(t *testing.T, dir string, c *git.Client) string {
				t.Helper()
				mustRun(t, dir, "checkout", "-q", "-b", inProgress)
				branchtest.SeedAs(t, c, "L1",
					branch.Op{Branch: inProgress, BranchType: "feat", Title: "Login"}, branch.StatusInProgress)

				return inProgress
			},
			value: "12", wantErr: "L1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir, c := newIssueRepo(t)
			name := "master"
			if tt.rig != nil {
				name = tt.rig(t, dir, c)
			}
			var before []string
			if tt.seeded != "" {
				setKey(t, dir, name, tt.seeded)
				before = []string{tt.seeded}
			}

			_, err := checkArgs(t.Context(), t, c, "--issue", tt.value)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one holding %q", err, tt.wantErr)
			}
			wantKey(t, dir, name, before...)
			wantKey(t, dir, "HEAD")
		})
	}
}

func detach(t *testing.T, dir string, _ *git.Client) string {
	t.Helper()
	mustRun(t, dir, "checkout", "-q", "--detach")

	return "master"
}

func onBranch(name string) func(*testing.T, string, *git.Client) string {
	return func(t *testing.T, dir string, _ *git.Client) string {
		t.Helper()
		mustRun(t, dir, "checkout", "-q", "-b", name)

		return name
	}
}

// --issue "" must not touch a key that lives in the global config alone.
func TestIssueFlag_GlobalKey(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[branch \"master\"]\n\tzf-issue = 77\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	_, c := newIssueRepo(t)

	t.Run("forgetting succeeds and leaves the global file alone", func(t *testing.T) {
		stored(t, c, "--issue", "")

		out, err := exec.CommandContext(t.Context(), "git", "config", "--file", global,
			"--get", "branch.master.zf-issue").Output()
		if err != nil || strings.TrimSpace(string(out)) != "77" {
			t.Errorf("global key = %q, %v; want 77", out, err)
		}
		wantHint(t, issueHintFromClient(t.Context(), c), commitpkg.IssueHint{})
	})
}

// formPlay is what the fake form of runCommit does once it has recorded what
// it was given.
type formPlay int

const (
	formAbort  formPlay = iota // left with Esc
	formSubmit                 // submitted: the commit is really made
)

type commitRun struct {
	defaults tui.CommitOption
	prefill  map[string]any
	called   bool
	err      error
}

func issueTestConfig() *config.AppConfig {
	return &config.AppConfig{
		CommitMessage: config.CommitMessageConfig{
			Items: []config.CommitItem{
				{Name: "scope", Form: "input"},
				{Name: "footer", Form: "multiline"},
			},
		},
	}
}

// runCommit runs `git zf commit args...` in dir with a form that records what
// it receives and then plays form. With a parent, the command runs as itself
// with the parent's context and no flag parsed, as from the home screen.
func runCommit(t *testing.T, dir string, form formPlay, parent *cobra.Command, args ...string) commitRun {
	t.Helper()
	t.Chdir(dir)

	var run commitRun
	c := New(issueTestConfig())
	c.fillForm = func(
		_ context.Context, _ *config.AppConfig, defaults tui.CommitOption,
		_ *commitpkg.History, prefill map[string]any, _ []git.StatusEntry,
	) ([]byte, tui.CommitOption, error) {
		run.called, run.defaults, run.prefill = true, defaults, prefill
		if form == formAbort {
			return nil, tui.CommitOption{}, huh.ErrUserAborted
		}
		defaults.AllowEmpty = true

		return []byte("test: x"), defaults, nil
	}

	cmd := c.GetRootCmd()
	quiet := func(c *cobra.Command) {
		c.SetIn(strings.NewReader(""))
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
	}
	quiet(cmd)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true

	if parent != nil { // the home screen: the command as itself, no flag parsed
		cmd.SetContext(parent.Context())
		run.err = cmd.RunE(cmd, nil)

		return run
	}
	cmd.SetArgs(append(args, "--no-push"))
	run.err = cmd.ExecuteContext(t.Context())

	return run
}

// rejectingHook makes every commit in dir fail, whatever the host's git
// config says about hooks.
func rejectingHook(t *testing.T, dir string) {
	t.Helper()

	hooks := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // a hook must be executable
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustRun(t, dir, "config", "--local", "core.hooksPath", ".git/hooks")
}

func commitCount(t *testing.T, dir string) string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatalf("rev-list: %v", err)
	}

	return strings.TrimSpace(string(out))
}

func TestCommitCmd_Issue(t *testing.T) {
	// Not parallel: runE opens the repository of the working directory.
	refs12 := commitpkg.IssueHint{IssueID: "12"}.Prefill(issueTestConfig().CommitMessage)

	repo := func(t *testing.T, key string) string {
		t.Helper()
		dir, _ := newIssueRepo(t)
		if key != "" {
			setKey(t, dir, "master", key)
		}

		return dir
	}

	t.Run("--issue 12 prefills this commit and keeps the key once submitted", func(t *testing.T) {
		dir := repo(t, "")

		run := runCommit(t, dir, formSubmit, nil, "--issue", "12")
		if run.err != nil || !run.called {
			t.Fatalf("run = %+v", run)
		}
		if !reflect.DeepEqual(run.prefill, refs12) || run.prefill["scope"] != "12" || run.prefill["footer"] != "Refs #12" {
			t.Errorf("prefill = %v, want %v", run.prefill, refs12)
		}
		if run.defaults.Skip {
			t.Error("Skip = true")
		}
		wantKey(t, dir, "master", "12")
		if n := commitCount(t, dir); n != "2" {
			t.Errorf("commits = %s, want 2", n)
		}
	})

	t.Run("--issue '#12' is 12", func(t *testing.T) {
		dir := repo(t, "")

		run := runCommit(t, dir, formSubmit, nil, "--issue", "#12")
		if run.err != nil || !reflect.DeepEqual(run.prefill, refs12) {
			t.Errorf("run = %+v", run)
		}
		wantKey(t, dir, "master", "12")
	})

	t.Run(`--issue "" gives a blank form and removes the key once submitted`, func(t *testing.T) {
		dir := repo(t, "12")

		run := runCommit(t, dir, formSubmit, nil, "--issue", "")
		if run.err != nil || len(run.prefill) != 0 {
			t.Errorf("run = %+v", run)
		}
		wantKey(t, dir, "master")
	})

	t.Run("a stored key prefills a commit without the flag", func(t *testing.T) {
		dir := repo(t, "12")

		run := runCommit(t, dir, formSubmit, nil)
		if run.err != nil || run.prefill["scope"] != "12" || run.defaults.Skip {
			t.Errorf("run = %+v", run)
		}
		wantKey(t, dir, "master", "12")
	})

	aborted := []struct {
		name, key, value string
		want             []string
	}{
		{name: "--issue 12 with no key", value: "12"},
		{name: "--issue 13 over 12", key: "12", value: "13", want: []string{"12"}},
		{name: `--issue "" over 12`, key: "12", value: "", want: []string{"12"}},
	}
	for _, tt := range aborted {
		t.Run("an aborted form writes nothing: "+tt.name, func(t *testing.T) {
			dir := repo(t, tt.key)

			run := runCommit(t, dir, formAbort, nil, "--issue", tt.value)
			if !run.called || !errors.Is(run.err, huh.ErrUserAborted) {
				t.Errorf("run = %+v", run)
			}
			wantKey(t, dir, "master", tt.want...)
			if n := commitCount(t, dir); n != "1" {
				t.Errorf("commits = %s, want 1", n)
			}
		})
	}

	t.Run("a commit a hook rejects keeps the key written", func(t *testing.T) {
		dir := repo(t, "")
		rejectingHook(t, dir)

		run := runCommit(t, dir, formSubmit, nil, "--issue", "12")
		if run.err == nil || commitCount(t, dir) != "1" {
			t.Errorf("run = %+v, commits = %s", run, commitCount(t, dir))
		}
		wantKey(t, dir, "master", "12")
	})

	t.Run("a commit a hook rejects keeps the key forgotten", func(t *testing.T) {
		dir := repo(t, "12")
		rejectingHook(t, dir)

		run := runCommit(t, dir, formSubmit, nil, "--issue", "")
		if run.err == nil || commitCount(t, dir) != "1" {
			t.Errorf("run = %+v, commits = %s", run, commitCount(t, dir))
		}
		wantKey(t, dir, "master")
	})

	t.Run("a commit flag beside --issue still skips the options form", func(t *testing.T) {
		amend := runCommit(t, repo(t, ""), formAbort, nil, "--issue", "12", "--amend")
		if !amend.called || !amend.defaults.Skip || !amend.defaults.Amend {
			t.Errorf("--amend: %+v", amend)
		}
		yes := runCommit(t, repo(t, ""), formAbort, nil, "--issue", "12", "--yes")
		if !yes.called || !yes.defaults.Skip {
			t.Errorf("--yes: %+v", yes)
		}
	})

	t.Run("from the home screen a stored key is read and left alone", func(t *testing.T) {
		dir := repo(t, "12")
		parent := &cobra.Command{Use: "git-zf"}
		parent.SetContext(t.Context())

		run := runCommit(t, dir, formAbort, parent)
		if !run.called || run.prefill["scope"] != "12" || run.defaults.Skip {
			t.Errorf("run = %+v", run)
		}
		wantKey(t, dir, "master", "12")
	})

	unwritable := []struct{ name, key, value string }{
		{name: "--issue 12", value: "12"},
		{name: `--issue ""`, key: "12", value: ""},
	}
	for _, tt := range unwritable {
		t.Run("a key that cannot be written stops the commit: "+tt.name, func(t *testing.T) {
			dir := repo(t, tt.key)
			// git refuses to write a config that another process holds.
			lock := filepath.Join(dir, ".git", "config.lock")
			if err := os.WriteFile(lock, nil, 0o600); err != nil {
				t.Fatal(err)
			}

			run := runCommit(t, dir, formSubmit, nil, "--issue", tt.value)
			if run.err == nil || !strings.Contains(run.err.Error(), "--issue") {
				t.Errorf("err = %v, want the flag's error", run.err)
			}
			if n := commitCount(t, dir); n != "1" {
				t.Errorf("commits = %s, want 1", n)
			}
		})
	}

	refused := []struct {
		name   string
		branch string // checked out when set; "-" detaches
		value  string
	}{
		{name: "a detached HEAD", branch: "-", value: "12"},
		{name: "an invalid ID", value: "a/b"},
		{name: "a lone #", value: "#"},
		{name: "an issue branch", branch: "ABC-1@feat@x", value: "12"},
	}
	for _, tt := range refused {
		t.Run("a refusal stops before the form: "+tt.name, func(t *testing.T) {
			dir := repo(t, "")
			name := "master"
			switch tt.branch {
			case "":
			case "-":
				mustRun(t, dir, "checkout", "-q", "--detach")
			default:
				mustRun(t, dir, "checkout", "-q", "-b", tt.branch)
				name = tt.branch
			}

			run := runCommit(t, dir, formSubmit, nil, "--issue", tt.value)
			if run.err == nil || run.called {
				t.Errorf("run = %+v", run)
			}
			wantKey(t, dir, name)
			if n := commitCount(t, dir); n != "1" {
				t.Errorf("commits = %s, want 1", n)
			}
		})
	}
}

// mustOut is the trimmed output of a git command run in dir.
func mustOut(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}

	return strings.TrimSpace(string(out))
}

// The push flags are bound to the commit command and reach the push proposal
// that follows the commit, each as itself: both together are refused before
// anything is committed, --no-push leaves the origin behind, --push pushes
// without a question. The proposal is on ([push] propose), so a flag that did
// not arrive would not be skipped. Not parallel: runE opens the repository of
// the working directory.
func TestCommitCmd_PushFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		flags      []string
		wantErr    string
		wantPushed bool
	}{
		"--push with --no-push is refused before the commit": {
			flags: []string{"--push", "--no-push"}, wantErr: "[push no-push] are set none of the others can be",
		},
		"--no-push leaves the origin behind":          {flags: []string{"--no-push"}},
		"--push pushes the commit without a question": {flags: []string{"--push"}, wantPushed: true},
		// Without it the proposal would ask, which fails with no terminal.
		"-y leaves the origin behind without a question": {flags: []string{"-y"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := newIssueRepo(t)
			origin := filepath.Join(t.TempDir(), "origin.git")
			mustRun(t, dir, "init", "-q", "--bare", origin)
			mustRun(t, dir, "remote", "add", "origin", origin)
			mustRun(t, dir, "push", "-q", "origin", "master")
			t.Chdir(dir)

			cfg := issueTestConfig()
			cfg.Push.Propose = true
			c := New(cfg)
			c.fillForm = func(
				_ context.Context, _ *config.AppConfig, defaults tui.CommitOption,
				_ *commitpkg.History, _ map[string]any, _ []git.StatusEntry,
			) ([]byte, tui.CommitOption, error) {
				defaults.AllowEmpty = true

				return []byte("test: x"), defaults, nil
			}
			cmd := c.GetRootCmd()
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.flags)

			refs := mustOut(t, dir, "for-each-ref")
			err := cmd.ExecuteContext(t.Context())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %v, want %q", err, tc.wantErr)
				}
				if got := mustOut(t, dir, "for-each-ref"); got != refs {
					t.Errorf("refs moved:\n%s\nwant\n%s", got, refs)
				}

				return
			}
			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			if got := mustOut(t, dir, "log", "-1", "--format=%s"); got != "test: x" {
				t.Errorf("HEAD = %q: the commit comes before the push proposal", got)
			}
			pushed := mustOut(t, origin, "rev-parse", "master") == mustOut(t, dir, "rev-parse", "master")
			if pushed != tc.wantPushed {
				t.Errorf("origin holds the commit = %v, want %v", pushed, tc.wantPushed)
			}
		})
	}
}
