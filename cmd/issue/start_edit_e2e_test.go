package issue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
)

// The edit of the proposed branch name: `e` on the question that creates the
// branch or the worktree (ConfirmEdit), then the slug input (EditBranchSlug).

// editSubject slugs to more than branch.MaxSlugLen characters: the proposed
// name is cut mid-word, which is what the edit is for.
const editSubject = "Add the export of invoices to the accounting software"

func editIssue(id string) *issuepkg.Issue {
	return &issuepkg.Issue{Type: "feat", Issue: tracker.Issue{ID: id, Subject: editSubject}}
}

// proposedName is the name the start proposes for editIssue(id).
func proposedName(id string) string { return id + "@feat@" + branch.Slug(editSubject) }

// conflictVariant plays the conflict picker's "create a variant": a branch
// whose name exists gets label as its variant, any other is returned as is.
func conflictVariant(label string) func(*git.Client, *branch.Branch) (*branch.Branch, error) {
	return func(c *git.Client, b *branch.Branch) (*branch.Branch, error) {
		exists, err := c.BranchExists(b.Name())
		if err != nil || !exists {
			return b, err
		}

		return b.WithSlug(b.Title(), label)
	}
}

// localBranches lists the rig's local branches, sorted.
func localBranches(t *testing.T, rig *startTestRig) []string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	cmd.Dir = rig.dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git for-each-ref: %v", err)
	}

	return strings.Fields(string(out))
}

func assertBranch(t *testing.T, rig *startTestRig, name string, want bool) {
	t.Helper()

	if got := slices.Contains(localBranches(t, rig), name); got != want {
		t.Errorf("branch %q exists = %v, want %v (branches: %v)", name, got, want, localBranches(t, rig))
	}
}

func assertOnlyMain(t *testing.T, rig *startTestRig) {
	t.Helper()

	if got := localBranches(t, rig); !slices.Equal(got, []string{"main"}) {
		t.Errorf("branches = %v, want main alone", got)
	}
}

func assertNoChain(t *testing.T, rig *startTestRig, id string) {
	t.Helper()

	st, err := branch.Load(t.Context(), rig.client, id)
	if err != nil {
		t.Fatalf("branch.Load: %v", err)
	}
	if st != nil {
		t.Errorf("branch chain of %s = %+v, want none", id, st.Entries)
	}
}

func TestRunIssueStart_EditName_ThenYes(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	const edited = "ABC-10@feat@export-invoices"
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-10"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "Export Invoices"}},
	}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("the branch has the edited name", func(t *testing.T) {
		assertBranch(t, rig, edited, true)
	})

	t.Run("the proposed name was not created", func(t *testing.T) {
		assertBranch(t, rig, proposedName("ABC-10"), false)
	})

	t.Run("the input opens on the proposed slug", func(t *testing.T) {
		want := []slugOffer{{Prefix: "ABC-10@feat@", Slug: branch.Slug(editSubject), Variant: ""}}
		if !slices.Equal(prompter.SlugOffers, want) {
			t.Errorf("SlugOffers = %+v, want %+v", prompter.SlugOffers, want)
		}
	})

	t.Run("the question names the proposed branch, then the edited one", func(t *testing.T) {
		want := []string{
			fmt.Sprintf("Create branch %q based on %q?", proposedName("ABC-10"), "main"),
			fmt.Sprintf("Create branch %q based on %q?", edited, "main"),
		}
		if !slices.Equal(prompter.ConfirmMessages, want) {
			t.Errorf("ConfirmMessages = %q, want %q", prompter.ConfirmMessages, want)
		}
	})

	t.Run("the record holds the edited branch and the issue's title", func(t *testing.T) {
		st, err := branch.Load(t.Context(), rig.client, "ABC-10")
		if err != nil {
			t.Fatalf("branch.Load: %v", err)
		}
		if st == nil {
			t.Fatal("expected a branch chain, got none")
		}
		if st.Entry(edited) == nil || st.Entry(proposedName("ABC-10")) != nil {
			t.Errorf("entries = %+v, want %q alone", st.Entries, edited)
		}
		if st.Title != editSubject {
			t.Errorf("Title = %q, want the issue's %q", st.Title, editSubject)
		}
	})
}

func TestRunIssueStart_EditName_ThenNo(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-11"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmNo},
		Slugs:         []slugAnswer{{Raw: "export"}},
	}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("nothing is created", func(t *testing.T) {
		assertOnlyMain(t, rig)
	})

	t.Run("stdout says Aborted.", func(t *testing.T) {
		if got := rig.stdout.String(); !strings.Contains(got, "Aborted.") {
			t.Errorf("stdout = %q, want Aborted.", got)
		}
	})

	t.Run("no branch is recorded", func(t *testing.T) {
		assertNoChain(t, rig, "ABC-11")
	})
}

