package pushflow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/git"
)

type fakeTagger struct {
	base     string
	baseErr  error
	tags     git.VersionTags
	tagsErr  error
	checkErr error // TagNameCheck itself fails
	pushErr  error

	checks  int                         // calls of TagNameCheck: each asks the remote
	checked []string                    // names handed to the check
	pushed  []string                    // "branch+tag" or "tag" of each push
	onPush  func(context.Context) error // runs instead of returning pushErr
}

func (f *fakeTagger) DefaultBaseBranch() (string, error) { return f.base, f.baseErr }
func (f *fakeTagger) VersionTags(context.Context, string) (git.VersionTags, error) {
	return f.tags, f.tagsErr
}

func (f *fakeTagger) TagNameCheck(context.Context) (func(string) error, error) {
	f.checks++
	if f.checkErr != nil {
		return nil, f.checkErr
	}

	return func(name string) error {
		f.checked = append(f.checked, name)

		return nil
	}, nil
}

func (f *fakeTagger) push(ctx context.Context, what string) error {
	f.pushed = append(f.pushed, what)
	if f.onPush != nil {
		return f.onPush(ctx)
	}

	return f.pushErr
}

func (f *fakeTagger) PushBranchAndTag(ctx context.Context, branch, tag string) error {
	return f.push(ctx, branch+"+"+tag)
}

func (f *fakeTagger) PushTagAlone(ctx context.Context, branch, tag string) error {
	return f.push(ctx, branch+": "+tag)
}

func newFakeTagger() *fakeTagger {
	return &fakeTagger{base: "main", tags: git.VersionTags{Last: "v0.21.4", Next: []git.NextVersion{
		{Name: "v0.21.5", Level: "patch"}, {Name: "v0.22.0", Level: "minor"}, {Name: "v1.0.0", Level: "major"},
	}}}
}

// noForms fails the test when one of the two forms is opened.
func noForms(t *testing.T) TagForms {
	t.Helper()

	return TagForms{
		Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
			t.Error("the tag question was asked")

			return "", false, nil
		},
		Name: func(context.Context, func(string) error) (string, error) {
			t.Error("the tag name was asked")

			return "", nil
		},
	}
}

// picks answers the list with tag, and fails the test on the name.
func picks(t *testing.T, tag string) TagForms {
	t.Helper()
	forms := noForms(t)
	forms.Pick = func(context.Context, string, []git.NextVersion) (string, bool, error) { return tag, false, nil }

	return forms
}

// noConfirm fails the test when the push question is asked.
func noConfirm(t *testing.T) ConfirmFunc {
	t.Helper()

	return func(context.Context, string) (bool, error) {
		t.Error("the push question was asked")

		return false, nil
	}
}

func TestNewTagOffer(t *testing.T) {
	t.Parallel()

	t.Run("no forms is no offer", func(t *testing.T) {
		t.Parallel()
		if NewTagOffer(newFakeTagger(), TagForms{}, true) != nil {
			t.Error("want nil: a test that wires no form opens none")
		}
	})

	t.Run("the production forms are both set", func(t *testing.T) {
		t.Parallel()
		if f := NewHuhTagForms(); f.Pick == nil || f.Name == nil {
			t.Error("a form is missing")
		}
	})
}

func TestPropose_TagNoQuestion(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		setup   func(p *fakePusher, g *fakeTagger, o *Opts)
		confirm ConfirmFunc
		pushed  []string // branches PushBranch got
		output  string   // what the output must hold
	}{
		{name: "nil offer", setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Tag = nil }, pushed: []string{"main"}},
		{
			name:  "another branch than the base",
			setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Branch = "topic" }, pushed: []string{"topic"},
		},
		{
			name:  "a branch really named heads/main",
			setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Branch = "heads/main" }, pushed: []string{"heads/main"},
		},
		{
			name:   "the base cannot be told",
			setup:  func(_ *fakePusher, g *fakeTagger, _ *Opts) { g.base, g.baseErr = "", errors.New("no base") },
			pushed: []string{"main"},
		},
		{
			name:  "no version tag",
			setup: func(_ *fakePusher, g *fakeTagger, _ *Opts) { g.tags = git.VersionTags{} }, pushed: []string{"main"},
		},
		{
			name:  "the tip is tagged already",
			setup: func(_ *fakePusher, g *fakeTagger, _ *Opts) { g.tags.Tagged = true }, pushed: []string{"main"},
		},
		{
			name:   "the remote will reject the push",
			setup:  func(p *fakePusher, _ *fakeTagger, _ *Opts) { p.dry.Kind = git.PushRejected },
			pushed: []string{"main"},
		},
		{
			name:  "--push",
			setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.AutoConfirm = true }, pushed: []string{"main"},
		},
		{
			name:   "the tags cannot be read",
			setup:  func(_ *fakePusher, g *fakeTagger, _ *Opts) { g.tagsErr = errors.New("bad refs") },
			pushed: []string{"main"}, output: "warning: version tags: bad refs\n",
		},
		{name: "push declined", confirm: no},
		{name: "--no-push", setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Skip = true }},
		{name: "no remote", setup: func(p *fakePusher, _ *fakeTagger, _ *Opts) { p.remote = "" }},
		{name: "-y", setup: func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.NonInteractive = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, g := newFake(), newFakeTagger()
			opts := Opts{Branch: "main", Tag: NewTagOffer(g, noForms(t), false)}
			if tc.setup != nil {
				tc.setup(p, g, &opts)
			}
			confirm := tc.confirm
			if confirm == nil {
				confirm = yes
			}
			if err := Propose(t.Context(), p, opts, confirm); err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if !slices.Equal(p.pushed, tc.pushed) {
				t.Errorf("pushed %v, want %v", p.pushed, tc.pushed)
			}
			if len(g.pushed) != 0 {
				t.Errorf("a tag was pushed: %v", g.pushed)
			}
			if !strings.Contains(p.out.String(), tc.output) {
				t.Errorf("output %q lacks %q", p.out, tc.output)
			}
		})
	}
}

