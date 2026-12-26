# Edit the proposed branch name at start — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On the question that creates a branch or a worktree, `e` opens an input holding the slug; the branch is created under the edited name, Enter alone still creates as today.

**Architecture:** `createFlow` (`cmd/issueflow/start.go`) owns one loop: conflict check → question → on edit, input, rebuild, back to the conflict check. The prompter gets both halves (a three-valued confirm, a slug input) so the E2E tests script the loop without a terminal. The terminal part is a small bubbletea wrapper around huh's confirm that catches `e`, as `tui.FormRunner` catches ctrl+g.

**Tech Stack:** Go (through `mise exec -- go …`), huh v1.0.0, bubbletea v1.3.6, the standard `testing` package as the neighbouring tests use it.

**Spec:** `docs/superpowers/specs/2026-12-26-edit-branch-name-design.md` — read it with this plan.

## Global Constraints

- Only the slug is editable; the ID, the type and `--variant` are fixed. No `--slug` flag. The issue's title is never changed.
- A start that keeps the proposed name costs no extra keystroke: Enter on the question creates.
- Every name built must read back with `branch.Parse`.
- The input is slugged with `branch.Slug`; an input that slugs to nothing is refused and never becomes `branch.FallbackSlug`; more than 50 characters (`branch.MaxSlugLen`) are cut without a word.
- The default answers do not change: Yes for a branch, No for a worktree.
- `issueflow.TrackPlain` and the "already exists" picker get no edit.
- `Op.Title` stays `picked.Subject`; only `Op.Branch` holds the edited name.
- Flow packages import neither Cobra nor a command package (`TestImportRules`); `tui` does not import `cmd/issueflow`.
- Tests: every distinct check in a named `t.Run`; real on-disk repos; no hand check list.
- Project rules: run the GitNexus `impact` (upstream) on each symbol before editing it (`createFlow`, `StartPrompter`, `branchCreator`, `worktreeCreator`, `rebuildVariantBranch`, `HuhStartPrompter`) and report HIGH/CRITICAL; load the `cc-skills-golang` skills named in the user's `CLAUDE.md` before writing Go.
- **Never run `git commit`, `git push`, `git reset` or `git clean`.** There is no commit step in this plan: every change stays in the working tree for the human.

## Review Focus

Inputs the spec implies and that are most likely to bite; each has its test in the task named.

1. **The prompter hands back an input that slugs to nothing** (`!!!`, `日本語`; the form refuses it, a scripted or future prompter may not): the start fails with an error, nothing is created, no branch named `…@issue`. → Task 4, `TestRunIssueStart_EditName_SlugsToNothing`; Task 2 for the form.
2. **The context ends while the loop runs** (ctrl+c caught by `tui.InterruptContext`, a timeout): the loop must end with the context's error, not ask again for ever, and create nothing even when the question answered yes. → Task 4, `TestRunIssueStart_EditName_DoneContext`.
3. **The edited name exists and the user picks "checkout" or "abort" in the conflict picker**: the start stops with no error, no branch, no record, no second question. → Task 4, `TestRunIssueStart_EditName_ConflictStops`.
4. **An input longer than 50 characters, or holding `@`, `/`, capitals, spaces**: the name is cut and cleaned, the question shows the result, `Parse` reads it. → Task 1 (`TestWithSlug`), Task 4 (`_CutAt50`).
5. **`e` pressed, then the question drawn again under the leftovers of the first one**: the wrapper's view is empty once it quits on `e`, as it is once the form is done. → Task 2, `TestEditConfirm`.

---

## File map

| File | Change |
| --- | --- |
| `branch/branch.go`, `branch/branch_test.go` | `Branch.WithSlug` |
| `tui/edit_confirm.go`, `tui/edit_confirm_test.go` (new) | the confirm that catches `e` |
| `tui/branch.go`, `tui/branch_test.go` | `BranchSlugInput` |
| `cmd/issueflow/start_prompter.go` | `ConfirmAnswer`, the interface, the huh implementation |
| `cmd/issueflow/start.go` | the creators split, the loop of `createFlow` |
| `cmd/issueflow/conflict.go`, `conflict_test.go` | `rebuildVariantBranch` reads the branch |
| `cmd/issue/start_prompter_test.go` | the scripted prompter: queues, records, callback |
| `cmd/issue/start_edit_e2e_test.go` (new) | the E2E tests of the edit |
| `cmd/branch/track_e2e_test.go`, `cmd/branch/new_flags_e2e_test.go` | the new signatures |
| `CLAUDE.md`, `website/docs/workflows/start-an-issue.md` | the documentation |

