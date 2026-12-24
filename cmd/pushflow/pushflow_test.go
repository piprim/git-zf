package pushflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
)

type fakePusher struct {
	remote    string
	remoteErr error
	dryCalls  int
	dry       git.PushOutcome
	dryOK     bool
	dryErr    error
	pushErr   error
	pushed    []string
	out       *bytes.Buffer

	// merge-preview inputs
	isAncestor     map[[2]string]bool // [child, ancestor] → result
	mergeConflicts []string
	mergeErr       error
}

func (f *fakePusher) Remote() (string, error) { return f.remote, f.remoteErr }
func (f *fakePusher) PushDryRun(_ context.Context, _ string) (git.PushOutcome, bool, error) {
	f.dryCalls++
	return f.dry, f.dryOK, f.dryErr
}
func (f *fakePusher) PushBranch(_ context.Context, b string) error {
	f.pushed = append(f.pushed, b)
	return f.pushErr
}
func (f *fakePusher) IO() *pkg.IO {
	return &pkg.IO{In: strings.NewReader(""), Out: f.out, Err: f.out}
}
func (f *fakePusher) IsAncestor(_ context.Context, child, ancestor string) (bool, error) {
	return f.isAncestor[[2]string{child, ancestor}], nil
}
func (f *fakePusher) MergeDryRun(_ context.Context, _, _ string) ([]string, error) {
	return f.mergeConflicts, f.mergeErr
}

func newFake() *fakePusher {
	return &fakePusher{
		remote: "origin",
		dry:    git.PushOutcome{Kind: git.PushFastForward, Summary: "aaa..bbb"},
		dryOK:  true,
		out:    &bytes.Buffer{},
	}
}

func yes(_ context.Context, _ string) (bool, error) { return true, nil }
func no(_ context.Context, _ string) (bool, error)  { return false, nil }

func TestPropose(t *testing.T) {
	t.Parallel()

	t.Run("Skip → never pushes", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		if err := Propose(t.Context(), f, Opts{Branch: "b", Skip: true}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("no remote → never pushes", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.remote = ""
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("nothing to push (dry ok=false) → never pushes", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dryOK = false
		f.dry = git.PushOutcome{Kind: git.PushUpToDate}
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("dry-run error → skip, nil error", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dryErr = errors.New("unreachable")
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("non-interactive without auto-confirm → skip", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		boom := func(_ context.Context, _ string) (bool, error) {
			t.Fatal("confirm must not be called")
			return false, nil
		}
		if err := Propose(t.Context(), f, Opts{Branch: "b", NonInteractive: true}, boom); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("auto-confirm pushes without calling confirm", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		boom := func(_ context.Context, _ string) (bool, error) {
			t.Fatal("confirm must not be called under AutoConfirm")
			return false, nil
		}
		if err := Propose(t.Context(), f, Opts{Branch: "b", AutoConfirm: true, NonInteractive: true}, boom); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 1 || f.pushed[0] != "b" {
			t.Fatalf("pushed %v, want [b]", f.pushed)
		}
	})

	t.Run("auto-confirm without NonInteractive → pushes without calling confirm", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		boom := func(_ context.Context, _ string) (bool, error) {
			t.Fatal("confirm must not be called under AutoConfirm")
			return false, nil
		}
		if err := Propose(t.Context(), f, Opts{Branch: "b", AutoConfirm: true}, boom); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 1 || f.pushed[0] != "b" {
			t.Fatalf("pushed %v, want [b]", f.pushed)
		}
	})

	t.Run("confirm Yes → pushes the branch", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 1 || f.pushed[0] != "b" {
			t.Fatalf("pushed %v, want [b]", f.pushed)
		}
	})

	t.Run("confirm No → does not push", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, no); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 {
			t.Fatalf("pushed %v, want none", f.pushed)
		}
	})

	t.Run("confirm error propagates", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		boom := func(_ context.Context, _ string) (bool, error) { return false, errors.New("tty fail") }
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, boom); err == nil {
			t.Fatal("want error from confirm, got nil")
		}
	})

	t.Run("push failure is returned", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.pushErr = errors.New("denied")
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err == nil {
			t.Fatal("want push error, got nil")
		}
	})

	t.Run("preview is printed before confirm", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		var previewSeen bool
		before := func(_ context.Context, _ string) (bool, error) {
			previewSeen = strings.Contains(f.out.String(), "aaa..bbb")
			return true, nil
		}
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, before); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !previewSeen {
			t.Fatal("preview was not written before confirm was called")
		}
	})
}

