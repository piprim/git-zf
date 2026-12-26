package git

import (
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// commitAt makes an empty commit on the current branch of dir, dated unix:
// commits made in one test share a second, and the order under test is the
// committer date's. The date goes in cmd.Env, never t.Setenv: these tests are
// parallel.
func commitAt(t *testing.T, dir string, unix int64, msg string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", "commit", "-q", "--allow-empty", "-m", msg)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_COMMITTER_DATE=@"+strconv.FormatInt(unix, 10)+" +0000")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit %q: %v\n%s", msg, err, out)
	}
}

// branchAt creates the branch name at from and checks it out.
func branchAt(t *testing.T, dir, name, from string) {
	t.Helper()

	runGitInDir(t, dir, "switch", "-q", "-c", name, from)
}

// clientAt is a fresh client on dir, built once the repository is seeded.
func clientAt(t *testing.T, dir string) *Client {
	t.Helper()

	c, err := NewClientAt(nil, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}

	return c
}

func TestLocalBranchesByDate(t *testing.T) {
	t.Parallel()

	t.Run("newest first", func(t *testing.T) {
		t.Parallel()

		_, dir := newDiskRepo(t)
		commitAt(t, dir, 100, "base")
		branchAt(t, dir, "old", "main")
		commitAt(t, dir, 200, "old")
		branchAt(t, dir, "new", "main")
		commitAt(t, dir, 300, "new")

		got, err := clientAt(t, dir).LocalBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("LocalBranchesByDate: %v", err)
		}
		if want := []string{"new", "old", "main"}; !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("a tag named as a branch", func(t *testing.T) {
		t.Parallel()

		_, dir := newDiskRepo(t)
		commitAt(t, dir, 100, "base")
		branchAt(t, dir, "old", "main")
		commitAt(t, dir, 200, "old")
		runGitInDir(t, dir, "tag", "old", "main")

		got, err := clientAt(t, dir).LocalBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("LocalBranchesByDate: %v", err)
		}
		if want := []string{"old", "main"}; !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v (never heads/old)", got, want)
		}
	})

	t.Run("no branch yet", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		runGitInDir(t, dir, "init", "-q")

		got, err := clientAt(t, dir).LocalBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("LocalBranchesByDate: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %q, want no branch", got)
		}
	})
}