func TestRunIssueStart_EditName_Worktree(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-12"),
		UseWorktree:   true,
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "export"}},
	}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	editedPath := filepath.Join(rig.dir, ".worktrees", "ABC-12@feat@export")

	t.Run("the worktree is at the edited name's path", func(t *testing.T) {
		if _, err := os.Stat(editedPath); err != nil {
			t.Errorf("worktree dir %q not found: %v", editedPath, err)
		}
	})

	t.Run("no worktree at the proposed name's path", func(t *testing.T) {
		proposedPath := filepath.Join(rig.dir, ".worktrees", proposedName("ABC-12"))
		if _, err := os.Stat(proposedPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat %q: %v, want not exist", proposedPath, err)
		}
	})

	t.Run("the second question holds the new path", func(t *testing.T) {
		if len(prompter.ConfirmMessages) != 2 {
			t.Fatalf("ConfirmMessages = %q, want two", prompter.ConfirmMessages)
		}
		want := fmt.Sprintf("Create worktree %q at %q based on %q?", "ABC-12@feat@export", editedPath, "main")
		if prompter.ConfirmMessages[1] != want {
			t.Errorf("ConfirmMessages[1] = %q, want %q", prompter.ConfirmMessages[1], want)
		}
	})

	t.Run("the branch is the edited one", func(t *testing.T) {
		assertBranch(t, rig, "ABC-12@feat@export", true)
		assertBranch(t, rig, proposedName("ABC-12"), false)
	})
}

func TestRunIssueStart_EditName_ToExistingName(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	rig.runGit(t, "branch", "ABC-13@feat@taken", "main")
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-13"),
		OnConflict:    conflictVariant("two"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "taken"}},
	}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("the conflict check gets the edited branch", func(t *testing.T) {
		want := []string{proposedName("ABC-13"), "ABC-13@feat@taken"}
		if !slices.Equal(prompter.ConflictSeen, want) {
			t.Errorf("ConflictSeen = %q, want %q", prompter.ConflictSeen, want)
		}
	})

	t.Run("the variant is built on the edited slug", func(t *testing.T) {
		assertBranch(t, rig, "ABC-13@feat@taken@two", true)
	})
}

func TestRunIssueStart_EditName_KeepsFlagVariant(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-14"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "short"}},
	}
	flags := issuepkg.IssueStartFlags{Variant: "Spike One"}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(flags), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("the edited name keeps the flag's variant", func(t *testing.T) {
		assertBranch(t, rig, "ABC-14@feat@short@spike-one", true)
	})

	t.Run("the input is told the slugged variant", func(t *testing.T) {
		if len(prompter.SlugOffers) != 1 || prompter.SlugOffers[0].Variant != "spike-one" {
			t.Errorf("SlugOffers = %+v, want one with the variant spike-one", prompter.SlugOffers)
		}
	})
}

func TestRunIssueStart_EditName_DropsConflictVariant(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, flag    string
		existing      string // created first: the name the start proposes
		wantOffered   string // the variant the input is told
		wantCreated   string
		wantFirstAsks string
	}{
		{
			name: "no flag", flag: "",
			existing:      proposedName("ABC-15"),
			wantCreated:   "ABC-15@feat@other",
			wantFirstAsks: proposedName("ABC-15") + "@two",
		},
		{
			name: "the flag's variant is back", flag: "spike",
			existing:      proposedName("ABC-15") + "@spike",
			wantOffered:   "spike",
			wantCreated:   "ABC-15@feat@other@spike",
			wantFirstAsks: proposedName("ABC-15") + "@two",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rig := newStartRig(t)
			rig.runGit(t, "branch", tc.existing, "main")
			prompter := &scriptedStartPrompter{
				IssueFromUser: editIssue("ABC-15"),
				OnConflict:    conflictVariant("two"),
				Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
				Slugs:         []slugAnswer{{Raw: "other"}},
			}
			flags := issuepkg.IssueStartFlags{Variant: tc.flag}

			if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(flags), prompter); err != nil {
				t.Fatalf("RunIssueStart: %v", err)
			}

			t.Run("the first question names the conflict variant", func(t *testing.T) {
				want := fmt.Sprintf("Create branch %q based on %q?", tc.wantFirstAsks, "main")
				if len(prompter.ConfirmMessages) == 0 || prompter.ConfirmMessages[0] != want {
					t.Errorf("ConfirmMessages = %q, want the first to be %q", prompter.ConfirmMessages, want)
				}
			})

			t.Run("the input is told the flag's variant, never the conflict one", func(t *testing.T) {
				if len(prompter.SlugOffers) != 1 || prompter.SlugOffers[0].Variant != tc.wantOffered {
					t.Errorf("SlugOffers = %+v, want one with the variant %q", prompter.SlugOffers, tc.wantOffered)
				}
			})

			t.Run("the edited branch has the flag's variant alone", func(t *testing.T) {
				assertBranch(t, rig, tc.wantCreated, true)
			})

			t.Run("no branch keeps the conflict variant", func(t *testing.T) {
				for _, name := range localBranches(t, rig) {
					if strings.HasSuffix(name, "@two") {
						t.Errorf("branch %q was created", name)
					}
				}
			})
		})
	}
}

