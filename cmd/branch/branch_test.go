package branch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
)

func TestBranchList(t *testing.T) {
	t.Parallel()

	t.Run("json output includes branch and issue fields", func(t *testing.T) {
		t.Parallel()

		s := newPruneRig(t).client
		branchtest.Seed(t, s, branch.Op{Branch: "ABC-42@feat@add-oauth-login@550e8400", Title: "Add OAuth login"},
			branch.StatusInProgress)

		var buf bytes.Buffer
		if err := runList(t.Context(), &buf, s, listFlags{jsonOut: true}); err != nil {
			t.Fatalf("runList: %v", err)
		}

		var rows []branch.Row
		if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("got %d rows, want 1", len(rows))
		}
		if rows[0].IssueSlug != "ABC-42" {
			t.Errorf("IssueSlug = %q, want ABC-42", rows[0].IssueSlug)
		}
		if rows[0].BranchName != "ABC-42@feat@add-oauth-login@550e8400" {
			t.Errorf("BranchName = %q", rows[0].BranchName)
		}
		if rows[0].Status != "in_progress" {
			t.Errorf("Status = %q, want in_progress", rows[0].Status)
		}
	})

	t.Run("json output is an empty array for a repository with no tracked branch", func(t *testing.T) {
		t.Parallel()

		s := newPruneRig(t).client
		var buf bytes.Buffer
		if err := runList(t.Context(), &buf, s, listFlags{jsonOut: true}); err != nil {
			t.Fatalf("runList: %v", err)
		}

		var rows []branch.Row
		if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(rows) != 0 {
			t.Errorf("got %d rows, want 0", len(rows))
		}
	})

	t.Run("stdout output includes header and branch slug", func(t *testing.T) {
		t.Parallel()

		s := newPruneRig(t).client
		branchtest.Seed(t, s, branch.Op{Branch: "XY-1@feat@some-feature@aabbccdd", Title: "Some feature"},
			branch.StatusInProgress)

		var buf bytes.Buffer
		if err := runList(t.Context(), &buf, s, listFlags{stdout: true}); err != nil {
			t.Fatalf("runList: %v", err)
		}

		out := buf.String()
		if !strings.Contains(out, "ISSUE ID") {
			t.Errorf("output missing ISSUE ID header: %q", out)
		}
		if !strings.Contains(out, "XY-1") {
			t.Errorf("output missing issue slug XY-1: %q", out)
		}
	})

	t.Run("stdout output says 'No branches found' for a repository with no tracked branch", func(t *testing.T) {
		t.Parallel()

		s := newPruneRig(t).client
		var buf bytes.Buffer
		if err := runList(t.Context(), &buf, s, listFlags{stdout: true}); err != nil {
			t.Fatalf("runList: %v", err)
		}
		if !strings.Contains(buf.String(), "No branches found.") {
			t.Errorf("expected 'No branches found.', got: %q", buf.String())
		}
	})
}

// TestNewCmd_Flags pins the flags of `branch new` and that the command runs
// as itself, the way a menu runs it (cmdutil.RunSub): no flag parsed.
func TestNewCmd_Flags(t *testing.T) {
	b := New(&config.AppConfig{}, Actions{})
	root := b.GetRootCmd()

	t.Run("new subcommand still defines --variant", func(t *testing.T) {
		newSub, _, err := root.Find([]string{"new"})
		if err != nil {
			t.Fatalf("find new subcommand: %v", err)
		}
		if newSub.Flags().Lookup("variant") == nil {
			t.Fatal("new subcommand lost its --variant flag")
		}
	})

	t.Run("new run as itself fails outside a repository", func(t *testing.T) {
		t.Chdir(t.TempDir()) // a directory outside any git repo

		newSub, _, err := root.Find([]string{"new"})
		if err != nil {
			t.Fatalf("find new subcommand: %v", err)
		}

		newSub.SetContext(t.Context())
		err = newSub.RunE(newSub, nil) // what a menu does
		if err == nil {
			t.Fatal("expected an error outside a git repo, got nil")
		}
		if !strings.Contains(err.Error(), "git repository") {
			t.Fatalf("expected a git-repository error, got: %v", err)
		}
	})
}