func TestRemoteBranchesByDate(t *testing.T) {
	t.Parallel()

	t.Run("holds neither HEAD nor a zf ref", func(t *testing.T) {
		t.Parallel()

		_, dir, _ := newDiskRepoWithOrigin(t)
		commitAt(t, dir, 100, "base")
		runGitInDir(t, dir, "push", "-q", "origin", "main")
		branchAt(t, dir, "old", "main")
		commitAt(t, dir, 200, "old")
		branchAt(t, dir, "new", "main")
		commitAt(t, dir, 300, "new")
		runGitInDir(t, dir, "push", "-q", "origin", "old", "new")
		// What the listing must leave out is really there: the remote's HEAD
		// and the tracking ref of a pushed chain.
		runGitInDir(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD")
		runGitInDir(t, dir, "push", "-q", "origin", "HEAD:refs/zf/issues/x")
		runGitInDir(t, dir, "fetch", "-q", "origin", "+refs/zf/*:refs/remotes/origin/zf/*")
		runGitInDir(t, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/zf/issues/x")

		got, err := clientAt(t, dir).RemoteBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("RemoteBranchesByDate: %v", err)
		}
		if want := []string{"new", "old", "main"}; !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("no remote", func(t *testing.T) {
		t.Parallel()

		c, _ := newDiskRepo(t)

		got, err := c.RemoteBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("RemoteBranchesByDate: %v", err)
		}
		if got != nil {
			t.Fatalf("got %q, want nil", got)
		}
	})

	t.Run("a remote with no branch", func(t *testing.T) {
		t.Parallel()

		_, dir := newDiskRepo(t)
		empty := t.TempDir()
		runGitInDir(t, empty, "init", "-q", "--bare")
		runGitInDir(t, dir, "remote", "add", "origin", empty)
		runGitInDir(t, dir, "fetch", "-q", "origin")

		got, err := clientAt(t, dir).RemoteBranchesByDate(t.Context())
		if err != nil {
			t.Fatalf("RemoteBranchesByDate: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %q, want no branch", got)
		}
	})
}

func TestClosestBranch(t *testing.T) {
	t.Parallel()

	// closerParent is master → epic → feature: main, epic = main+2,
	// source = epic+1.
	closerParent := func(source string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			branchAt(t, dir, "epic", "main")
			commitAt(t, dir, 200, "epic 1")
			commitAt(t, dir, 300, "epic 2")
			branchAt(t, dir, source, "epic")
			commitAt(t, dir, 400, "feature")
		}
	}
	// tie is main, alpha on main's commit, feature = main+1: alpha and main
	// share one date, so for-each-ref lists alpha first.
	tie := func(t *testing.T, dir string) {
		t.Helper()
		runGitInDir(t, dir, "branch", "alpha", "main")
		branchAt(t, dir, "feature", "main")
		commitAt(t, dir, 200, "feature")
	}

	tests := []struct {
		name string
		// build seeds the repository, on main with its commit dated 100.
		build func(t *testing.T, dir string)
		// base, when set, is pinned as [branch] base is.
		base   string
		source string
		want   string
		// noBase marks the rows with no usable base: none may be an error.
		noBase bool
	}{
		{
			name: "a newer sibling against the direct parent",
			build: func(t *testing.T, dir string) {
				t.Helper()
				branchAt(t, dir, "parent", "main")
				commitAt(t, dir, 200, "parent")
				branchAt(t, dir, "feature", "parent")
				commitAt(t, dir, 300, "feature")
				branchAt(t, dir, "sibling", "parent")
				commitAt(t, dir, 400, "sibling 1")
				commitAt(t, dir, 500, "sibling 2")
			},
			source: "feature", want: "parent",
		},
		{
			name: "a child of the source and a branch on the same commit are left out",
			build: func(t *testing.T, dir string) {
				t.Helper()
				branchAt(t, dir, "feature", "main")
				commitAt(t, dir, 200, "feature")
				runGitInDir(t, dir, "branch", "twin", "feature")
				branchAt(t, dir, "child", "feature")
				commitAt(t, dir, 300, "child")
			},
			source: "feature", want: "main",
		},
		{
			name:   "a tie between the base and another: the base wins",
			build:  tie,
			source: "feature", want: "main",
		},
		{
			name: "the base wins before rule 3",
			build: func(t *testing.T, dir string) {
				t.Helper()
				runGitInDir(t, dir, "branch", "fork", "main")
				commitAt(t, dir, 200, "main moves")
				branchAt(t, dir, "feature", "fork")
				commitAt(t, dir, 300, "feature")
			},
			source: "feature", want: "main",
		},
		{
			name:   "a closer parent that is not the base",
			build:  closerParent("feature"),
			source: "feature", want: "epic",
		},
		{
			name: "no candidate: the base branch",
			build: func(t *testing.T, dir string) {
				t.Helper()
				runGitInDir(t, dir, "branch", "feature", "main")
				branchAt(t, dir, "child", "main")
				commitAt(t, dir, 200, "child")
			},
			source: "feature", want: "main",
		},
		{
			name: "no candidate and the source is the base",
			build: func(t *testing.T, dir string) {
				t.Helper()
				branchAt(t, dir, "a", "main")
				commitAt(t, dir, 200, "a")
				branchAt(t, dir, "b", "main")
				commitAt(t, dir, 300, "b")
			},
			source: "main", want: "b",
		},
		{
			name: "no base to detect",
			build: func(t *testing.T, dir string) {
				t.Helper()
				runGitInDir(t, dir, "branch", "-m", "trunk")
				branchAt(t, dir, "epic", "trunk")
				commitAt(t, dir, 200, "epic 1")
				commitAt(t, dir, 300, "epic 2")
				branchAt(t, dir, "feature", "epic")
				commitAt(t, dir, 400, "feature")
			},
			source: "feature", want: "epic", noBase: true,
		},
		{
			name: "no base to detect, no candidate",
			build: func(t *testing.T, dir string) {
				t.Helper()
				runGitInDir(t, dir, "branch", "-m", "trunk")
				branchAt(t, dir, "a", "trunk")
				commitAt(t, dir, 200, "a")
				branchAt(t, dir, "b", "trunk")
				commitAt(t, dir, 300, "b")
			},
			source: "trunk", want: "b", noBase: true,
		},
		{
			name:  "a configured base that is not local",
			build: tie,
			base:  "gone", source: "feature", want: "alpha", noBase: true,
		},
		{
			name: "no candidate and a configured base that is not local",
			build: func(t *testing.T, dir string) {
				t.Helper()
				runGitInDir(t, dir, "branch", "feature", "main")
				branchAt(t, dir, "a", "main")
				commitAt(t, dir, 200, "a")
				branchAt(t, dir, "b", "main")
				commitAt(t, dir, 300, "b")
			},
			base: "gone", source: "feature", want: "b", noBase: true,
		},
		{
			name: "a tag named as the source branch",
			build: func(t *testing.T, dir string) {
				t.Helper()
				closerParent("feature")(t, dir)
				runGitInDir(t, dir, "tag", "feature", "refs/heads/main")
			},
			source: "feature", want: "epic",
		},
		{
			name:   "a branch name holding )",
			build:  closerParent("fix(a)"),
			source: "fix(a)", want: "epic",
		},
		{
			name: "a tag named as a candidate",
			build: func(t *testing.T, dir string) {
				t.Helper()
				closerParent("feature")(t, dir)
				runGitInDir(t, dir, "tag", "epic", "refs/heads/main")
			},
			source: "feature", want: "epic",
		},
		{
			name: "a branch of an unrelated history is the farthest",
			build: func(t *testing.T, dir string) {
				t.Helper()
				branchAt(t, dir, "feature", "main")
				commitAt(t, dir, 200, "feature")
				runGitInDir(t, dir, "switch", "-q", "--orphan", "lone")
				commitAt(t, dir, 300, "lone")
			},
			source: "feature", want: "main",
		},
		{
			name: "a source of an unrelated history: the base branch",
			build: func(t *testing.T, dir string) {
				t.Helper()
				branchAt(t, dir, "feature", "main")
				commitAt(t, dir, 200, "feature")
				runGitInDir(t, dir, "switch", "-q", "--orphan", "lone")
				commitAt(t, dir, 300, "lone")
			},
			source: "lone", want: "main",
		},
		{
			name:   "no other local branch",
			build:  func(*testing.T, string) {},
			source: "main", want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, dir := newDiskRepo(t)
			commitAt(t, dir, 100, "base")
			tc.build(t, dir)
			c := clientAt(t, dir)
			if tc.base != "" {
				c.SetBaseBranch(tc.base)
			}

			got, err := c.ClosestBranch(t.Context(), tc.source)

			if tc.noBase {
				t.Run("no error without a usable base", func(t *testing.T) {
					if err != nil {
						t.Fatalf("ClosestBranch: %v", err)
					}
				})
			}
			t.Run("the branch", func(t *testing.T) {
				if err != nil {
					t.Fatalf("ClosestBranch: %v", err)
				}
				if got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
				if strings.HasPrefix(got, "heads/") {
					t.Fatalf("got %q: a ref name, not a branch name", got)
				}
			})
		})
	}
}