func TestPropose_Tag(t *testing.T) {
	t.Parallel()

	t.Run("no tag picked", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, ""), false)}
		if err := Propose(t.Context(), p, opts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !slices.Equal(p.pushed, []string{"main"}) || len(g.pushed) != 0 {
			t.Errorf("pushed %v, with a tag %v; want main alone", p.pushed, g.pushed)
		}
		if !strings.HasSuffix(p.out.String(), "Pushed \"main\" to origin.\n") {
			t.Errorf("output %q", p.out)
		}
	})

	t.Run("a tag picked", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, "v0.21.5"), false)}
		if err := Propose(t.Context(), p, opts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(p.pushed) != 0 || !slices.Equal(g.pushed, []string{"main+v0.21.5"}) {
			t.Errorf("pushed alone %v, with a tag %v; want one push of both", p.pushed, g.pushed)
		}
		if !strings.HasSuffix(p.out.String(), "Pushed \"main\" and tag v0.21.5 to origin.\n") {
			t.Errorf("output %q", p.out)
		}
	})

	t.Run("asked after the push is confirmed", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		var order []string
		forms := noForms(t)
		forms.Pick = func(_ context.Context, last string, next []git.NextVersion) (string, bool, error) {
			order = append(order, "tag")
			if last != "v0.21.4" || !slices.Equal(next, g.tags.Next) {
				t.Errorf("asked with %q and %v", last, next)
			}

			return "", false, nil
		}
		confirm := func(context.Context, string) (bool, error) {
			order = append(order, "push")

			return true, nil
		}
		if err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, forms, false)}, confirm); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !slices.Equal(order, []string{"push", "tag"}) {
			t.Errorf("order = %v", order)
		}
	})

	// other opens the name form, which answers with names in turn.
	other := func(t *testing.T, picked *int, names ...string) TagForms {
		t.Helper()

		return TagForms{
			Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) {
				*picked++

				return "", len(names) > 0, nil
			},
			Name: func(_ context.Context, check func(string) error) (string, error) {
				name := names[0]
				names = names[1:]
				if err := check(name); err != nil {
					t.Errorf("check(%q) = %v", name, err)
				}

				return name, nil
			},
		}
	}

	t.Run("Ctrl+C on the list", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		forms := noForms(t)
		forms.Pick = func(context.Context, string, []git.NextVersion) (string, bool, error) {
			return "", false, huh.ErrUserAborted
		}
		err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, forms, false)}, yes)
		if !errors.Is(err, huh.ErrUserAborted) || len(p.pushed)+len(g.pushed) != 0 {
			t.Errorf("err %v, pushed %v %v; want an abort and nothing pushed", err, p.pushed, g.pushed)
		}
	})

	t.Run("Ctrl+C on the name", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		forms := TagForms{
			Pick: func(context.Context, string, []git.NextVersion) (string, bool, error) { return "", true, nil },
			Name: func(context.Context, func(string) error) (string, error) { return "", huh.ErrUserAborted },
		}
		err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, forms, false)}, yes)
		if !errors.Is(err, huh.ErrUserAborted) || len(p.pushed)+len(g.pushed) != 0 {
			t.Errorf("err %v, pushed %v %v; want an abort and nothing pushed", err, p.pushed, g.pushed)
		}
	})

	for _, empty := range []string{"", "  "} {
		t.Run("an empty name goes back to the list: "+empty+".", func(t *testing.T) {
			t.Parallel()
			p, g := newFake(), newFakeTagger()
			picked := 0
			opts := Opts{Branch: "main", Tag: NewTagOffer(g, other(t, &picked, empty), false)}
			if err := Propose(t.Context(), p, opts, yes); err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if picked != 2 || len(g.checked) != 0 {
				t.Errorf("the list was shown %d times, names checked %q; want 2 and none", picked, g.checked)
			}
			if !slices.Equal(p.pushed, []string{"main"}) || len(g.pushed) != 0 {
				t.Errorf("pushed %v, with a tag %v; want main alone", p.pushed, g.pushed)
			}
		})
	}

	t.Run("the remote is read once however often the name is asked", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		picked := 0
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, other(t, &picked, "", "", "beta"), false)}
		if err := Propose(t.Context(), p, opts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if picked != 3 || g.checks != 1 || !slices.Equal(g.pushed, []string{"main+beta"}) {
			t.Errorf("list shown %d times, remote read %d times, pushed %q; want 3, 1 and beta", picked, g.checks, g.pushed)
		}
	})

	t.Run("spaces around a name are dropped", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		picked := 0
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, other(t, &picked, " beta "), false)}
		if err := Propose(t.Context(), p, opts, yes); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if !slices.Equal(g.checked, []string{"beta"}) || !slices.Equal(g.pushed, []string{"main+beta"}) {
			t.Errorf("checked %q, pushed %q; want beta", g.checked, g.pushed)
		}
	})

	t.Run("the names cannot be read", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		g.checkErr = errors.New("bad refs")
		forms := noForms(t)
		forms.Pick = func(context.Context, string, []git.NextVersion) (string, bool, error) { return "", true, nil }
		err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, forms, false)}, yes)
		if !errors.Is(err, g.checkErr) || len(p.pushed)+len(g.pushed) != 0 {
			t.Errorf("err %v, pushed %v %v; want the error and nothing pushed", err, p.pushed, g.pushed)
		}
	})

	t.Run("a failed push is the error", func(t *testing.T) {
		t.Parallel()
		p, g := newFake(), newFakeTagger()
		g.pushErr = errors.New("denied")
		err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, "v0.21.5"), false)}, yes)
		if !errors.Is(err, g.pushErr) {
			t.Errorf("err = %v, want the push's", err)
		}
		if strings.Contains(p.out.String(), "Pushed") {
			t.Errorf("output %q says it was pushed", p.out)
		}
	})
}