---

### Task 1: `branch.WithSlug`

**Files:**
- Modify: `branch/branch.go`
- Test: `branch/branch_test.go`

**Interfaces:**
- Produces: `func (b Branch) WithSlug(raw, variant string) (*Branch, error)` — `b`'s issue ID and type, `Slug(raw)` as the title, `variant` slugged as `New` slugs it (`""` → 3-part name). Errors: `Slug(raw) == ""`; a non-empty `variant` that slugs to nothing.

- [ ] **Step 1: Write the failing test** `TestWithSlug` in `branch/branch_test.go`, on `b, _ := New("123", "feat", "Add the export", "")`, one `t.Run` per row:

| raw | variant | want `Name()` / error |
| --- | --- | --- |
| `"Export Invoices"` | `""` | `123@feat@export-invoices` |
| `"  a@b / C  "` | `""` | `123@feat@ab-c` |
| `"short"` | `"Spike One"` | `123@feat@short@spike-one` |
| 60 × `"a"` | `""` | slug of 50 × `"a"` |
| `"!!!"` | `""` | error |
| `""` | `""` | error |
| `"ok"` | `"!!!"` | error |

  Plus: `"the result reads back with Parse"` (for each valid row, `Parse(got.Name())` gives the same `IssueID()`, `Type()`, `Title()`, `Variant()`); `"a variant of the receiver is replaced, not kept"` (receiver built with variant `two`, `WithSlug("x", "")` → `123@feat@x`); `"an error never yields the fallback slug"` (the returned branch is nil).

- [ ] **Step 2: Run** `mise exec -- go test ./branch/... -run "TestWithSlug" -v` — FAIL, `WithSlug` undefined.
- [ ] **Step 3: Implement `WithSlug`** next to `New` in `branch/branch.go`. The error for an empty slug reads `branch name %q produces an empty slug`.
- [ ] **Step 4: Run** `mise exec -- go test ./branch/... -v` — PASS.

---

### Task 2: the tui forms

**Files:**
- Create: `tui/edit_confirm.go`, `tui/edit_confirm_test.go`
- Modify: `tui/branch.go` (next to `VariantLabelInput`), `tui/branch_test.go`

**Interfaces:**
- Consumes: `branch.Slug`, `tui.Form`, `clampHeight`, `HintStyle`.
- Produces:
  - `func BranchSlugInput(prefix, variant string, slug *string) *huh.Group`
  - `func EditConfirmBranch(ctx context.Context, title string) (confirmed, edit bool, err error)` — default answer Yes.
  - `func EditConfirmWorktree(ctx context.Context, title string) (confirmed, edit bool, err error)` — default answer No.
  - unexported, for the tests: `type editConfirm struct` (a `tea.Model`, fields `form *huh.Form`, `yes bool`, `edit bool`), `newEditConfirm(title string, yes bool) *editConfirm`, `branchConfirm(title string) *editConfirm`, `worktreeConfirm(title string) *editConfirm`, `const editHint = "e edit the name"`, `func editConfirmResult(ctx context.Context, m *editConfirm, runErr error) (confirmed, edit bool, err error)` (pure: what the runner returns), `func confirmFormHeight(height int) int` (`max(1, height-1)`).

Decisions the signatures do not carry:

