package push

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	_ "github.com/piprim/git-zf/tracker/fake"
)

const upToDateMaster = "\"master\" is up to date with origin.\n"

// pushRig is one `git zf push` in a clone of a bare origin whose master is
// pushed and has the tag v0.1.0. The fake tracker is the forge. The tests
// change the answers and the terminal before run.
type pushRig struct {
	dir, origin string
	cfg         *config.AppConfig
	tty         bool

	confirmErr error  // what the push question fails with
	tag        string // what the tag list answers
	typeName   bool   // the tag list answers "another name"
	nameErr    error  // what the tag name form fails with
	openPR     bool   // what the pull request question answers

	confirms, tagAsked, nameAsked, prAsked int
}

func newPushRig(t *testing.T) *pushRig {
	t.Helper()

	r := &pushRig{dir: t.TempDir(), origin: filepath.Join(t.TempDir(), "origin.git"), tty: true, openPR: true}
	r.cfg = &config.AppConfig{}
	r.cfg.Branch.Base = "master"
	r.cfg.Push.Propose = true
	r.cfg.IssueTracker.Type = "fake"

	r.git(t, "init", "-q", "-b", "master")
	r.git(t, "config", "user.name", "Test User")
	r.git(t, "config", "user.email", "test@test.com")
	r.git(t, "config", "commit.gpgsign", "false")
	r.git(t, "commit", "-q", "--allow-empty", "-m", "chore: init")
	r.git(t, "init", "-q", "--bare", r.origin)
	r.git(t, "remote", "add", "origin", r.origin)
	r.git(t, "tag", "--no-sign", "v0.1.0")
	r.git(t, "push", "-q", "origin", "master", "v0.1.0")
	t.Chdir(r.dir)

	return r
}

// git runs git in the clone and returns what it printed.
func (r *pushRig) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", r.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// commit adds one commit to the current branch and returns its hash.
func (r *pushRig) commit(t *testing.T) string {
	t.Helper()
	r.git(t, "commit", "-q", "--allow-empty", "-m", "feat: more")

	return r.git(t, "rev-parse", "HEAD")
}

// feature checks out a new branch one commit ahead of master.
func (r *pushRig) feature(t *testing.T, name string) string {
	t.Helper()
	r.git(t, "switch", "-q", "-c", name)

	return r.commit(t)
}

// onOrigin is what ref points at on the origin, "" when it has no such ref.
func (r *pushRig) onOrigin(t *testing.T, ref string) string {
	t.Helper()
	hash, _, _ := strings.Cut(r.git(t, "ls-remote", r.origin, ref), "\t")

	return hash
}

// run executes the real command with args and scripted forms.
func (r *pushRig) run(t *testing.T, args ...string) (out, errOut string, err error) {
	t.Helper()

	p := New(r.cfg)
	p.isTTY = func() bool { return r.tty }
	p.confirm = func(context.Context, string) (bool, error) {
		r.confirms++

		return true, r.confirmErr
	}
	p.tagForms = pushflow.TagForms{
		Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
			r.tagAsked++

			return r.tag, r.typeName, nil
		},
		Name: func(context.Context, func(string) error) (string, error) {
			r.nameAsked++

			return "", r.nameErr
		},
	}
	p.pullRequest = func(context.Context, string, *issueflow.PullRequestDraft) (bool, error) {
		r.prAsked++

		return r.openPR, nil
	}

	var stdout, stderr bytes.Buffer
	cmd := p.GetRootCmd()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(t.Context())

	return stdout.String(), stderr.String(), err
}

func TestPush_FeatureBranch_PullRequestAccepted(t *testing.T) {
	r := newPushRig(t)
	head := r.feature(t, "feat")
	out, _, err := r.run(t)
	if err != nil {
		t.Fatalf("push: %v", err)
	}

	t.Run("the branch is on the origin", func(t *testing.T) {
		if got := r.onOrigin(t, "refs/heads/feat"); got != head {
			t.Errorf("origin feat %q, want %q", got, head)
		}
	})
	t.Run("the pull request is opened", func(t *testing.T) {
		if !strings.Contains(out, "Opened pull request #") {
			t.Errorf("output %q", out)
		}
	})
	t.Run("the push and the pull request are asked once, the tag never", func(t *testing.T) {
		if r.confirms != 1 || r.prAsked != 1 || r.tagAsked != 0 {
			t.Errorf("confirm %d, pull request %d, tag %d", r.confirms, r.prAsked, r.tagAsked)
		}
	})
}

func TestPush_FeatureBranch_PullRequestDeclined(t *testing.T) {
	r := newPushRig(t)
	head := r.feature(t, "feat")
	r.openPR = false
	out, _, err := r.run(t)
	if err != nil {
		t.Fatalf("push: %v", err)
	}

	t.Run("the branch is on the origin", func(t *testing.T) {
		if got := r.onOrigin(t, "refs/heads/feat"); got != head {
			t.Errorf("origin feat %q, want %q", got, head)
		}
	})
	t.Run("no pull request is opened", func(t *testing.T) {
		if r.prAsked != 1 || strings.Contains(out, "Opened pull request") {
			t.Errorf("asked %d, output %q", r.prAsked, out)
		}
	})
}