func TestPropose_TagAlone(t *testing.T) {
	t.Parallel()

	// upToDate is a preview with nothing left to push.
	upToDate := func() *fakePusher {
		p := newFake()
		p.dry, p.dryOK = git.PushOutcome{Kind: git.PushUpToDate}, false

		return p
	}

	t.Run("asked without the push question", func(t *testing.T) {
		t.Parallel()
		p, g := upToDate(), newFakeTagger()
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, "v0.21.5"), true)}
		if err := Propose(t.Context(), p, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(p.pushed) != 0 || !slices.Equal(g.pushed, []string{"main: v0.21.5"}) {
			t.Errorf("pushed %v and %v, want the tag alone", p.pushed, g.pushed)
		}
		if p.out.String() != "Pushed tag v0.21.5 to origin.\n" {
			t.Errorf("output %q", p.out)
		}
	})

	t.Run("no tag picked", func(t *testing.T) {
		t.Parallel()
		p, g := upToDate(), newFakeTagger()
		opts := Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, ""), true)}
		if err := Propose(t.Context(), p, opts, noConfirm(t)); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		if len(p.pushed)+len(g.pushed) != 0 || p.out.Len() != 0 {
			t.Errorf("pushed %v %v, output %q; want nothing", p.pushed, g.pushed, p.out)
		}
	})

	t.Run("a failed push is the error", func(t *testing.T) {
		t.Parallel()
		p, g := upToDate(), newFakeTagger()
		g.pushErr = errors.New("denied")
		err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, "v0.21.5"), true)}, noConfirm(t))
		if !errors.Is(err, g.pushErr) || p.out.Len() != 0 {
			t.Errorf("err %v, output %q; want the push's error alone", err, p.out)
		}
	})

	for _, tc := range []struct {
		name  string
		setup func(p *fakePusher, g *fakeTagger, o *Opts)
	}{
		{"not allowed by the caller", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Tag.Alone = false }},
		{"no offer", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Tag = nil }},
		{"an unreadable preview", func(p *fakePusher, _ *fakeTagger, _ *Opts) { p.dry.Kind = git.PushUnknown }},
		{"a preview error", func(p *fakePusher, _ *fakeTagger, _ *Opts) { p.dryErr = errors.New("unreachable") }},
		{"a rejected push, declined", func(p *fakePusher, _ *fakeTagger, _ *Opts) {
			p.dry.Kind, p.dryOK = git.PushRejected, true
		}},
		{"--push", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.AutoConfirm = true }},
		{"--no-push", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Skip = true }},
		{"-y", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.NonInteractive = true }},
		{"another branch than the base", func(_ *fakePusher, _ *fakeTagger, o *Opts) { o.Branch = "topic" }},
		{"the tip is tagged already", func(_ *fakePusher, g *fakeTagger, _ *Opts) { g.tags.Tagged = true }},
	} {
		t.Run("nothing asked: "+tc.name, func(t *testing.T) {
			t.Parallel()
			p, g := upToDate(), newFakeTagger()
			opts := Opts{Branch: "main", Tag: NewTagOffer(g, noForms(t), true)}
			tc.setup(p, g, &opts)
			if err := Propose(t.Context(), p, opts, no); err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if len(p.pushed)+len(g.pushed) != 0 {
				t.Errorf("pushed %v %v, want nothing", p.pushed, g.pushed)
			}
		})
	}
}
