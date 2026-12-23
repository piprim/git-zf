package commit

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piprim/git-zf/cmd/pushflow"
	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tui"
)

// tagRun is one `git zf commit` in a clone whose first commit, on origin too,
// has the tag v0.1.0.
type tagRun struct {
	dir, origin string
	pushAsked   int
	tagAsked    int
}

// newTagRun sets the clone up; the test may change it before run.
func newTagRun(t *testing.T) *tagRun {
	t.Helper()
	dir, _ := newIssueRepo(t)
	r := &tagRun{dir: dir, origin: filepath.Join(t.TempDir(), "origin.git")}
	mustRun(t, dir, "init", "-q", "--bare", r.origin)
	mustRun(t, dir, "remote", "add", "origin", r.origin)
	mustRun(t, dir, "push", "-q", "origin", "master")
	mustRun(t, dir, "tag", "--no-sign", "v0.1.0")

	return r
}

// run commits with flags, answers yes to the push and picks tag.
func (r *tagRun) run(t *testing.T, tag string, flags ...string) {
	t.Helper()
	t.Chdir(r.dir)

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
	c.pushConfirm = func(context.Context, string) (bool, error) {
		r.pushAsked++

		return true, nil
	}
	c.tagForms = pushflow.TagForms{
		Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
			r.tagAsked++

			return tag, false, nil
		},
		Name: func(context.Context, func(string) error) (string, error) {
			t.Error("the tag name was asked")

			return "", nil
		},
	}

	cmd := c.GetRootCmd()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(flags)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("commit %v: %v", flags, err)
	}
	if got := mustOut(t, r.dir, "log", "-1", "--format=%s"); got != "test: x" {
		t.Fatalf("HEAD = %q: nothing was committed", got)
	}
}

// onOrigin is the commit ref names on origin, "" when it has no such ref.
func (r *tagRun) onOrigin(t *testing.T, ref string) string {
	t.Helper()

	return mustOut(t, r.origin, "for-each-ref", "--format=%(objectname)", ref)
}

func (r *tagRun) wantAsked(t *testing.T, push, tag int) {
	t.Helper()
	if r.pushAsked != push || r.tagAsked != tag {
		t.Errorf("asked for the push %d times, for the tag %d; want %d and %d", r.pushAsked, r.tagAsked, push, tag)
	}
}

// Not parallel: runE opens the repository of the working directory.
func TestCommitCmd_VersionTag(t *testing.T) {
	const picked = "refs/tags/v0.1.1"

	t.Run("the picked tag is pushed with the commit", func(t *testing.T) {
		r := newTagRun(t)
		r.run(t, "v0.1.1")
		head := mustOut(t, r.dir, "rev-parse", "HEAD")
		for _, ref := range []string{"refs/heads/master", picked} {
			if got := r.onOrigin(t, ref); got != head {
				t.Errorf("origin's %s = %q, want the commit %s", ref, got, head)
			}
		}
		r.wantAsked(t, 1, 1)
	})

	t.Run("--push pushes and tags nothing", func(t *testing.T) {
		r := newTagRun(t)
		r.run(t, "v0.1.1", "--push")
		if got, want := r.onOrigin(t, "refs/heads/master"), mustOut(t, r.dir, "rev-parse", "HEAD"); got != want {
			t.Errorf("origin's master = %s, want %s", got, want)
		}
		if got := r.onOrigin(t, "refs/tags"); got != "" {
			t.Errorf("origin got a tag: %s", got)
		}
		r.wantAsked(t, 0, 0)
	})

	for _, flag := range []string{"-y", "--no-push"} {
		t.Run(flag+" asks, pushes and tags nothing", func(t *testing.T) {
			r := newTagRun(t)
			was := r.onOrigin(t, "refs/heads/master")
			r.run(t, "v0.1.1", flag)
			if got := r.onOrigin(t, "refs/heads/master"); got != was {
				t.Errorf("origin's master moved to %s", got)
			}
			if got := r.onOrigin(t, "refs/tags"); got != "" {
				t.Errorf("origin got a tag: %s", got)
			}
			r.wantAsked(t, 0, 0)
		})
	}

	t.Run("a feature branch is pushed without the question", func(t *testing.T) {
		r := newTagRun(t)
		mustRun(t, r.dir, "switch", "-q", "-c", "topic")
		r.run(t, "v0.1.1")
		if got, want := r.onOrigin(t, "refs/heads/topic"), mustOut(t, r.dir, "rev-parse", "HEAD"); got != want {
			t.Errorf("origin's topic = %q, want %s", got, want)
		}
		r.wantAsked(t, 1, 0)
	})

	for _, tag := range []string{"v0.1.1", ""} {
		t.Run("a tag named master, picked "+tag+".", func(t *testing.T) {
			r := newTagRun(t)
			mustRun(t, r.dir, "tag", "--no-sign", "master")
			r.run(t, tag)
			head := mustOut(t, r.dir, "rev-parse", "HEAD")
			if got := r.onOrigin(t, "refs/heads/master"); got != head {
				t.Errorf("origin's master = %s, want %s", got, head)
			}
			want := ""
			if tag != "" {
				want = head
			}
			if got := r.onOrigin(t, picked); got != want {
				t.Errorf("origin's tag = %q, want %q", got, want)
			}
			r.wantAsked(t, 1, 1)
		})
	}

	t.Run("New wires both prompts", func(t *testing.T) {
		c := New(issueTestConfig())
		if c.pushConfirm == nil || c.tagForms.Pick == nil || c.tagForms.Name == nil {
			t.Error("a prompt is missing")
		}
	})
}
