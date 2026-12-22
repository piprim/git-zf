package branch

import (
	"context"
	"io"
	"strings"
	"testing"

	branchpkg "github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/issueflow"
	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
)

// manualForm plays the forms of `branch new`: the manual form gives issue 77,
// and the branch the flow assembled is kept, then the start is stopped before
// anything is created. Any other form panics on the nil interface.
type manualForm struct {
	issueflow.StartPrompter

	assembled string
}

func (*manualForm) PickIssueFromUser(context.Context, string, string, []string) (*issuepkg.Issue, error) {
	picked := &issuepkg.Issue{Type: "feat"}
	picked.ID, picked.Subject = "77", "Thing"

	return picked, nil
}

func (p *manualForm) ResolveBranchConflict(
	_ context.Context, _ *git.Client, b *branchpkg.Branch, _ *issuepkg.Issue,
) (*branchpkg.Branch, error) {
	p.assembled = b.Name()

	return nil, nil //nolint:nilnil // "stop here", as the interface says
}

// --variant is bound to `branch new` and reaches the name of the branch. Not
// parallel: the command opens the repository of the working directory.
func TestNewCmd_VariantFlag(t *testing.T) {
	r := newMergeRig(t)
	r.cfg.CommitTypes = []config.CommitTypeOption{{Name: "feat"}}
	noWorktree := false
	r.cfg.Branch.UseWorktree = &noWorktree // no worktree question
	t.Chdir(r.dir)

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"--variant spike names a variant branch":     {[]string{"new", "--variant", "spike"}, "77@feat@thing@spike"},
		"without the flag the branch has no variant": {[]string{"new"}, "77@feat@thing"},
	} {
		t.Run(name, func(t *testing.T) {
			form := &manualForm{}
			b := New(r.cfg, Actions{})
			b.startPrompter = form
			root := b.GetRootCmd()
			root.SilenceUsage, root.SilenceErrors = true, true
			root.SetIn(strings.NewReader(""))
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(tc.args)

			if err := root.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if form.assembled != tc.want {
				t.Errorf("branch = %q, want %q", form.assembled, tc.want)
			}
		})
	}
}

// The push flags are bound to `branch merge` and reach the push proposal
// that ends the merge, each as itself: both together are refused before
// anything is merged, --no-push leaves the origin behind, --push pushes the
// target without a question. The proposal is on ([push] propose), so a flag
// that did not arrive would not be skipped. Not parallel: the command opens
// the repository of the working directory.
func TestMergeCmd_PushFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		flags      []string
		wantErr    string
		wantPushed bool
	}{
		"--push with --no-push is refused before the merge": {
			flags: []string{"--push", "--no-push"}, wantErr: "[push no-push] are set none of the others can be",
		},
		"--no-push leaves the origin behind":          {flags: []string{"--no-push"}},
		"--push pushes the target without a question": {flags: []string{"--push"}, wantPushed: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMergeRig(t)
			r.addLocalBranch(t, "feature")
			r.addOrigin(t)
			r.cfg.Push.Propose = true
			t.Chdir(r.dir)

			b := New(r.cfg, Actions{})
			b.mergePrompter = func(*git.Client, *config.AppConfig) MergePrompter {
				return &scriptedMergePrompter{
					Source: SourceBranch{Name: "feature"}, Strategy: commitpkg.MergeStrategySquash,
					Confirm: true, Message: []byte("chore: merge feature\n"),
				}
			}
			root := b.GetRootCmd()
			root.SilenceUsage, root.SilenceErrors = true, true
			root.SetIn(strings.NewReader(""))
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(append([]string{"merge"}, tc.flags...))

			refs := gitIn(t, r.dir, "for-each-ref")
			err := root.ExecuteContext(t.Context())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %v, want %q", err, tc.wantErr)
				}
				if got := gitIn(t, r.dir, "for-each-ref"); got != refs {
					t.Errorf("refs moved:\n%s\nwant\n%s", got, refs)
				}

				return
			}
			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			if got := r.headSubject(t, "master"); got != "chore: merge feature" {
				t.Errorf("master HEAD = %q: the merge comes before the push proposal", got)
			}
			pushed := gitIn(t, r.originDir, "rev-parse", "master") == gitIn(t, r.dir, "rev-parse", "master")
			if pushed != tc.wantPushed {
				t.Errorf("origin holds the merge = %v, want %v", pushed, tc.wantPushed)
			}
		})
	}
}
