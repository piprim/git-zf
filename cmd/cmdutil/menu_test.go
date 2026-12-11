package cmdutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

// scriptedMenuPrompter returns a canned pick (or error) instead of opening a
// huh form, and records what it was asked to show.
type scriptedMenuPrompter struct {
	// pick is answered once, picks in order; after them the menu is left
	// with esc. err, when set, is every answer.
	pick  string
	picks []string
	err   error
	calls int
	title string
	subs  []*cobra.Command
}

func (p *scriptedMenuPrompter) Select(_ context.Context, title string, subs []*cobra.Command) (string, error) {
	p.title = title
	p.subs = subs
	p.calls++
	if p.err != nil {
		return "", p.err
	}
	picks := p.picks
	if p.pick != "" {
		picks = []string{p.pick}
	}
	if p.calls > len(picks) {
		return "", huh.ErrUserAborted
	}

	return picks[p.calls-1], nil
}

// recordingSub builds a subcommand whose RunE records the *cobra.Command it
// was invoked with.
func recordingSub(name string, got **cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: "short for " + name,
		RunE: func(cmd *cobra.Command, _ []string) error {
			*got = cmd

			return nil
		},
	}
}

// newParent builds an executing-style parent command with a context, a
// captured stdout, and the given subcommands registered (so Help lists them).
func newParent(t *testing.T, subs ...*cobra.Command) (*cobra.Command, *bytes.Buffer) {
	t.Helper()

	var out bytes.Buffer
	parent := &cobra.Command{Use: "git-zf", Short: "root"}
	parent.SetOut(&out)
	parent.SetErr(&out)
	parent.AddCommand(subs...)
	// Mirror what cobra does before RunE: the executing command carries a ctx.
	parent.SetContext(t.Context())

	return parent, &out
}

func TestRunMenu(t *testing.T) {
	t.Parallel()

	t.Run("runs the picked subcommand as itself, holding the parent's context", func(t *testing.T) {
		t.Parallel()

		var gotCommit, gotIssue *cobra.Command
		commit := recordingSub("commit", &gotCommit)
		issue := recordingSub("issue", &gotIssue)
		parent, _ := newParent(t, commit, issue)
		p := &scriptedMenuPrompter{pick: "issue"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{commit, issue}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if gotCommit != nil {
			t.Error("commit RunE was called, want only issue")
		}
		if gotIssue != issue {
			t.Fatalf("issue RunE received %q, want the subcommand itself", gotIssue.Name())
		}
		if gotIssue.Context() != parent.Context() {
			t.Error("the subcommand does not hold the parent's context")
		}
		if p.calls != 2 {
			t.Errorf("menu shown %d times, want 2: again after the action", p.calls)
		}
	})

	t.Run("a subcommand writes where the parent's output is set", func(t *testing.T) {
		t.Parallel()

		hello := &cobra.Command{Use: "hello", RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprint(cmd.OutOrStdout(), "hello")

			return nil
		}}
		parent, out := newParent(t, hello)
		p := &scriptedMenuPrompter{pick: "hello"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{hello}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if out.String() != "hello" {
			t.Errorf("output = %q, want hello on the parent's stdout", out.String())
		}
	})

	t.Run("a menu inside a menu: the leaf holds the context and the streams", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		leaf := &cobra.Command{Use: "leaf", RunE: func(cmd *cobra.Command, _ []string) error {
			got = cmd
			fmt.Fprint(cmd.OutOrStdout(), "leaf")

			return nil
		}}
		mid := &cobra.Command{Use: "mid", RunE: func(cmd *cobra.Command, _ []string) error {
			return RunMenu(cmd, "mid:", []*cobra.Command{leaf}, &scriptedMenuPrompter{pick: "leaf"})
		}}
		mid.AddCommand(leaf)
		parent, out := newParent(t, mid)
		p := &scriptedMenuPrompter{pick: "mid"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{mid}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if got != leaf {
			t.Fatalf("leaf RunE received %q, want the leaf itself", got.Name())
		}
		if got.Context() != parent.Context() {
			t.Error("the leaf does not hold the root's context")
		}
		if out.String() != "leaf" {
			t.Errorf("output = %q, want leaf on the root's stdout", out.String())
		}
	})

	t.Run("passes title and subs through to the prompter", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		commit := recordingSub("commit", &got)
		parent, _ := newParent(t, commit)
		p := &scriptedMenuPrompter{pick: "commit"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{commit}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if p.title != "git zf:" {
			t.Errorf("title = %q, want %q", p.title, "git zf:")
		}
		if len(p.subs) != 1 || p.subs[0] != commit {
			t.Errorf("subs = %v, want [commit]", p.subs)
		}
	})

	t.Run("prints help when no interactive terminal is available", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		commit := recordingSub("commit", &got)
		parent, out := newParent(t, commit)
		p := &scriptedMenuPrompter{err: ErrMenuUnavailable}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{commit}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if got != nil {
			t.Error("subcommand RunE was called, want none")
		}
		if !strings.Contains(out.String(), "Available Commands:") || !strings.Contains(out.String(), "commit") {
			t.Errorf("help not printed, got:\n%s", out.String())
		}
	})

	t.Run("exits quietly when the user aborts the menu", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		commit := recordingSub("commit", &got)
		parent, out := newParent(t, commit)
		p := &scriptedMenuPrompter{err: huh.ErrUserAborted}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{commit}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if got != nil {
			t.Error("subcommand RunE was called, want none")
		}
		if out.Len() != 0 {
			t.Errorf("unexpected output: %q", out.String())
		}
	})

	t.Run("wraps other prompter errors", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		commit := recordingSub("commit", &got)
		parent, _ := newParent(t, commit)
		boom := errors.New("boom")
		p := &scriptedMenuPrompter{err: boom}

		err := RunMenu(parent, "git zf:", []*cobra.Command{commit}, p)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want wrapped boom", err)
		}
		if got != nil {
			t.Error("subcommand RunE was called, want none")
		}
	})

	t.Run("rejects a pick that matches no subcommand", func(t *testing.T) {
		t.Parallel()

		var got *cobra.Command
		commit := recordingSub("commit", &got)
		parent, _ := newParent(t, commit)
		p := &scriptedMenuPrompter{pick: "bogus"}

		err := RunMenu(parent, "git zf:", []*cobra.Command{commit}, p)
		if err == nil || !strings.Contains(err.Error(), "bogus") {
			t.Fatalf("err = %v, want error naming the unknown action", err)
		}
		if got != nil {
			t.Error("subcommand RunE was called, want none")
		}
	})

	t.Run("rejects a subcommand without RunE", func(t *testing.T) {
		t.Parallel()

		noRunE := &cobra.Command{Use: "version", Run: func(*cobra.Command, []string) {}}
		parent, _ := newParent(t, noRunE)
		p := &scriptedMenuPrompter{pick: "version"}

		err := RunMenu(parent, "git zf:", []*cobra.Command{noRunE}, p)
		if err == nil || !strings.Contains(err.Error(), "version") {
			t.Fatalf("err = %v, want error naming the subcommand", err)
		}
	})

	t.Run("prints the action's error and shows the menu again", func(t *testing.T) {
		t.Parallel()

		failing := &cobra.Command{Use: "commit", RunE: func(*cobra.Command, []string) error { return errors.New("boom") }}
		parent, out := newParent(t, failing)
		p := &scriptedMenuPrompter{pick: "commit"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{failing}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if out.String() != "error: commit: boom\n" || p.calls != 2 {
			t.Errorf("output = %q, menu shown %d times", out.String(), p.calls)
		}
	})

	t.Run("an aborted action is not an error", func(t *testing.T) {
		t.Parallel()

		aborted := &cobra.Command{Use: "commit", RunE: func(*cobra.Command, []string) error { return huh.ErrUserAborted }}
		parent, out := newParent(t, aborted)
		p := &scriptedMenuPrompter{pick: "commit"}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{aborted}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if out.Len() != 0 || p.calls != 2 {
			t.Errorf("output = %q, menu shown %d times", out.String(), p.calls)
		}
	})

	t.Run("runs several actions in a row", func(t *testing.T) {
		t.Parallel()

		var ran []string
		sub := func(name string) *cobra.Command {
			return &cobra.Command{Use: name, RunE: func(*cobra.Command, []string) error {
				ran = append(ran, name)

				return nil
			}}
		}
		a, b := sub("a"), sub("b")
		parent, _ := newParent(t, a, b)
		p := &scriptedMenuPrompter{picks: []string{"a", "b"}}

		if err := RunMenu(parent, "git zf:", []*cobra.Command{a, b}, p); err != nil {
			t.Fatalf("RunMenu: %v", err)
		}
		if strings.Join(ran, ",") != "a,b" {
			t.Errorf("ran = %v, want a then b", ran)
		}
	})
}