func TestResolveFlags(t *testing.T) {
	t.Parallel()

	t.Run("both flags → error", func(t *testing.T) {
		t.Parallel()
		if _, _, err := ResolveFlags(true, true, true); err == nil {
			t.Fatal("want error for --push + --no-push")
		}
	})

	t.Run("no-push → skip", func(t *testing.T) {
		t.Parallel()
		skip, auto, err := ResolveFlags(false, true, true)
		if err != nil || !skip || auto {
			t.Fatalf("got skip=%v auto=%v err=%v, want skip=true auto=false", skip, auto, err)
		}
	})

	t.Run("propose=false → skip", func(t *testing.T) {
		t.Parallel()
		skip, _, err := ResolveFlags(false, false, false)
		if err != nil || !skip {
			t.Fatalf("got skip=%v err=%v, want skip=true", skip, err)
		}
	})

	t.Run("push wins over propose=false", func(t *testing.T) {
		t.Parallel()
		skip, auto, err := ResolveFlags(true, false, false)
		if err != nil || skip || !auto {
			t.Fatalf("got skip=%v auto=%v err=%v, want skip=false auto=true", skip, auto, err)
		}
	})

	t.Run("push → auto-confirm, no skip", func(t *testing.T) {
		t.Parallel()
		skip, auto, err := ResolveFlags(true, false, true)
		if err != nil || skip || !auto {
			t.Fatalf("got skip=%v auto=%v err=%v, want skip=false auto=true", skip, auto, err)
		}
	})

	t.Run("neither → no skip, no auto", func(t *testing.T) {
		t.Parallel()
		skip, auto, err := ResolveFlags(false, false, true)
		if err != nil || skip || auto {
			t.Fatalf("got skip=%v auto=%v err=%v, want both false", skip, auto, err)
		}
	})
}