- `BranchSlugInput`: one `huh.NewInput()`; `Prompt(prefix)` exactly as given (the caller passes `123@feat@`, no space is added); `Value(slug)` (the caller prefills `*slug`; huh then puts the cursor at the end); title `Branch name` when `variant == ""`, else `Branch name (@<variant> is kept)`; `Validate` refuses `branch.Slug(s) == ""` with `name is empty after slugging — use letters, digits, or hyphens`.
- `newEditConfirm` builds `Form(huh.NewGroup(huh.NewConfirm().Title(title).Value(&m.yes)))` (`tui.Form`: Esc aborts) and sets `SubmitCmd` and `CancelCmd` to `tea.Quit`, as `RunForm` does. It is not `IssueConfirm`: that one also serves `ConfirmStart` and "Abandon …?".
- `Update`: a `tea.KeyMsg` whose `String()` is `"e"` sets `edit` and returns `tea.Quit` without reaching the form; a `tea.WindowSizeMsg` reaches the form with `Height` set to `confirmFormHeight(ws.Height)` (the hint line; `clampHeight` has already taken `formMargin`); anything else goes to the form.
- `View`: `""` when the form's view is `""` or when `edit` is set (my call: the question must not stay drawn above the input); otherwise the form's view, a newline, `HintStyle.Render(editHint)`.
- The two exported functions share one unexported runner: `tea.NewProgram(m, tea.WithOutput(os.Stderr), tea.WithContext(ctx), tea.WithFilter(clampHeight)).Run()`, then `return editConfirmResult(ctx, m, err)`. `editConfirmResult` applies this order, the first that holds wins (`m.yes` starts true for a branch: an error must never fall through to it):
  1. `ctx.Err() != nil` → `fmt.Errorf("confirm: %w", ctx.Err())`, whatever `runErr` and the model say;
  2. `errors.Is(runErr, tea.ErrInterrupted)` → `huh.ErrUserAborted`;
  3. `runErr != nil` → `fmt.Errorf("confirm: %w", runErr)` (no terminal to open, as `RunForm` does);
  4. `m.form.State == huh.StateAborted` → `huh.ErrUserAborted`;
  5. `m.edit` → `(false, true, nil)`;
  6. else `(m.yes, false, nil)`.

  Every error row returns `(false, false, err)`.

- [ ] **Step 1: Write the failing tests.**

  `tui/edit_confirm_test.go`, `TestEditConfirm`, driving `Init` then `Update` by hand as `tui/runner_test.go` does:
  - `"e reports edit with the focus on Yes"`: `branchConfirm("q")`, key `e` → `edit` true, the command is `tea.Quit`.
  - `"e reports edit with the focus on No"`: `branchConfirm("q")`, key right (focus moves to No), key `e` → `edit` true.
  - `"the default is Yes for a branch"`: `branchConfirm("q")`, Enter → `yes` true, `edit` false.
  - `"the default is No for a worktree"`: `worktreeConfirm("q")`, Enter → `yes` false, `edit` false.
  - `"Esc aborts the form"`: key Esc → `form.State == huh.StateAborted` (what the runner turns into `huh.ErrUserAborted`).
  - `"the hint is under the question"`: the view of a fresh model ends with a line holding `e edit the name`.
  - `"the view is empty once the form is done"`: after Enter, and after Esc, `View() == ""`.
  - `"the view is empty once e is pressed"`: after `e`, `View() == ""`.
  - `"the hint line is counted in the form's height"`: huh only fits a form that needs more than the height it is told, so the title is 20 lines (`strings.Repeat("line\n", 19) + "line"`). `twin(h)` is the view of `newEditConfirm(title, true).form` after `Init` and `tea.WindowSizeMsg{Width: 80, Height: h}` sent to the form itself. First the precondition, with `t.Fatal`: `twin(12) != twin(11)` (measured on huh v1.0.0: 13 and 12 lines). Then, after `m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})`, `m.form.View() == twin(11)`.

  `TestConfirmFormHeight`, a table with one `t.Run` per row: `12 → 11`, `2 → 1`, `1 → 1`, `0 → 1`. The floor is tested here and not on a view: huh draws the same three lines for heights 0, 1 and 2 (see the Decision Log).

  `TestEditConfirmResult`, one `t.Run` per row, on a model built with `branchConfirm("q")` (so `m.yes` is true in every row but the last) and a state set by hand or by a key:

  | Row | ctx | `runErr` | model | want |
  | --- | --- | --- | --- | --- |
  | `"a done context wins over an interrupt"` | cancelled | `tea.ErrInterrupted` | fresh | `errors.Is(err, context.Canceled)`, not `huh.ErrUserAborted`; `confirmed` false |
  | `"a done context wins over an aborted form"` | cancelled | nil | after Esc | `errors.Is(err, context.Canceled)`; `confirmed` false |
  | `"an interrupt is an abort"` | live | `tea.ErrInterrupted` | fresh | `err == huh.ErrUserAborted` |
  | `"a failed program is an error, never a yes"` | live | `errors.New("no tty")` | fresh | `err` wraps it; `confirmed` false, `edit` false |
  | `"Esc on the question is huh.ErrUserAborted"` | live | nil | after Esc | `err == huh.ErrUserAborted` |
  | `"e is edit"` | live | nil | after `e` | `(false, true, nil)` |
  | `"Enter on Yes is yes"` | live | nil | after Enter | `(true, false, nil)` |
  | `"Enter on No is no"` | live | nil | `worktreeConfirm("q")` after Enter | `(false, false, nil)` |

  `tui/branch_test.go`, `TestBranchSlugInput`, on `Form(BranchSlugInput(...))` driven by `Update`:
  - `"the title names a kept variant"`: view holds `Branch name (@spike-one is kept)` for variant `spike-one`, and `Branch name` without `(` for `""`.
  - `"the prompt is the prefix with no space"`: the view holds `123@feat@old-slug` for prefix `123@feat@` and `*slug == "old-slug"`.
  - `"the cursor is at the end of the prefilled slug"`: typing `x` then Enter leaves `*slug == "old-slugx"`.
  - `"an input that slugs to nothing is refused"`: `*slug = "!!!"`, Enter → the form is not completed and the view holds `empty after slugging`.