func TestMenuOptions(t *testing.T) {
	t.Parallel()

	subs := []*cobra.Command{
		{Use: "commit", Short: "Record changes to the repository"},
		{Use: "prune-tracker [flags]", Short: "Reap branches"},
	}

	opts := menuOptions(subs)

	t.Run("one option per subcommand", func(t *testing.T) {
		t.Parallel()

		if len(opts) != 2 {
			t.Fatalf("len(opts) = %d, want 2", len(opts))
		}
	})

	t.Run("label is the capitalised command name", func(t *testing.T) {
		t.Parallel()

		if opts[0].Label != "Commit" {
			t.Errorf("Label = %q, want %q", opts[0].Label, "Commit")
		}
		if opts[1].Label != "Prune-tracker" {
			t.Errorf("Label = %q, want %q", opts[1].Label, "Prune-tracker")
		}
	})

	t.Run("description is the command Short", func(t *testing.T) {
		t.Parallel()

		if opts[0].Desc != "Record changes to the repository" {
			t.Errorf("Desc = %q", opts[0].Desc)
		}
	})

	t.Run("value is the bare command name", func(t *testing.T) {
		t.Parallel()

		if opts[1].Value != "prune-tracker" {
			t.Errorf("Value = %q, want %q", opts[1].Value, "prune-tracker")
		}
	})
}

// The menu loop skips the pause RunSub adds: failed is what tells them apart.
func TestRunSub_Failed(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err    error
		failed bool
	}{
		"a failure is reported":  {errors.New("boom"), true},
		"esc is not a failure":   {huh.ErrUserAborted, false},
		"success is not failure": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sub := &cobra.Command{Use: "commit", RunE: func(*cobra.Command, []string) error { return tc.err }}
			parent, _ := newParent(t, sub)
			if failed, err := runAction(parent, sub); err != nil || failed != tc.failed {
				t.Errorf("failed=%v err=%v, want failed=%v", failed, err, tc.failed)
			}
		})
	}
}