func TestPush_BaseBranch_Tag(t *testing.T) {
	r := newPushRig(t)
	head := r.commit(t)
	r.tag = "v0.1.1"
	if _, _, err := r.run(t); err != nil {
		t.Fatalf("push: %v", err)
	}

	t.Run("the branch and the tag are on the origin", func(t *testing.T) {
		if r.onOrigin(t, "refs/heads/master") != head || r.onOrigin(t, "refs/tags/v0.1.1") != head {
			t.Errorf("origin master %q, v0.1.1 %q; want %q",
				r.onOrigin(t, "refs/heads/master"), r.onOrigin(t, "refs/tags/v0.1.1"), head)
		}
	})
	t.Run("no pull request is offered for the base", func(t *testing.T) {
		if r.prAsked != 0 {
			t.Errorf("asked %d times", r.prAsked)
		}
	})
}

func TestPush_BaseBranch_AlreadyPushed(t *testing.T) {
	r := newPushRig(t)
	head := r.commit(t)
	r.git(t, "push", "-q", "origin", "master")
	r.tag = "v0.1.1"
	out, _, err := r.run(t)
	if err != nil {
		t.Fatalf("push: %v", err)
	}

	t.Run("the reason comes first", func(t *testing.T) {
		if !strings.HasPrefix(out, upToDateMaster) {
			t.Errorf("output %q", out)
		}
	})
	t.Run("the tag goes alone, without the push question", func(t *testing.T) {
		if r.onOrigin(t, "refs/tags/v0.1.1") != head || r.confirms != 0 || r.tagAsked != 1 {
			t.Errorf("origin v0.1.1 %q, confirm %d, tag %d", r.onOrigin(t, "refs/tags/v0.1.1"), r.confirms, r.tagAsked)
		}
	})
}

func TestPush_UpToDate(t *testing.T) {
	r := newPushRig(t)
	r.feature(t, "feat")
	r.git(t, "push", "-q", "origin", "feat")
	out, _, err := r.run(t)

	t.Run("it says so and succeeds", func(t *testing.T) {
		if err != nil || out != "\"feat\" is up to date with origin.\n" {
			t.Errorf("err %v, output %q", err, out)
		}
	})
	t.Run("nothing is asked", func(t *testing.T) {
		if r.confirms+r.tagAsked+r.prAsked != 0 {
			t.Errorf("confirm %d, tag %d, pull request %d", r.confirms, r.tagAsked, r.prAsked)
		}
	})
}

func TestPush_RemoteGone(t *testing.T) {
	r := newPushRig(t)
	r.feature(t, "feat")
	if err := os.Rename(r.origin, r.origin+".gone"); err != nil {
		t.Fatal(err)
	}
	out, _, err := r.run(t)

	t.Run("the error holds git's words", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "origin.git") {
			t.Errorf("err %v, want git's message naming the repository", err)
		}
	})
	t.Run("nothing is printed nor asked", func(t *testing.T) {
		if out != "" || r.confirms != 0 {
			t.Errorf("output %q, confirm %d", out, r.confirms)
		}
	})
}

func TestPush_UnbornBranch(t *testing.T) {
	const want = `branch "new" has no commit to push`

	t.Run("refused before the remote is asked", func(t *testing.T) {
		r := newPushRig(t)
		r.git(t, "checkout", "-q", "--orphan", "new")
		_, _, err := r.run(t)
		if err == nil || err.Error() != want || r.confirms != 0 {
			t.Errorf("err %v, confirm %d; want %q", err, r.confirms, want)
		}
	})
	t.Run("a tag of that name does not stand for the branch", func(t *testing.T) {
		r := newPushRig(t)
		r.git(t, "tag", "--no-sign", "new")
		r.git(t, "checkout", "-q", "--orphan", "new")
		_, _, err := r.run(t)
		if err == nil || err.Error() != want {
			t.Errorf("err %v, want %q", err, want)
		}
	})
}

func TestPush_DetachedHead(t *testing.T) {
	r := newPushRig(t)
	r.git(t, "checkout", "-q", "--detach")
	_, _, err := r.run(t)

	t.Run("refused", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "detached HEAD") || r.confirms != 0 {
			t.Errorf("err %v, confirm %d", err, r.confirms)
		}
	})
}

func TestPush_ProposeOff(t *testing.T) {
	r := newPushRig(t)
	head := r.feature(t, "feat")
	r.cfg.Push.Propose = false
	_, _, err := r.run(t)

	t.Run("the setting does not turn the command off", func(t *testing.T) {
		if err != nil || r.confirms != 1 || r.onOrigin(t, "refs/heads/feat") != head {
			t.Errorf("err %v, confirm %d, origin feat %q", err, r.confirms, r.onOrigin(t, "refs/heads/feat"))
		}
	})
}