- [ ] **Step 2: Run** `mise exec -- go test ./tui/... -run "TestEditConfirm|TestConfirmFormHeight|TestBranchSlugInput" -v` — FAIL, undefined symbols.
- [ ] **Step 3: Implement** `tui/edit_confirm.go` and `BranchSlugInput`.
- [ ] **Step 4: Run** `mise exec -- go test -race ./tui/... -v` — PASS.

---

### Task 3: the prompter's new shape, behaviour unchanged

A mechanical step: after it everything compiles, the existing suites are green and no start can be edited yet.

**Files:**
- Modify: `cmd/issueflow/start_prompter.go`, `cmd/issueflow/start.go`, `cmd/issueflow/conflict.go`
- Modify: `cmd/issue/start_prompter_test.go`, `cmd/branch/track_e2e_test.go`, `cmd/branch/new_flags_e2e_test.go`
- Test: `cmd/issueflow/conflict_test.go`

**Interfaces:**
- Consumes: Task 1 `Branch.WithSlug`; Task 2 `tui.EditConfirmBranch`, `tui.EditConfirmWorktree`, `tui.BranchSlugInput`.
- Produces (in `cmd/issueflow`):

```go
// ConfirmAnswer is what the question that creates a branch or a worktree
// returns. The zero value is ConfirmNo.
type ConfirmAnswer int

const (
	ConfirmNo ConfirmAnswer = iota
	ConfirmYes
	ConfirmEdit
)

// in StartPrompter
ConfirmCreateBranch(ctx context.Context, message string) (ConfirmAnswer, error)
ConfirmCreateWorktree(ctx context.Context, message string) (ConfirmAnswer, error)
// EditBranchSlug asks the slug of the branch. prefix is "<id>@<type>@", slug
// the current one, variant the slugged variant that is kept ("" for none).
// ok is false when the input was left (Esc, ctrl+c): raw is then ignored.
EditBranchSlug(ctx context.Context, prefix, slug, variant string) (raw string, ok bool, err error)
ResolveBranchConflict(ctx context.Context, client *git.Client, b *branch.Branch) (*branch.Branch, error)

func rebuildVariantBranch(b *branch.Branch, label string) (*branch.Branch, error) // b.WithSlug(b.Title(), label), "" still refused

// createFlowCreator: the question and the creation, apart.
type createFlowCreator struct {
	kind   string // "branch" / "worktree", for the record-failure warning
	ask    func(ctx context.Context, prompter StartPrompter, branchName, base string) (ConfirmAnswer, error)
	create func(ctx context.Context, branchName, base string) error
}

func branchCreator(deps StartDeps) (createFlowCreator, error)
func worktreeCreator(deps StartDeps) (createFlowCreator, error) // RepoName() is read here, once
```