func TestRunIssueStart_EditName_Unchanged(t *testing.T) {
	t.Parallel()

	slug := branch.Slug(editSubject)

	for _, tc := range []struct {
		name   string
		answer slugAnswer
	}{
		{"the input is left", slugAnswer{Left: true}},
		{"a capital and a trailing space are no change", slugAnswer{Raw: strings.ToUpper(slug) + " "}},
		{"enter on the same slug", slugAnswer{Raw: slug}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rig := newStartRig(t)
			proposed := proposedName("ABC-16")
			rig.runGit(t, "branch", proposed, "main")
			prompter := &scriptedStartPrompter{
				IssueFromUser: editIssue("ABC-16"),
				OnConflict:    conflictVariant("two"),
				Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
				Slugs:         []slugAnswer{tc.answer},
			}

			if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
				t.Fatalf("RunIssueStart: %v", err)
			}

			t.Run("the conflict check is not run again", func(t *testing.T) {
				if len(prompter.ConflictSeen) != 1 {
					t.Errorf("ConflictSeen = %q, want one call", prompter.ConflictSeen)
				}
			})

			t.Run("the question is asked again as it was", func(t *testing.T) {
				msgs := prompter.ConfirmMessages
				if len(msgs) != 2 || msgs[0] != msgs[1] {
					t.Errorf("ConfirmMessages = %q, want the same question twice", msgs)
				}
			})

			t.Run("the branch keeps its conflict variant", func(t *testing.T) {
				assertBranch(t, rig, proposed+"@two", true)
			})
		})
	}
}

func TestRunIssueStart_EditName_TwoEdits(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-17"),
		Confirms: []issueflow.ConfirmAnswer{
			issueflow.ConfirmEdit, issueflow.ConfirmEdit, issueflow.ConfirmYes,
		},
		Slugs: []slugAnswer{{Raw: "first"}, {Raw: "second"}},
	}

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("the second input is prefilled with the first edit", func(t *testing.T) {
		if len(prompter.SlugOffers) != 2 || prompter.SlugOffers[1].Slug != "first" {
			t.Errorf("SlugOffers = %+v, want the second to offer %q", prompter.SlugOffers, "first")
		}
	})

	t.Run("the branch has the last name", func(t *testing.T) {
		assertBranch(t, rig, "ABC-17@feat@second", true)
		assertBranch(t, rig, "ABC-17@feat@first", false)
	})
}

func TestRunIssueStart_EditName_CutAt50(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-18"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: strings.Repeat("a", 60)}},
	}
	want := "ABC-18@feat@" + strings.Repeat("a", branch.MaxSlugLen)

	if err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter); err != nil {
		t.Fatalf("RunIssueStart: %v", err)
	}

	t.Run("the branch is cut at the cap", func(t *testing.T) {
		assertBranch(t, rig, want, true)
	})

	t.Run("the question shows the cut name", func(t *testing.T) {
		wantMsg := fmt.Sprintf("Create branch %q based on %q?", want, "main")
		if len(prompter.ConfirmMessages) != 2 || prompter.ConfirmMessages[1] != wantMsg {
			t.Errorf("ConfirmMessages = %q, want the second to be %q", prompter.ConfirmMessages, wantMsg)
		}
	})

	t.Run("Parse reads the name", func(t *testing.T) {
		parsed, err := branch.Parse(want)
		if err != nil {
			t.Fatalf("Parse(%q): %v", want, err)
		}
		if parsed.IssueID() != "ABC-18" || parsed.Type() != "feat" || parsed.Variant() != "" {
			t.Errorf("Parse(%q) = %+v", want, parsed)
		}
	})
}

// A scripted or future prompter may hand back what the form refuses.
func TestRunIssueStart_EditName_SlugsToNothing(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-19"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "!!!"}},
	}

	err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter)

	t.Run("the start fails", func(t *testing.T) {
		if err == nil {
			t.Error("RunIssueStart: no error for an input that slugs to nothing")
		}
	})

	t.Run("nothing is created, no fallback slug", func(t *testing.T) {
		assertOnlyMain(t, rig)
	})

	t.Run("the question is not asked again", func(t *testing.T) {
		if len(prompter.ConfirmMessages) != 1 {
			t.Errorf("ConfirmMessages = %q, want one", prompter.ConfirmMessages)
		}
	})
}