func TestPush_EscLeaves(t *testing.T) {
	t.Run("from the push question: nothing is pushed", func(t *testing.T) {
		r := newPushRig(t)
		r.feature(t, "feat")
		r.confirmErr = huh.ErrUserAborted
		_, _, err := r.run(t)
		if !errors.Is(err, huh.ErrUserAborted) || r.onOrigin(t, "refs/heads/feat") != "" {
			t.Errorf("err %v, origin feat %q", err, r.onOrigin(t, "refs/heads/feat"))
		}
	})
	t.Run("from the tag name: nothing is pushed, no tag is created", func(t *testing.T) {
		r := newPushRig(t)
		before := r.onOrigin(t, "refs/heads/master")
		r.commit(t)
		r.typeName, r.nameErr = true, huh.ErrUserAborted
		_, _, err := r.run(t)
		if !errors.Is(err, huh.ErrUserAborted) || r.nameAsked != 1 {
			t.Errorf("err %v, name asked %d", err, r.nameAsked)
		}
		if r.onOrigin(t, "refs/heads/master") != before || r.git(t, "tag", "-l") != "v0.1.0" {
			t.Errorf("origin master %q (was %q), tags %q", r.onOrigin(t, "refs/heads/master"), before, r.git(t, "tag", "-l"))
		}
	})
}

func TestPushCmd_ArgRefused(t *testing.T) {
	r := newPushRig(t)
	r.feature(t, "feat")
	_, _, err := r.run(t, "feat")

	t.Run("an argument is an error, nothing is pushed", func(t *testing.T) {
		if err == nil || r.confirms != 0 || r.onOrigin(t, "refs/heads/feat") != "" {
			t.Errorf("err %v, confirm %d, origin feat %q", err, r.confirms, r.onOrigin(t, "refs/heads/feat"))
		}
	})
}

func TestPushCmd_NoTTYWithoutYes(t *testing.T) {
	t.Run("the error names --yes and nothing is pushed", func(t *testing.T) {
		r := newPushRig(t)
		r.feature(t, "feat")
		r.tty = false
		_, _, err := r.run(t)
		if err == nil || !strings.Contains(err.Error(), "--yes") || r.onOrigin(t, "refs/heads/feat") != "" {
			t.Errorf("err %v, origin feat %q", err, r.onOrigin(t, "refs/heads/feat"))
		}
	})
	t.Run("it comes before the repository is opened", func(t *testing.T) {
		r := newPushRig(t)
		r.tty = false
		t.Chdir(t.TempDir())
		_, _, err := r.run(t)
		if err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("err %v", err)
		}
	})
}

func TestPushCmd_YesFlag(t *testing.T) {
	for _, flag := range []string{"--yes", "-y"} {
		t.Run(flag+" pushes without a question", func(t *testing.T) {
			r := newPushRig(t)
			head := r.feature(t, "feat")
			r.tty = false
			out, _, err := r.run(t, flag)
			if err != nil || r.onOrigin(t, "refs/heads/feat") != head {
				t.Errorf("err %v, origin feat %q, want %q", err, r.onOrigin(t, "refs/heads/feat"), head)
			}
			if r.confirms+r.tagAsked+r.prAsked != 0 || strings.Contains(out, "Opened pull request") {
				t.Errorf("confirm %d, tag %d, pull request %d, output %q", r.confirms, r.tagAsked, r.prAsked, out)
			}
		})
	}
}

func TestPushCmd_YesFlag_UpToDateBase(t *testing.T) {
	r := newPushRig(t)
	r.commit(t)
	r.git(t, "push", "-q", "origin", "master")
	r.tty = false
	out, _, err := r.run(t, "--yes")

	t.Run("the line, success, no tag question", func(t *testing.T) {
		if err != nil || out != upToDateMaster || r.tagAsked != 0 {
			t.Errorf("err %v, output %q, tag asked %d", err, out, r.tagAsked)
		}
	})
}

func TestPush_SeveralRemotes(t *testing.T) {
	r := newPushRig(t)
	r.feature(t, "feat")
	r.git(t, "remote", "rename", "origin", "first")
	r.git(t, "remote", "add", "second", r.origin)
	_, _, err := r.run(t)

	t.Run("the error names the setting, nothing is asked", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), "branch.remote") || r.confirms != 0 {
			t.Errorf("err %v, confirm %d", err, r.confirms)
		}
	})
}

func TestPushCmd_YesFlag_BaseAhead(t *testing.T) {
	r := newPushRig(t)
	head := r.commit(t)
	r.tty = false
	_, _, err := r.run(t, "--yes")

	t.Run("the branch is pushed", func(t *testing.T) {
		if err != nil || r.onOrigin(t, "refs/heads/master") != head {
			t.Errorf("err %v, origin master %q, want %q", err, r.onOrigin(t, "refs/heads/master"), head)
		}
	})
	t.Run("no tag is asked nor created", func(t *testing.T) {
		if r.tagAsked != 0 || r.git(t, "tag", "-l") != "v0.1.0" {
			t.Errorf("tag asked %d, tags %q", r.tagAsked, r.git(t, "tag", "-l"))
		}
	})
}