- In `cmd/issue/start_prompter_test.go`, `scriptedStartPrompter` gains (the existing fields stay, the 45 uses of `ConfirmBranch` / `ConfirmWorktree` are not touched):

```go
Confirms        []issueflow.ConfirmAnswer // consumed first by both confirms; empty → the bool fields
ConfirmMessages []string                  // every message a confirm was given
OnConfirm       func()                    // called by each confirm before it answers (cancels a context)
ConfirmErr      error                     // returned by both confirms when set, after OnConfirm
OnSlug          func()                    // called by EditBranchSlug before it answers (cancels a context)
Slugs           []slugAnswer              // the answers of EditBranchSlug, in order
SlugOffers      []slugOffer               // what EditBranchSlug was opened with
OnConflict      func(*git.Client, *branch.Branch) (*branch.Branch, error) // wins over the Conflict* fields
ConflictSeen    []string                  // the name of every branch ResolveBranchConflict was given

type slugAnswer struct { Raw string; Left bool }
type slugOffer  struct { Prefix, Slug, Variant string }
```

  `EditBranchSlug` with an empty `Slugs` returns an error (`unexpected EditBranchSlug`): a test that forgot to script it fails, it does not loop.

- [ ] **Step 1: Rewrite the tests of `rebuildVariantBranch`** in `cmd/issueflow/conflict_test.go` for the new signature, as one `TestRebuildVariantBranch` with subtests: the three existing cases on `branch.New("ABC-42", "feat", "Add OAuth Login", "")`, plus `"the variant is built on an edited slug"`: `b.WithSlug("login", "")` then `rebuildVariantBranch(edited, "spike")` → `ABC-42@feat@login@spike`, and `"a variant of the branch is replaced"` (`…@login@two` + `spike` → `…@login@spike`).
- [ ] **Step 2: Run** `mise exec -- go test ./cmd/issueflow/... -run "TestRebuildVariantBranch" -v` — FAIL, does not compile.
- [ ] **Step 3: Change `cmd/issueflow`.**
  - The interface and `ConfirmAnswer` as above; `ResolveBranchConflict` of `HuhStartPrompter` calls `rebuildVariantBranch(b, label)`.
  - `HuhStartPrompter.ConfirmCreateBranch` / `ConfirmCreateWorktree` call `tui.EditConfirmBranch` / `tui.EditConfirmWorktree` and map `(confirmed, edit)` to the answer; errors wrapped as today (`confirm branch: %w`, `confirm worktree: %w`).
  - `HuhStartPrompter.EditBranchSlug` runs `tui.Form(tui.BranchSlugInput(prefix, variant, &slug)).RunWithContext(ctx)` with `slug` prefilled; `huh.ErrUserAborted` → `("", false, nil)`; any other error wrapped `branch name input: %w`.
  - `branchCreator` / `worktreeCreator` become the constructors above. The messages and the lines printed after a creation do not change. The worktree's `ask` and `create` compute the path from the branch name they are given, with the one `worktreePath` call shape, so the path follows an edited name.
  - `createFlow` takes `newCreator func(StartDeps) (createFlowCreator, error)`, calls it once after `prepareBranch`, then: conflict check, `ask`, `ConfirmYes` → `create` and the rest of the function as it is; any other answer → `Aborted.` on `IO().Out` and `nil` (printed by `createFlow` now, no longer by the creators). `ConfirmEdit` is handled in Task 4.
  - `StartIssue` passes `branchCreator` or `worktreeCreator`.
- [ ] **Step 4: Update the three test doubles** to the new signatures; `scriptedTrackPrompter` gets an `EditBranchSlug` returning `("", false, nil)` and its confirms return `issueflow.ConfirmNo`; `scriptedStartPrompter` gets the fields above (its confirms record the message, call `OnConfirm`, pop `Confirms`, else answer from the bool; its `ResolveBranchConflict` records the name, then `OnConflict` when set, else the existing order).
- [ ] **Step 5: Run** `mise exec -- go test ./cmd/... ./branch/... ./tui/...` — PASS, with no test changed beyond the doubles and `conflict_test.go`. `mise exec -- go test ./cmd/ -run "^TestImport" -v` — PASS.

---

### Task 4: the loop of `createFlow`