func TestPropose_MergePreview(t *testing.T) {
	t.Parallel()

	// withMerge returns a fake set up for a merge-preview run: a fast-forward
	// push to origin, plus the IsAncestor results the test overrides per case.
	newMergeFake := func() *fakePusher {
		f := newFake()
		f.isAncestor = map[[2]string]bool{}
		return f
	}
	mergeOpts := Opts{Branch: "b", IncludeMergePreview: true, Parent: "p"}

	t.Run("already merged into parent", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake()
		f.isAncestor[[2]string{"b", "p"}] = true // current is ancestor of parent
		if err := Propose(t.Context(), f, mergeOpts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !strings.Contains(f.out.String(), "Already merged into p") {
			t.Fatalf("output missing already-merged line; got %q", f.out.String())
		}
	})

	t.Run("fast-forwards into parent", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake()
		f.isAncestor[[2]string{"p", "b"}] = true // parent is ancestor of current
		if err := Propose(t.Context(), f, mergeOpts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !strings.Contains(f.out.String(), "Fast-forwards into p") {
			t.Fatalf("output missing fast-forward line; got %q", f.out.String())
		}
	})

	t.Run("diverged, no conflicts → merge commit", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake() // both IsAncestor false, no conflicts
		if err := Propose(t.Context(), f, mergeOpts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !strings.Contains(f.out.String(), "Merges into p with a merge commit (no conflicts)") {
			t.Fatalf("output missing merge-commit line; got %q", f.out.String())
		}
	})

	t.Run("diverged with conflicts", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake()
		f.mergeConflicts = []string{"a.go", "b.go"}
		if err := Propose(t.Context(), f, mergeOpts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !strings.Contains(f.out.String(), "Conflicts with p: a.go, b.go") {
			t.Fatalf("output missing conflicts line; got %q", f.out.String())
		}
	})

	t.Run("not included → no merge line, push still proceeds", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake()
		f.isAncestor[[2]string{"p", "b"}] = true
		if err := Propose(t.Context(), f, Opts{Branch: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if strings.Contains(f.out.String(), "into p") {
			t.Fatalf("merge line shown when IncludeMergePreview=false; got %q", f.out.String())
		}
		if len(f.pushed) != 1 {
			t.Fatalf("push did not proceed; pushed=%v", f.pushed)
		}
	})

	t.Run("parent equal to branch → no merge line", func(t *testing.T) {
		t.Parallel()
		f := newMergeFake()
		if err := Propose(t.Context(), f, Opts{Branch: "b", IncludeMergePreview: true, Parent: "b"}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if strings.Contains(f.out.String(), "into b") {
			t.Fatalf("merge line shown when parent==branch; got %q", f.out.String())
		}
	})
}

func TestPropose_PullRequest(t *testing.T) {
	t.Parallel()

	offer := func(calls *int, err error) *PullRequestOffer {
		return &PullRequestOffer{Open: func(context.Context) error { *calls++; return err }}
	}

	t.Run("runs after a confirmed push", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		calls := 0
		if err := Propose(t.Context(), f, Opts{Branch: "b", PullRequest: offer(&calls, nil)}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 1 || calls != 1 {
			t.Fatalf("pushed %v, offer calls %d", f.pushed, calls)
		}
	})

	t.Run("not after a declined push", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		calls := 0
		if err := Propose(t.Context(), f, Opts{Branch: "b", PullRequest: offer(&calls, nil)}, no); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if calls != 0 {
			t.Fatalf("offer calls %d, want 0", calls)
		}
	})

	t.Run("not when nothing is to push", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dryOK = false
		calls := 0
		if err := Propose(t.Context(), f, Opts{Branch: "b", PullRequest: offer(&calls, nil)}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if calls != 0 {
			t.Fatalf("offer calls %d, want 0", calls)
		}
	})

	t.Run("not non-interactively, even with --push", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		calls := 0
		opts := Opts{Branch: "b", AutoConfirm: true, NonInteractive: true, PullRequest: offer(&calls, nil)}
		if err := Propose(t.Context(), f, opts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 1 || calls != 0 {
			t.Fatalf("pushed %v, offer calls %d", f.pushed, calls)
		}
	})

	t.Run("a failing offer is a warning, the push stands", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		calls := 0
		if err := Propose(t.Context(), f, Opts{Branch: "b", PullRequest: offer(&calls, errors.New("forge down"))}, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !strings.Contains(f.out.String(), "warning: pull request: forge down") {
			t.Fatalf("output %q lacks the warning", f.out.String())
		}
	})
}

// upToDateLine is what an explicit push says of a branch with nothing to push.
const upToDateLine = "\"main\" is up to date with origin.\n"

// upToDateFake is a preview with nothing left to push.
func upToDateFake() *fakePusher {
	p := newFake()
	p.dry, p.dryOK = git.PushOutcome{Kind: git.PushUpToDate}, false

	return p
}

func TestPropose_Explicit(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")

	t.Run("a failing Remote is returned as it is", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.remote, f.remoteErr = "", errBoom
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t))
		if !errors.Is(err, errBoom) || f.out.Len() != 0 {
			t.Errorf("err %v, output %q; want the remote's error alone", err, f.out)
		}
	})

	t.Run("no remote is an error", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.remote = ""
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t))
		if err == nil || !strings.Contains(err.Error(), "no remote to push to") {
			t.Errorf("err %v", err)
		}
	})

	t.Run("a failed dry run is the error", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dryErr = errBoom
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t))
		if !errors.Is(err, errBoom) || len(f.pushed) != 0 {
			t.Errorf("err %v, pushed %v", err, f.pushed)
		}
	})

	t.Run("a cancelled dry run stays a cancellation", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dryErr = fmt.Errorf("push --dry-run main: %w", context.Canceled)
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err %v, want context.Canceled", err)
		}
	})

	t.Run("an unreadable dry run is an error", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.dry, f.dryOK = git.PushOutcome{}, false
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t))
		if err == nil || !strings.Contains(err.Error(), "could not read") {
			t.Errorf("err %v", err)
		}
	})

	t.Run("up to date without a tag offer", func(t *testing.T) {
		t.Parallel()
		f := upToDateFake()
		if err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if f.out.String() != upToDateLine {
			t.Errorf("output %q", f.out)
		}
	})

	t.Run("up to date, a tag picked", func(t *testing.T) {
		t.Parallel()
		f, g := upToDateFake(), newFakeTagger()
		opts := Opts{Branch: "main", Explicit: true, Tag: NewTagOffer(g, picks(t, "v0.21.5"), true)}
		if err := Propose(t.Context(), f, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if f.out.String() != upToDateLine+"Pushed tag v0.21.5 to origin.\n" {
			t.Errorf("output %q", f.out)
		}
		if len(f.pushed) != 0 || !slices.Equal(g.pushed, []string{"main: v0.21.5"}) {
			t.Errorf("pushed %v and %v, want the tag alone", f.pushed, g.pushed)
		}
	})

	t.Run("up to date, no tag picked", func(t *testing.T) {
		t.Parallel()
		f, g := upToDateFake(), newFakeTagger()
		opts := Opts{Branch: "main", Explicit: true, Tag: NewTagOffer(g, picks(t, ""), true)}
		if err := Propose(t.Context(), f, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if f.out.String() != upToDateLine || len(f.pushed)+len(g.pushed) != 0 {
			t.Errorf("output %q, pushed %v %v", f.out, f.pushed, g.pushed)
		}
	})

	t.Run("up to date, the tag form aborted", func(t *testing.T) {
		t.Parallel()
		f, g := upToDateFake(), newFakeTagger()
		forms := noForms(t)
		forms.Pick = func(context.Context, string, []git.NextVersion) (string, bool, error) {
			return "", false, huh.ErrUserAborted
		}
		opts := Opts{Branch: "main", Explicit: true, Tag: NewTagOffer(g, forms, true)}
		err := Propose(t.Context(), f, opts, noConfirm(t))
		if !errors.Is(err, huh.ErrUserAborted) {
			t.Errorf("err %v, want the abort", err)
		}
		if f.out.String() != upToDateLine || len(g.pushed) != 0 {
			t.Errorf("output %q, pushed %v", f.out, g.pushed)
		}
	})

	t.Run("up to date, the tip tagged already", func(t *testing.T) {
		t.Parallel()
		f, g := upToDateFake(), newFakeTagger()
		g.tags.Tagged = true
		opts := Opts{Branch: "main", Explicit: true, Tag: NewTagOffer(g, noForms(t), true)}
		if err := Propose(t.Context(), f, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if f.out.String() != upToDateLine {
			t.Errorf("output %q", f.out)
		}
	})

	t.Run("up to date under --yes", func(t *testing.T) {
		t.Parallel()
		f, g := upToDateFake(), newFakeTagger()
		opts := Opts{
			Branch: "main", Explicit: true, AutoConfirm: true, NonInteractive: true,
			Tag: NewTagOffer(g, noForms(t), true),
		}
		if err := Propose(t.Context(), f, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if f.out.String() != upToDateLine || len(g.pushed) != 0 {
			t.Errorf("output %q, pushed %v", f.out, g.pushed)
		}
	})

	t.Run("non-interactive without auto-confirm is an error", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true, NonInteractive: true}, noConfirm(t))
		if err == nil || !strings.Contains(err.Error(), "nothing is pushed without a confirm") {
			t.Errorf("err %v", err)
		}
		if f.dryCalls != 0 || f.out.Len() != 0 {
			t.Errorf("dry runs %d, output %q; want the remote left alone", f.dryCalls, f.out)
		}
	})

	t.Run("a push that would be rejected", func(t *testing.T) {
		t.Parallel()
		f, g := newFake(), newFakeTagger()
		f.dry = git.PushOutcome{Kind: git.PushRejected, Summary: "rejected (non-fast-forward)"}
		f.pushErr = errBoom
		opts := Opts{Branch: "main", Explicit: true, Tag: NewTagOffer(g, noForms(t), true)}
		err := Propose(t.Context(), f, opts, yes)
		if !errors.Is(err, errBoom) {
			t.Errorf("err %v, want the push's error", err)
		}
		if !strings.HasPrefix(f.out.String(), "Push \"main\" to origin") {
			t.Errorf("output %q, want the preview", f.out)
		}
	})

	t.Run("the confirm declined", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		if err := Propose(t.Context(), f, Opts{Branch: "main", Explicit: true}, no); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(f.pushed) != 0 || strings.Count(f.out.String(), "\n") != 1 {
			t.Errorf("pushed %v, output %q; want the preview line alone", f.pushed, f.out)
		}
	})
}