// The edited name exists and the operator picks "checkout" or "abort" in the
// conflict picker.
func TestRunIssueStart_EditName_ConflictStops(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t)
	prompter := &scriptedStartPrompter{
		IssueFromUser: editIssue("ABC-20"),
		Confirms:      []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
		Slugs:         []slugAnswer{{Raw: "taken"}},
		OnConflict: func(_ *git.Client, b *branch.Branch) (*branch.Branch, error) {
			if b.Name() == "ABC-20@feat@taken" {
				return nil, nil //nolint:nilnil // "stop here", as the interface says
			}

			return b, nil
		},
	}

	err := issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter)

	t.Run("the start stops with no error", func(t *testing.T) {
		if err != nil {
			t.Errorf("RunIssueStart: %v", err)
		}
	})

	t.Run("no second question", func(t *testing.T) {
		if len(prompter.ConfirmMessages) != 1 {
			t.Errorf("ConfirmMessages = %q, want one", prompter.ConfirmMessages)
		}
	})

	t.Run("no branch", func(t *testing.T) {
		assertOnlyMain(t, rig)
	})

	t.Run("no record", func(t *testing.T) {
		assertNoChain(t, rig, "ABC-20")
	})
}

// The context ends at the question (ctrl+c under tui.InterruptContext, a
// timeout): the loop must end, whatever the question answered.
func TestRunIssueStart_EditName_DoneContext(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		answer issueflow.ConfirmAnswer
	}{
		{"the question answered edit", issueflow.ConfirmEdit},
		{"the question answered yes", issueflow.ConfirmYes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rig := newStartRig(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			prompter := &scriptedStartPrompter{
				IssueFromUser: editIssue("ABC-21"),
				Confirms:      []issueflow.ConfirmAnswer{tc.answer, tc.answer, tc.answer},
				Slugs:         []slugAnswer{{Left: true}, {Left: true}, {Left: true}},
				OnConfirm:     cancel,
			}

			err := issueflow.RunIssueStart(ctx, rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter)

			t.Run("the error is the context's", func(t *testing.T) {
				if !errors.Is(err, context.Canceled) {
					t.Errorf("RunIssueStart: %v, want context.Canceled", err)
				}
			})

			t.Run("nothing is created", func(t *testing.T) {
				assertOnlyMain(t, rig)
			})

			t.Run("the question is asked once", func(t *testing.T) {
				if len(prompter.ConfirmMessages) != 1 {
					t.Errorf("ConfirmMessages = %q, want one", prompter.ConfirmMessages)
				}
			})
		})
	}
}

// The context ends inside a call that then returns what its form would: the
// start must leave with the context's error, never nil nor the form's.
func TestRunIssueStart_EditName_DoneContext_Forms(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		script func(cancel context.CancelFunc) *scriptedStartPrompter
	}{
		{"the conflict check stops", func(cancel context.CancelFunc) *scriptedStartPrompter {
			return &scriptedStartPrompter{
				OnConflict: func(*git.Client, *branch.Branch) (*branch.Branch, error) {
					cancel()

					return nil, nil //nolint:nilnil // "stop here", as the interface says
				},
			}
		}},
		{"the conflict check is aborted", func(cancel context.CancelFunc) *scriptedStartPrompter {
			return &scriptedStartPrompter{
				OnConflict: func(*git.Client, *branch.Branch) (*branch.Branch, error) {
					cancel()

					return nil, huh.ErrUserAborted
				},
			}
		}},
		{"the question is aborted", func(cancel context.CancelFunc) *scriptedStartPrompter {
			return &scriptedStartPrompter{OnConfirm: cancel, ConfirmErr: huh.ErrUserAborted}
		}},
		{"the input answers", func(cancel context.CancelFunc) *scriptedStartPrompter {
			return &scriptedStartPrompter{
				Confirms: []issueflow.ConfirmAnswer{issueflow.ConfirmEdit, issueflow.ConfirmYes},
				OnSlug:   cancel,
				Slugs:    []slugAnswer{{Raw: "other"}},
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rig := newStartRig(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			prompter := tc.script(cancel)
			prompter.IssueFromUser = editIssue("ABC-22")

			err := issueflow.RunIssueStart(ctx, rig.noTrackerDeps(issuepkg.IssueStartFlags{}), prompter)

			t.Run("the error is the context's, not the form's", func(t *testing.T) {
				if !errors.Is(err, context.Canceled) || errors.Is(err, huh.ErrUserAborted) {
					t.Errorf("RunIssueStart: %v, want context.Canceled and no abort", err)
				}
			})

			t.Run("nothing is created", func(t *testing.T) {
				assertOnlyMain(t, rig)
			})
		})
	}
}