**Files:**
- Modify: `cmd/issueflow/start.go`
- Create: `cmd/issue/start_edit_e2e_test.go`

**Interfaces:**
- Consumes: Task 1 `WithSlug`; Task 3 `ConfirmAnswer`, `EditBranchSlug`, `createFlowCreator`, the scripted prompter's queues.
- Produces: `func editBranch(ctx context.Context, deps StartDeps, prompter StartPrompter, b *branch.Branch) (edited *branch.Branch, changed bool, err error)` in `cmd/issueflow/start.go`.

The loop, which the tests alone do not determine:

```go
done := func() error { // the context's error, before anything a form returned is read
	if err := ctx.Err(); err != nil { return fmt.Errorf("start: %w", err) }
	return nil
}
resolve := true
for {
	if err := done(); err != nil { return err }
	if resolve {
		b, err = prompter.ResolveBranchConflict(ctx, client, b)
		if err := done(); err != nil { return err } // before err and before b == nil
		// err → return it; b == nil → return nil
	}
	answer, err := creator.ask(ctx, prompter, b.Name(), base)
	if err := done(); err != nil { return err }     // before err, whatever answer says
	// err → return it
	// ConfirmNo → "Aborted.", return nil; ConfirmYes → leave the loop
	b, resolve, err = editBranch(ctx, deps, prompter, b)
	if err := done(); err != nil { return err }     // before err
	// err → return it
}
```

The rule: after each call that may open a form, `ctx.Err()` is read before the call's own results. A done context leaves `createFlow` with an error `errors.Is` reads as the context's, never with `nil`, `huh.ErrUserAborted` or the form's error.

`editBranch` opens `prompter.EditBranchSlug(ctx, b.IssueID()+"@"+b.Type()+"@", b.Title(), branch.Slug(deps.Flags.Variant))`. Input left, or `branch.Slug(raw) == b.Title()` → `(b, false, nil)`: the branch as it is, its conflict variant included. Otherwise `b.WithSlug(raw, deps.Flags.Variant)` → `(nb, true, nil)`; its error is returned wrapped `edit branch name: %w`.

