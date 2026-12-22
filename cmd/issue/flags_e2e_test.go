package issue

import (
	"errors"
	"io"
	"strings"
	"testing"

	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
)

// runIssueCmd runs `issue <args>` through cobra in dir: the flags are parsed
// by the real command and reach its handler. Each test below stops on an
// error the flag's value causes before any form opens.
func runIssueCmd(t *testing.T, dir string, cfg *config.AppConfig, args ...string) error {
	t.Helper()
	t.Chdir(dir)

	root := New(cfg).GetRootCmd()
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetIn(strings.NewReader(""))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs(args)

	return root.ExecuteContext(t.Context())
}

// Not parallel: the command opens the repository of the working directory.
func TestCloseCmd_BaseFlag(t *testing.T) {
	rig := newCloseRig(t)

	t.Run("--base reaches the merge target: an unknown branch is refused by name", func(t *testing.T) {
		err := runIssueCmd(t, rig.dir, rig.cfg, "close", "ABC-1", "--base", "nosuch", "--no-push")
		if err == nil || !strings.Contains(err.Error(), `--base "nosuch" does not resolve`) {
			t.Errorf("err = %v, want the refusal of --base nosuch", err)
		}
	})

	t.Run("--base naming the branch being closed is refused", func(t *testing.T) {
		err := runIssueCmd(t, rig.dir, rig.cfg, "close", "ABC-1", "--base", "ABC-1@feat@add-thing", "--no-push")
		if err == nil || !strings.Contains(err.Error(), "is the branch being closed") {
			t.Errorf("err = %v, want the refusal of the closed branch as its own target", err)
		}
	})
}

// Not parallel: the command opens the repository of the working directory.
func TestStartCmd_VariantAndParentFlags(t *testing.T) {
	rig := newRecordRig(t, "alice", "")
	rec, err := issuepkg.Create(t.Context(), rig.client, issuepkg.NewIssue{Title: "Sub task", BranchType: "feat"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	noWorktree := false
	rig.cfg.Branch.UseWorktree = &noWorktree // no worktree question

	t.Run("--parent reaches the start: an unknown parent is refused by name", func(t *testing.T) {
		err := runIssueCmd(t, rig.dir, rig.cfg, "start", rec.ShortID(), "--parent", "nosuch")
		if err == nil || !strings.Contains(err.Error(), `no in-progress branch found for parent issue "nosuch"`) {
			t.Errorf("err = %v, want the refusal of --parent nosuch", err)
		}
	})

	t.Run("--variant reaches the branch name: one that gives no slug is refused by name", func(t *testing.T) {
		// --parent nosuch stops the start for sure: were --variant ignored,
		// no branch would be created, and the parent's refusal would show.
		err := runIssueCmd(t, rig.dir, rig.cfg, "start", rec.ShortID(), "--variant", "!!!", "--parent", "nosuch")
		if err == nil || !strings.Contains(err.Error(), `variant "!!!" produces an empty slug`) {
			t.Errorf("err = %v, want the refusal of --variant !!!", err)
		}
	})
}

// The push flags are bound to `issue close` and reach the push proposal that
// ends the close, each as itself: both together are refused before anything is
// merged, --no-push leaves the origin behind, --push pushes the base without a
// question. The proposal is on ([push] propose), so a flag that did not arrive
// would not be skipped. Not parallel: the command opens the repository of the
// working directory.
func TestCloseCmd_PushFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		flags      []string
		wantErr    string
		wantPushed bool
	}{
		"--push with --no-push is refused before the merge": {
			flags: []string{"--push", "--no-push"}, wantErr: "[push no-push] are set none of the others can be",
		},
		"--no-push leaves the origin behind":        {flags: []string{"--no-push"}},
		"--push pushes the base without a question": {flags: []string{"--push"}, wantPushed: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRemoteCloseRig(t)
			rig.cfg.Push.Propose = true
			origin := gitOutput(t, rig.dir, "remote", "get-url", "origin")
			t.Chdir(rig.dir)

			i := New(rig.cfg)
			i.closePrompter = func(*git.Client, *config.AppConfig) ClosePrompter {
				return &scriptedPrompter{
					BranchErr: errors.New("PickBranch must not be called for one candidate"),
					Strategy:  commitpkg.MergeStrategyRebase, Confirm: true,
					Message: []byte("feat(thing): close ABC-1\n"), DeleteBranch: true,
				}
			}
			root := i.GetRootCmd()
			root.SilenceUsage, root.SilenceErrors = true, true
			root.SetIn(strings.NewReader(""))
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(append([]string{"close", "ABC-1"}, tc.flags...))

			refs := gitOutput(t, rig.dir, "for-each-ref")
			err := root.ExecuteContext(t.Context())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %v, want %q", err, tc.wantErr)
				}
				if got := gitOutput(t, rig.dir, "for-each-ref"); got != refs {
					t.Errorf("refs moved:\n%s\nwant\n%s", got, refs)
				}

				return
			}
			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			assertHeadSubject(t, rig.dir, "main", "feat(thing): close ABC-1")
			if pushed := revParseInDir(t, origin, "main") == revParseInDir(t, rig.dir, "main"); pushed != tc.wantPushed {
				t.Errorf("origin holds the closed base = %v, want %v", pushed, tc.wantPushed)
			}
		})
	}
}
