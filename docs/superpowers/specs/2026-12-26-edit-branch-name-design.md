# Edit the proposed branch name at start

## Intent

When a branch is started, git-zf computes its name, `<id>@<type>@<slug>`, from
the issue's title and only asks yes or no. A title written for the tracker
often makes a poor branch name: too long, cut mid-word at 50 characters, or
worded for another reader. The user wants to change the name before the
branch exists, without leaving the flow.

## Goals

- On the question that creates the branch or the worktree, `e` opens an input
  holding the slug; Enter still creates, as today.
- Only the slug is editable. The ID, the type and a `--variant` are shown,
  fixed.
- Every start is covered: `branch new`, `issue start <id>`, `s` in `issue
  list`, the start proposed by `issue new`; plain branch and worktree.

## Non-goals

- Editing the ID, the type, the variant, or the whole name.
- A `--slug` flag. `--variant` stays the only naming flag.
- Changing the issue's title.
- `branch track` / `review track` (`issueflow.TrackPlain`): it renames an
  existing branch with no confirm; it gets no edit.
- An "edit the name" entry in the "already exists" picker. When the proposed
  name collides, that picker comes first, as today; the name is editable once
  a variant is picked (and the edit then drops that variant). Accepted limit.

## Anti-goals

- A start that costs one more keystroke when the proposed name is kept.
- A name that `branch.Parse` no longer reads.

## What the user sees

    Create branch "123@feat@add-the-export-of-invoices-to-the-accounting-sof"
    based on "master"?
        Yes     No
    e edit the name

`e` works whichever of Yes and No has the focus. It opens the input with the
current slug already in it, cursor at the end:

    Branch name
    123@feat@add-the-export-of-invoices-to-the-accounting-sof█

The prompt is `123@feat@` with no space after it: a space would read as part
of the name. With `--variant spike` the title says what follows the slug:

    Branch name (@spike is kept)

The variant shown is the slugged one, as the branch will hold it: `--variant
"Spike One"` reads `(@spike-one is kept)`.

The user edits in place. Enter returns to the question, now naming the new
branch.

## Rules

- **Slugging.** The input is slugged with `branch.Slug`. An input that slugs
  to nothing is refused inline, as `VariantLabelInput` does; it never becomes
  `FallbackSlug`. More than 50 characters are cut without a word: the
  question that follows shows the result.
- **Prefill.** The input holds the slug of the current branch (`b.Title()`),
  so a second edit starts from the first, not from the issue's title.
- **Leaving the input without a change.** Esc, ctrl+c (`tui.Form` does not
  tell them apart, here as everywhere else) and Enter on an unchanged slug
  (`branch.Slug(raw) == b.Title()`: a capital or a trailing space is no
  change) all return to the question with the branch untouched: a variant the conflict
  picker added stays, and `ResolveBranchConflict` is not run again. ctrl+c on
  the question still aborts the start. (my call)
- **A changed slug.** The branch is rebuilt with the new slug and the variant
  of the flag (`deps.Flags.Variant`), not the variant of the current branch:
  a variant the conflict picker added for the previous name is dropped. The
  flow then runs again from `ResolveBranchConflict`, then the question. The
  worktree path in the question is rebuilt from the new name. (my call)
- **The loop ends on a done context.** `ctx.Err() != nil` leaves `createFlow`
  with the error, whatever the forms returned.
- **A variant picked after an edit** is built on the edited slug:
  `rebuildVariantBranch` takes the current `*branch.Branch`, not the issue's
  subject.
- **The record keeps the issue's real title** (`Op.Title = picked.Subject`);
  only `Op.Branch` holds the edited name.
- **The default answers do not change**: Yes for a branch, No for a worktree.

## Approaches

1. **A step of its own before the confirm**: an input always opened,
   prefilled. Simple, but one more Enter on every start.
2. **`e` on the existing confirm** (picked): nothing changes for whoever
   keeps the name. Costs a loop in `createFlow` back through the conflict
   check.
3. **A slug field in the form that asks the type**: misses repo issues that
   already have a type (they open no form), and duplicates the subject field
   of `branch new`.

The user picked the step of option 1 with "enter to keep, e to edit"; put on
the existing confirm, that is option 2 with no extra step.

## How it is built

- **`branch`.** A constructor for "this branch with another slug and this
  variant", both given explicitly (for instance `b.WithSlug(raw, variant)`).
  It returns an error when `Slug(raw)` is empty.
- **`StartPrompter`** (`cmd/issueflow/start_prompter.go`) gets both halves, so
  that `createFlow` owns the loop and the tests need no terminal:
  - `ConfirmCreateBranch` and `ConfirmCreateWorktree` return an answer of
    three values (yes, no, edit) instead of a bool;
  - a new method asks the slug (prefix, current slug, kept variant → raw
    input, and whether it was left).
  - `ResolveBranchConflict` loses its `picked` parameter, unused once
    `rebuildVariantBranch` reads the branch.
- **`createFlow`** loops: conflict check → question → on edit, input, rebuild,
  back to the conflict check (or straight back to the question when nothing
  changed). Splitting the question from the creation in `branchCreator` /
  `worktreeCreator` keeps the loop in one place and `RepoName()` out of it.
- **`tui`.** huh's confirm has no key of its own for `e`: a small bubbletea
  wrapper around the form, as `tui.FormRunner` catches ctrl+g. It must:
  1. be a new constructor: `tui.IssueConfirm` also serves `ConfirmStart` and
     "Abandon …?", where `e` means nothing;
  2. run with `tea.WithContext(ctx)` (`tui.RunForm` does not);
  3. pass `tea.WithFilter(clampHeight)` itself, and count its hint line in
     the height it gives the form (`formMargin`);
  4. render `""` once the form's view is empty, so the hint does not outlive
     the form.

## Left to the builder

- The names of the answer type, the new prompter method and the `branch`
  constructor.
- The exact wording of the hint and of the input's title.

## Tests

`scriptedStartPrompter` (`cmd/issue/start_prompter_test.go`) answers the
confirms from a queue (a single "edit" would loop forever), scripts the slug
input, and its `ResolveBranchConflict` sees the branch it is given (a callback
or `client.BranchExists`), so a test proves the edited branch reached it.
`scriptedTrackPrompter` (`cmd/branch/track_e2e_test.go`) and `manualForm`
(`cmd/branch/new_flags_e2e_test.go`, which overrides `ResolveBranchConflict`)
follow the new signatures; `cmd/review` embeds the interface and needs nothing.

- `cmd/issue/start_e2e_test.go`:
  - edit then yes: branch name, record's `Branch` and `Title`;
  - edit then no: nothing created;
  - edit with a worktree: the path follows the name;
  - edit to a name that exists: the conflict check gets the edited branch,
    the variant is built on the edited slug;
  - `--variant spike` then edit: `<id>@<type>@<edited>@spike`;
  - conflict variant then edit: that variant is dropped (and `spike` is back
    when the flag gave it);
  - input left, or Enter unchanged: back to the question, branch intact with
    its conflict variant, no second conflict check;
  - two edits: the second input is prefilled with the first edit.
- `branch`: the constructor refuses an input that slugs to nothing,
  normalizes capitals, spaces and `@`, and its name reads back with `Parse`.
- `cmd/issueflow/conflict_test.go`: `rebuildVariantBranch` on an edited slug.
- `tui`: `e` reports "edit" with the focus on Yes and on No; the defaults
  stay Yes for a branch and No for a worktree; Esc on the question is still
  `huh.ErrUserAborted`; the view is empty once the form is done; the input
  refuses an empty slug.