- [ ] **Step 1: Write the failing E2E tests** in `cmd/issue/start_edit_e2e_test.go`, on `newStartRig`, through `issueflow.RunIssueStart(t.Context(), rig.noTrackerDeps(flags), prompter)` with `IssueFromUser` set, in the style of `TestRunIssueStart_VariantOnCollision` (setup and the call once, each assertion in a `t.Run`). `conflictVariant(label)` is a local helper giving an `OnConflict` that returns `b.WithSlug(b.Title(), label)` when `client.BranchExists(b.Name())` and `b` otherwise. `subject` is `"Add the export of invoices to the accounting software"`, `proposed` is `"<id>@feat@" + branch.Slug(subject)`.

  | Test | Script | Assertions |
  | --- | --- | --- |
  | `TestRunIssueStart_EditName_ThenYes` | `Confirms: Edit, Yes`; `Slugs: {Raw: "Export Invoices"}` | `ABC-10@feat@export-invoices` exists, `proposed` does not; `SlugOffers[0] == {"ABC-10@feat@", branch.Slug(subject), ""}`; `ConfirmMessages[0]` names `proposed`, `[1]` is `Create branch "ABC-10@feat@export-invoices" based on "main"?`; the record read as `TestRunIssueStart_WritesBranchRef` reads it has the edited name as branch and `subject` as title |
  | `…_ThenNo` | `Confirms: Edit, No`; one slug | neither name exists; stdout holds `Aborted.`; no branch chain for the issue |
  | `…_Worktree` | `UseWorktree: true`; `Confirms: Edit, Yes`; `Slugs: {Raw: "export"}` | `.worktrees/ABC-12@feat@export` exists, `.worktrees/<proposed>` does not; `ConfirmMessages[1]` holds the new path |
  | `…_ToExistingName` | `ABC-13@feat@taken` created first; `OnConflict: conflictVariant("two")`; `Confirms: Edit, Yes`; `Slugs: {Raw: "taken"}` | `ConflictSeen == [proposed, "ABC-13@feat@taken"]`; `ABC-13@feat@taken@two` exists |
  | `…_KeepsFlagVariant` | `Flags.Variant: "Spike One"`; `Confirms: Edit, Yes`; `Slugs: {Raw: "short"}` | `ABC-14@feat@short@spike-one` exists; `SlugOffers[0].Variant == "spike-one"` |
  | `…_DropsConflictVariant` (two rows: flag `""`, flag `spike`) | the proposed name (with `@spike` in the second row) created first; `OnConflict: conflictVariant("two")`; `Confirms: Edit, Yes`; `Slugs: {Raw: "other"}` | `ConfirmMessages[0]` names `…@two`; `SlugOffers[0].Variant` is `""`, resp. `"spike"` (the flag's variant, never the `two` of the current branch); created: `ABC-15@feat@other`, resp. `ABC-15@feat@other@spike`; no branch ending in `@two` |
  | `…_Unchanged` (three rows: `{Left: true}`, `{Raw: strings.ToUpper(slug) + " "}`, `{Raw: slug}`) | `proposed` created first; `OnConflict: conflictVariant("two")`; `Confirms: Edit, Yes` | `len(ConflictSeen) == 1`; `ConfirmMessages[0] == ConfirmMessages[1]`; `proposed + "@two"` exists |
  | `…_TwoEdits` | `Confirms: Edit, Edit, Yes`; `Slugs: {Raw: "first"}, {Raw: "second"}` | `SlugOffers[1].Slug == "first"`; `ABC-17@feat@second` exists, `…@first` does not |
  | `…_CutAt50` | `Confirms: Edit, Yes`; `Slugs: {Raw: 60 × "a"}` | the branch is `ABC-18@feat@` + 50 × `a`; `ConfirmMessages[1]` names it; `branch.Parse` reads it |
  | `…_SlugsToNothing` | `Confirms: Edit, Yes`; `Slugs: {Raw: "!!!"}` | `RunIssueStart` returns an error; only `main` exists (no `…@issue`); one confirm was asked |
  | `…_ConflictStops` | `Confirms: Edit, Yes`; `Slugs: {Raw: "taken"}`; `OnConflict` returns `(nil, nil)` for `ABC-20@feat@taken`, `b` otherwise | no error; one confirm asked; only `main` exists; no branch chain |
  | `…_DoneContext` (two rows: answer `Edit` with `Slugs: {Left: true}` × 3, answer `Yes`) | the test's own `context.WithCancel`; `OnConfirm` cancels it | `errors.Is(err, context.Canceled)`; only `main` exists; one confirm asked |
  | `…_DoneContext_Forms` (four rows, the context cancelled inside the call, which then returns what a form would) | the test's own `context.WithCancel`. `OnConflict` cancels and returns `(nil, nil)`; `OnConflict` cancels and returns `(nil, huh.ErrUserAborted)`; `OnConfirm` cancels and the confirm returns `huh.ErrUserAborted` (`ConfirmErr`); `Confirms: Edit` and `OnSlug` cancels, `Slugs: {Raw: "other"}` | in each row `errors.Is(err, context.Canceled)` and `!errors.Is(err, huh.ErrUserAborted)`: never `nil`, never the form's error; only `main` exists |

- [ ] **Step 2: Run** `mise exec -- go test ./cmd/issue/... -run "^TestRunIssueStart_EditName_" -v` — FAIL: after Task 3 an edit answer aborts, so the edited branches are missing.
- [ ] **Step 3: Implement** the loop and `editBranch` in `cmd/issueflow/start.go`.
- [ ] **Step 4: Run** `mise exec -- go test ./cmd/issue/... -run "^TestRunIssueStart_|^TestStartRow_|^TestStartID_|^TestStartCmd_|^TestRunNew_ProposeStart|^TestMirror_NewStart" -v` — PASS: the four entries of the spec (`branch new`, `issue start <id>`, `s` in `issue list`, the start `issue new` proposes) all end in `createFlow`, and their suites are green on the new prompter.

---

### Task 5: documentation and the whole suite

**Files:**
- Modify: `CLAUDE.md` (section "Testing the start flow"), `website/docs/workflows/start-an-issue.md`

- [ ] **Step 1: `CLAUDE.md`.** In "Testing the start flow", add one paragraph: the confirm answers `issueflow.ConfirmAnswer`; `e` opens `StartPrompter.EditBranchSlug`; `createFlow` owns the loop and `editBranch` the rule (unchanged or left → same branch, no second conflict check; changed → `Branch.WithSlug` with the flag's variant, back to `ResolveBranchConflict`); the terminal part is `tui.EditConfirmBranch` / `EditConfirmWorktree` (`tui/edit_confirm.go`); the scripted prompter's `Confirms`, `Slugs`, `OnConflict`. Add `^TestRunIssueStart_EditName_` and `mise exec -- go test ./tui/... -run "TestEditConfirm|TestConfirmFormHeight|TestBranchSlugInput" -v` to the commands; one sentence on `editConfirmResult` (a done context first, a failed program is an error and never the default yes).
- [ ] **Step 2: `website/docs/workflows/start-an-issue.md`.** Where the confirm is described, add the `e edit the name` hint and what the input does: only the slug, `--variant` kept, a variant picked for a name that existed dropped by an edit.
- [ ] **Step 3: Run** `mise exec -- go test -race ./...` — PASS. `mise exec -- golangci-lint run ./...` — no new finding (`depguard` included).
- [ ] **Step 4: Run** the GitNexus `detect_changes` (`scope: all`) and report what it lists against the file map above; a `partial` or `truncated` result is run again.
- [ ] **Step 5: Leave everything in the working tree.** No commit.

---

## Spec coverage

| Spec | Where |
| --- | --- |
| `e` on the confirm, Enter still creates, either focus | Task 2 `TestEditConfirm`; Task 3 step 5 (existing suites untouched) |
| Only the slug; ID, type, `--variant` fixed and shown; prompt with no space; slugged variant in the title | Task 2 `TestBranchSlugInput`; Task 4 `_KeepsFlagVariant` |
| Every start; branch and worktree | Task 4 step 4, `_Worktree` |
| Slugging, refusal of an empty slug, cut at 50 | Task 1, Task 2, Task 4 `_CutAt50`, `_SlugsToNothing` |
| Prefill from the current branch | Task 4 `_ThenYes`, `_TwoEdits` |
| Left or unchanged: branch intact, no second conflict check | Task 4 `_Unchanged` |
| Changed: flag's variant, conflict variant dropped, conflict check again, path rebuilt | Task 4 `_DropsConflictVariant`, `_ToExistingName`, `_Worktree` |
| The loop ends on a done context, whatever the forms returned | Task 4 `_DoneContext`, `_DoneContext_Forms`; Task 2 `TestEditConfirmResult` |
| A variant picked after an edit is built on the edited slug | Task 3 `TestRebuildVariantBranch`; Task 4 `_ToExistingName` |
| The record keeps the issue's title | Task 4 `_ThenYes` |
| Defaults: Yes for a branch, No for a worktree | Task 2 `TestEditConfirm` |
| tui wrapper: own constructor, `WithContext`, `clampHeight`, hint counted, empty view once done; Esc still `huh.ErrUserAborted` | Task 2 `TestEditConfirm`, `TestConfirmFormHeight`, `TestEditConfirmResult` |
| `ResolveBranchConflict` loses `picked`; test doubles follow | Task 3 |
| Non-goals (`TrackPlain`, the conflict picker, flags) | untouched: no task edits `track.go`, `BranchConflictPicker` or a flag |

## Decision Log

Round 1 of the Critic's review (`.peerloop/reviews/plan-round-1.md`): the four findings are taken. Two details of finding 2 are not, on a measurement.

- **No `m.form.View() != twin(0)` assertion for the height floor.** The review says huh reads a height of 0 as "unbounded". Measured on huh v1.0.0 with `Form(huh.NewGroup(huh.NewConfirm()…))`, 1-line and 20-line titles: heights 0, 1 and 2 all give the same 3-line view (and 12 gives 5, resp. 13). `twin(1) == twin(0)`, so that assertion can never pass and no view tells a floor of 1 from a floor of 0. The floor is a pure function, `confirmFormHeight`, with its own table test.
- **No `ws.Height > 0` guard in `Update`.** For the same reason a zero height clamped to 1 draws what a zero height draws: the guard would change nothing, and `clampHeight` never produces 0 while the terminal is split.
