package review

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/config"
)

// firstRow picks the first branch it is offered.
type firstRow struct{ scriptedReviewPrompter }

func (*firstRow) PickBranch(_ context.Context, _ string, rows []branch.Row, _ string) (*branch.Row, error) {
	if len(rows) == 0 {
		return nil, nil //nolint:nilnil // nothing offered, nothing picked
	}

	return &rows[0], nil
}

// runReviewCmd runs `review <args>` through cobra in dir: the flags are
// parsed by the real command.
func runReviewCmd(t *testing.T, dir string, cfg *config.AppConfig, args ...string) error {
	t.Helper()
	t.Chdir(dir)

	r := New(cfg)
	r.prompter = &firstRow{}
	root := r.GetRootCmd()
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetIn(strings.NewReader(""))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs(args)

	return root.ExecuteContext(t.Context())
}

// pushRig is a clone ahead of its origin on branch, with the push proposal on.
type pushRig struct {
	dir, origin, branch string
	cfg                 *config.AppConfig
}

// pushed reports whether the origin holds the clone's tip of the branch.
func (r pushRig) pushed(t *testing.T) bool {
	t.Helper()

	return tipOf(t, r.origin, r.branch) == tipOf(t, r.dir, r.branch)
}

// The push flags of request, approve and reject reach the push proposal that
// ends each of them, each as itself: both together are refused before anything
// is recorded, --no-push leaves the origin behind, --push pushes without a
// question. The proposal is on ([push] propose), so a flag that did not arrive
// would not be skipped. Not parallel: the commands open the repository of the
// working directory.
func TestReviewCmd_PushFlags(t *testing.T) {
	proposing := func(cfg *config.AppConfig) *config.AppConfig {
		on := *cfg
		on.Push.Propose = true

		return &on
	}
	// developer is a clone with a branch in progress to submit, one commit
	// ahead of the origin.
	developer := func(t *testing.T) pushRig {
		t.Helper()
		rig := newReviewE2ERigWithOrigin(t)
		gitIn(t, rig.dir, "checkout", "-q", "77@feat@my-feature")
		commitFile(t, rig.dir, "more.txt")

		return pushRig{rig.dir, gitIn(t, rig.dir, "remote", "get-url", "origin"), "77@feat@my-feature", proposing(rig.cfg)}
	}
	// reviewer is a clone with a started review and a commit of its own: the
	// push is proposed only for a reviewer who committed.
	reviewer := func(t *testing.T) pushRig {
		t.Helper()
		rig := startedRig(t)
		commitFile(t, rig.dir, "nit.txt")

		return pushRig{rig.dir, gitIn(t, rig.dir, "remote", "get-url", "origin"), startBranch, proposing(rig.reviewer.cfg)}
	}

	for _, tc := range []struct {
		name string
		rig  func(*testing.T) pushRig
		args []string
	}{
		{"request", developer, []string{"request"}},
		{"approve", reviewer, []string{"approve"}},
		{"reject", reviewer, []string{"reject", "-m", "not yet"}},
	} {
		t.Run(tc.name+" --push --no-push is refused before the review moves", func(t *testing.T) {
			r := tc.rig(t)
			refs := gitIn(t, r.dir, "for-each-ref")
			err := runReviewCmd(t, r.dir, r.cfg, append(tc.args, "--push", "--no-push")...)
			if err == nil || !strings.Contains(err.Error(), "[push no-push] are set none of the others can be") {
				t.Errorf("err = %v, want the refusal of both flags", err)
			}
			if got := gitIn(t, r.dir, "for-each-ref"); got != refs {
				t.Errorf("refs moved:\n%s\nwant\n%s", got, refs)
			}
		})
		t.Run(tc.name+" --no-push leaves the origin behind", func(t *testing.T) {
			r := tc.rig(t)
			if err := runReviewCmd(t, r.dir, r.cfg, append(tc.args, "--no-push")...); err != nil || r.pushed(t) {
				t.Errorf("err = %v, pushed = %v", err, r.pushed(t))
			}
		})
		t.Run(tc.name+" --push pushes the branch without a question", func(t *testing.T) {
			r := tc.rig(t)
			if err := runReviewCmd(t, r.dir, r.cfg, append(tc.args, "--push")...); err != nil || !r.pushed(t) {
				t.Errorf("err = %v, pushed = %v", err, r.pushed(t))
			}
		})
	}
}