func TestPropose_NotExplicit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		setup   func(f *fakePusher, o *Opts)
		preview bool // the preview line is still printed
	}{
		{"a failing Remote", func(f *fakePusher, _ *Opts) { f.remote, f.remoteErr = "", errors.New("boom") }, false},
		{"no remote", func(f *fakePusher, _ *Opts) { f.remote = "" }, false},
		{"a failed dry run", func(f *fakePusher, _ *Opts) { f.dryErr = errors.New("boom") }, false},
		{"an unreadable dry run", func(f *fakePusher, _ *Opts) { f.dry, f.dryOK = git.PushOutcome{}, false }, false},
		{"up to date", func(f *fakePusher, _ *Opts) {
			f.dry, f.dryOK = git.PushOutcome{Kind: git.PushUpToDate}, false
		}, false},
		{"non-interactive without auto-confirm", func(_ *fakePusher, o *Opts) { o.NonInteractive = true }, true},
	} {
		t.Run(tc.name+" stays silent", func(t *testing.T) {
			t.Parallel()
			f := newFake()
			opts := Opts{Branch: "main"}
			tc.setup(f, &opts)
			if err := Propose(t.Context(), f, opts, noConfirm(t)); err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if lines := strings.Count(f.out.String(), "\n"); (lines != 0) != tc.preview || len(f.pushed) != 0 {
				t.Errorf("output %q, pushed %v", f.out, f.pushed)
			}
		})
	}
}

func TestNewEscForms(t *testing.T) {
	t.Parallel()

	t.Run("the confirm is set", func(t *testing.T) {
		t.Parallel()
		if NewEscConfirm() == nil {
			t.Error("no confirm")
		}
	})

	t.Run("the tag forms are both set", func(t *testing.T) {
		t.Parallel()
		if f := NewEscTagForms(); f.Pick == nil || f.Name == nil {
			t.Error("a form is missing")
		}
	})
}