func TestBranchList_ShowsABranchStartedInAnotherClone(t *testing.T) {
	t.Parallel()

	origin := newPruneOrigin(t)
	alice, bob := newPruneRigWithOrigin(t, origin), newPruneRigWithOrigin(t, origin)

	alice.seedIssueAndBranch(t, "TM-1", "TM-1@feat@theirs", "feat")
	if err := branch.Push(t.Context(), alice.client, "TM-1"); err != nil {
		t.Fatalf("alice push branch ref: %v", err)
	}

	// branch list does not contact the remote: it shows what a plain
	// `git fetch` brought, once `git zf init` has configured the refspecs.
	if _, err := bob.client.ConfigureChainFetch(t.Context()); err != nil {
		t.Fatalf("ConfigureChainFetch: %v", err)
	}
	bob.runPruneGit(t, "fetch", "-q", "origin")

	var buf bytes.Buffer
	if err := runList(t.Context(), &buf, bob.client, listFlags{jsonOut: true}); err != nil {
		t.Fatalf("runList: %v", err)
	}

	var rows []branch.Row
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	t.Run("the other clone's branch is listed as in progress", func(t *testing.T) {
		if len(rows) != 1 || rows[0].BranchName != "TM-1@feat@theirs" || rows[0].Status != branch.StatusInProgress {
			t.Errorf("rows = %+v", rows)
		}
	})

	t.Run("the JSON row has no issue_id field", func(t *testing.T) {
		if strings.Contains(buf.String(), "issue_id") {
			t.Errorf("json = %s", buf.String())
		}
	})
}

func TestPrCmd(t *testing.T) {
	root := New(&config.AppConfig{}, Actions{}).GetRootCmd()

	t.Run("branch pr is registered", func(t *testing.T) {
		if _, _, err := root.Find([]string{"pr"}); err != nil {
			t.Fatalf("find pr: %v", err)
		}
	})
	t.Run("pr run as itself fails outside a repository", func(t *testing.T) {
		t.Chdir(t.TempDir())
		sub, _, _ := root.Find([]string{"pr"})
		sub.SetContext(t.Context())
		if err := sub.RunE(sub, nil); err == nil { // what a menu does
			t.Fatal("expected an error outside a git repo, got nil")
		}
	})
}

func TestBranchRootCmd_Long(t *testing.T) {
	long := New(&config.AppConfig{}, Actions{}).GetRootCmd().Long

	t.Run("describes the table and its shortcut keys, not a menu", func(t *testing.T) {
		if strings.Contains(long, "a menu offers") || !strings.Contains(long, "S ") || !strings.Contains(long, "every local branch") {
			t.Errorf("Long:\n%s", long)
		}
		for _, want := range []string{"C checks out", "D twice deletes", "u opens a pull request"} {
			if !strings.Contains(long, want) {
				t.Errorf("Long misses %q:\n%s", want, long)
			}
		}
	})
	t.Run("m on the current row asks the target and checks nothing out", func(t *testing.T) {
		if strings.Contains(long, "checks it out first") || !strings.Contains(long, "which asks for the target") {
			t.Errorf("Long:\n%s", long)
		}
	})
}

func TestMergeCmd_Help(t *testing.T) {
	root := New(&config.AppConfig{}, Actions{}).GetRootCmd()
	merge, _, err := root.Find([]string{"merge"})
	if err != nil {
		t.Fatalf("find merge: %v", err)
	}
	long := strings.Join(strings.Fields(merge.Long), " ") // the wrapping is not the text

	t.Run("the short line names no current branch", func(t *testing.T) {
		if merge.Short != "Merge a branch into another" {
			t.Errorf("Short = %q", merge.Short)
		}
	})
	t.Run("both questions are described", func(t *testing.T) {
		if !strings.Contains(long, "then the branch to merge it into") {
			t.Errorf("Long:\n%s", merge.Long)
		}
	})
	t.Run("the target is no longer the current branch", func(t *testing.T) {
		if strings.Contains(long, "into the current branch") {
			t.Errorf("Long:\n%s", merge.Long)
		}
	})
	t.Run("nothing is checked out before the merge is confirmed", func(t *testing.T) {
		if !strings.Contains(long, "Nothing is checked out before the merge is confirmed") {
			t.Errorf("Long:\n%s", merge.Long)
		}
	})
}

