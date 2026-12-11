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

// The push flags of request, approve and reject reach the push proposal that
// ends each of them: both together are refused there, one alone is not. Not
// parallel: the commands open the repository of the working directory.
func TestReviewCmd_PushFlags(t *testing.T) {
	const both = "--push and --no-push are mutually exclusive"

	// developer is a clone with a branch in progress to submit.
	developer := func(t *testing.T) (string, *config.AppConfig) {
		t.Helper()
		rig := newReviewE2ERig(t)
		gitIn(t, rig.dir, "checkout", "-q", "77@feat@my-feature")

		return rig.dir, rig.cfg
	}
	// reviewer is a clone with a started review and a commit of its own: the
	// push is proposed only for a reviewer who committed.
	reviewer := func(t *testing.T) (string, *config.AppConfig) {
		t.Helper()
		rig := startedRig(t)
		commitFile(t, rig.dir, "nit.txt")

		return rig.dir, rig.reviewer.cfg
	}

	for _, tc := range []struct {
		name string
		rig  func(*testing.T) (string, *config.AppConfig)
		args []string
	}{
		{"request", developer, []string{"request"}},
		{"approve", reviewer, []string{"approve"}},
		{"reject", reviewer, []string{"reject", "-m", "not yet"}},
	} {
		t.Run(tc.name+" --push --no-push is refused at the push proposal", func(t *testing.T) {
			dir, cfg := tc.rig(t)
			err := runReviewCmd(t, dir, cfg, append(tc.args, "--push", "--no-push")...)
			if err == nil || !strings.Contains(err.Error(), both) {
				t.Errorf("err = %v, want %q", err, both)
			}
		})
		t.Run(tc.name+" --no-push alone runs to the end", func(t *testing.T) {
			dir, cfg := tc.rig(t)
			if err := runReviewCmd(t, dir, cfg, append(tc.args, "--no-push")...); err != nil {
				t.Errorf("err = %v, want none", err)
			}
		})
	}
}