// tableDepsFor is what runTable opens the table with: the actions of other
// command groups are the ones the root lent.
func TestTableDepsFor(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	inProgress := branch.Row{BranchName: "12@feat@x", Status: branch.StatusInProgress}

	t.Run("without actions, close issue and log are not wired", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		b := New(r.cfg, Actions{})
		d := b.tableDepsFor(b.GetRootCmd(), r.client, "")
		if d.closeIssue != nil || d.log != nil {
			t.Errorf("closeIssue wired = %v, log wired = %v", d.closeIssue != nil, d.log != nil)
		}
	})

	t.Run("without actions, the table offers neither entry", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		b := New(r.cfg, Actions{})
		got := offeredEntries(b.tableDepsFor(b.GetRootCmd(), r.client, ""), &inProgress)
		if slices.Contains(got, actionIssueClose) || slices.Contains(got, actionLog) {
			t.Errorf("entries = %v", got)
		}
	})

	// lent records what the table hands to the actions of the root.
	type lent struct {
		streams   []*pkg.IO
		slug, tip string
		client    *git.Client
		ref       string
	}
	recording := func(l *lent) Actions {
		return Actions{
			CloseIssue: func(_ context.Context, ioStreams *pkg.IO, issueSlug, branchName string) error {
				l.streams = append(l.streams, ioStreams)
				l.slug, l.tip = issueSlug, branchName

				return nil
			},
			Log: func(_ context.Context, c *git.Client, ref string) error {
				l.client, l.ref = c, ref

				return nil
			},
		}
	}

	t.Run("with actions, the table offers both entries", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		b := New(r.cfg, recording(&lent{}))
		got := offeredEntries(b.tableDepsFor(b.GetRootCmd(), r.client, ""), &inProgress)
		if !slices.Contains(got, actionIssueClose) || !slices.Contains(got, actionLog) {
			t.Errorf("entries = %v", got)
		}
	})

	t.Run("with actions, a close reaches the lent func with the issue, the branch and streams", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		var l lent
		b := New(r.cfg, recording(&l))
		d := b.tableDepsFor(b.GetRootCmd(), r.client, "")

		if err := d.closeIssue(ctx, "12", "12@feat@x"); err != nil {
			t.Fatalf("closeIssue: %v", err)
		}
		if l.slug != "12" || l.tip != "12@feat@x" || len(l.streams) != 1 || l.streams[0] == nil {
			t.Errorf("close got slug %q, branch %q, streams %v", l.slug, l.tip, l.streams)
		}
	})

	t.Run("with actions, a log reaches the lent func with the table's client and the ref", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		var l lent
		b := New(r.cfg, recording(&l))
		d := b.tableDepsFor(b.GetRootCmd(), r.client, "")

		if err := d.log(ctx, "main"); err != nil {
			t.Fatalf("log: %v", err)
		}
		if l.client != r.client || l.ref != "main" {
			t.Errorf("log got client %p (want %p), ref %q", l.client, r.client, l.ref)
		}
	})

	t.Run("track asks the group's prompter, the one branch new asks", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		r.addLocalBranch(t, "spike")
		form := &scriptedTrackPrompter{Err: huh.ErrUserAborted}
		b := New(r.cfg, Actions{})
		b.startPrompter = form

		err := b.tableDepsFor(b.GetRootCmd(), r.client, "").track(ctx, "spike")
		if !errors.Is(err, huh.ErrUserAborted) || !form.Opened {
			t.Errorf("err = %v, form opened = %v", err, form.Opened)
		}
	})

	t.Run("each close gets its own streams", func(t *testing.T) {
		t.Parallel()
		r := newMergeRig(t)
		var l lent
		b := New(r.cfg, recording(&l))
		d := b.tableDepsFor(b.GetRootCmd(), r.client, "")
		for range 2 {
			if err := d.closeIssue(ctx, "12", "12@feat@x"); err != nil {
				t.Fatalf("closeIssue: %v", err)
			}
		}
		if l.streams[0] == l.streams[1] || l.streams[0] == r.client.IO() || l.streams[1] == r.client.IO() {
			t.Errorf("streams shared: %p %p, client %p", l.streams[0], l.streams[1], r.client.IO())
		}
	})
}
