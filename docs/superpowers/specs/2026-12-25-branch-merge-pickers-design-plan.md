# `branch merge` source and target pickers — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `git zf branch merge` asks the branch to merge, then the branch to merge into, and the table's `m` on the current row shares that target step; HEAD never moves before the merge is confirmed.

**Architecture:** `git/` gets three readers built on one `git for-each-ref --sort=-committerdate` (local branches by date, remote branches by date, the closest branch of a source). `cmd/branch/merge.go` gets one sequence after the fetch (`mergeSource`: source checks, optional target picker, `mergeFetched` with the target) that the three entries call, each after exactly one `fetchForMerge`. The two prompter interfaces get the same `PickTarget` method, served in production by one form function.

**Tech Stack:** Go, git CLI ≥ 2.47 (`%(ahead-behind:<commit>)`), `tui.MenuSelect` in `tui.Form`, the existing `mergeRig` / `pruneTestRig` E2E rigs.

**Spec:** `docs/superpowers/specs/2026-12-25-branch-merge-pickers-design.md`

## Global Constraints

- Git 2.47 or later is assumed: no fallback for an older one.
- No change to `cmd/mergeflow` or to `issue close`.
- The command checks nothing out: it hands the target to `mergeflow.Run`, which checks it out after `ConfirmMerge`. `checkoutBranch` is no longer called by any merge path.
- Non-goals, do not build: a flag or argument naming the source or the target; reading the reflog; a remote-only branch as a target; Esc on the target picker going back to the source picker.
- Exact copy: source picker title `Branch to merge:`; target picker title `Merge <source> into`; empty source list `No other branches to merge.`; pull request error `pull request #%s targets %q, not %q`; no target `no local branch to merge %q into`.
- `.golangci.yml` caps a non-test function at 5 parameters (`revive`, `argument-limit`) and has `unused` on: no function of this plan takes a sixth parameter, and a field or import whose last reader is deleted goes with it.
- Project rules: run GitNexus `impact` (upstream) on each symbol before editing it and report HIGH/CRITICAL; every assertion in a `t.Run`; load `golang-testing`, `golang-error-handling`, `golang-naming`, `golang-code-style` before writing Go; run Go through `mise exec -- go …`.
- Never run `git commit`, `git push`, `git reset` or `git clean`: every task ends with its changes left in the working tree. The repository hook also refuses `git commit` in scratch repos run from the agent's shell while the project is on `master`; test repos built by `go test` are not affected.
- Commits made in one test share a second: any test that asserts an order sets `GIT_COMMITTER_DATE` on the command (`cmd.Env`, never `t.Setenv`: the `git/` tests are parallel).

## Review Focus

Inputs the spec implies and none of its listed tests exercise; each has its test in the task named.

1. The current branch is not in the local list (an orphan branch from `git switch --orphan` while other local branches exist): both pickers open with the cursor on the first line, no error. `runMerge` normalizes the source cursor as `targetFor` normalizes the target one. → Task 2, `TestRunMerge_OrphanCurrentBranch`.
2. The merged source was the branch the user started on, and they accept its deletion: the branch is deleted (the user is on the target by then). → Task 2, `TestRunMerge_IntoAnotherTarget`, subtest "the source the user stood on is deleted".
3. Esc on the target picker with a remote-only source: no local copy of the source is left (materializing happens after the target). → Task 2, `TestRunMerge_EscOnTarget`.
4. `[branch] base` names a branch that is not local: rule 2 breaks no tie and the no-candidate fallback is the first line, no error. → Task 1, two rows: "a configured base that is not local" (the tie) and "no candidate and a configured base that is not local" (the fallback).
5. Esc on the target picker from the table: the table reopens, HEAD and every branch as they were. → Task 3, subtest "esc on the target returns to the table".
6. The current branch is unborn or orphan and the remote has a branch of its name: that branch is not a source (as today), so it is never materialized under HEAD and `ClosestBranch` is never asked about a ref that does not exist. → Task 2, `TestRunMerge_OrphanCurrentBranch`, subtest "a remote branch named as the current one is not offered".
7. A repository with no local branch, or a remote with no branch fetched: the listings are empty, never `[""]`. → Task 1, subtests "no branch yet" and "a remote with no branch".

---

## File Structure

| File | Change |
| --- | --- |
| `git/branch_order.go` (new) | `LocalBranchesByDate`, `RemoteBranchesByDate`, `ClosestBranch` |
| `git/branch_order_test.go` (new) | their tests, on real repos |
| `cmd/branch/merge.go` | `currentBranch`, `mergeSource`, `checkSource`, `targetFor`, `pickTargetFunc`, `mergeDeps.pickTarget`; `runMerge`, `runMergeSource`, `mergeFetched`, `collectSources` reworked; help text |
| `cmd/branch/merge_prompter.go` | `PickSource` gets a cursor, `PickTarget` added, `pickTargetForm` |
| `cmd/branch/table_prompter.go` | `PickTarget` gets a cursor, calls `pickTargetForm` |
| `cmd/branch/table.go` | `tableDeps.merge` takes a `pickTargetFunc`; `mergeInto`, `tableDeps.cfg` and the `config` import deleted |
| `cmd/branch/actions.go` | the `merge` closure; `cfg: b.appConfig` dropped |
| `cmd/branch/branch.go` | the group's help |
| `cmd/branch/*_test.go` | scripted prompters, new and rewritten tests |
| `CLAUDE.md`, `website/docs/…`, `docs/technical/…` | documentation |

---

### Task 1: Branch order and the closest branch (`git/`)

**Files:**
- Create: `git/branch_order.go`
- Test: `git/branch_order_test.go`

**Interfaces:**
- Consumes: `Client.output`, `Client.Remote`, `Client.DefaultBaseBranch` (all in `git/git.go`).
- Produces:
  - `func (c *Client) LocalBranchesByDate(ctx context.Context) ([]string, error)` — the local branches, newest commit first.
  - `func (c *Client) RemoteBranchesByDate(ctx context.Context) ([]string, error)` — the remote's branches, newest first, `<remote>/` stripped, without `HEAD` and `zf/*`; `nil, nil` with no remote.
  - `func (c *Client) ClosestBranch(ctx context.Context, source string) (string, error)` — the local branch the target cursor starts on when `source` (a local branch) is the current one; `""` when there is no other local branch. An error only when git fails.

- [ ] **Step 1: Write the failing tests**

Helpers in the test file: `commitAt(t, dir, unix int64, msg string)` (an `--allow-empty` commit with `GIT_COMMITTER_DATE=@<unix>` in `cmd.Env`) and `branchAt(t, dir, name, from string)` (`git switch -q -c name from`). Build repos with `newDiskRepo` / `newDiskRepoWithOrigin` (`git/merge_test.go`) and `runGitInDir`.

Those two helpers give a repository on **`main`** (not `master`) whose first commit is dated by the wall clock, so newer than any `t=…` below. Every test of this task therefore starts with `commitAt(t, dir, 100, "base")` on `main` (and `git push origin main` with an origin): "`main`" below is that commit, dated t=100. A commit made on another branch is dated as the row says; where a row gives no date, give each new commit the next hundred in the order the row lists them.

`TestLocalBranchesByDate`:
- "newest first": `main` (t=100), `old` (t=200), `new` (t=300) → `["new", "old", "main"]`.
- "a tag named as a branch": tag `old` on main's commit → still `"old"`, never `"heads/old"`.
- "no branch yet": a `git init` in a `t.TempDir()` with no commit → an empty slice (`len == 0`, never `[""]`), no error.

`TestRemoteBranchesByDate` (the clone of `newDiskRepoWithOrigin` has `refs/remotes/origin/HEAD` already: check it with `symbolic-ref` in the setup, so the exclusion is really exercised; plus a pushed chain: `git push origin HEAD:refs/zf/issues/x` then a fetch that creates `refs/remotes/origin/zf/issues/x`; the chain tests show how a tracking ref under `zf/` is fetched):
- "holds neither HEAD nor a zf ref": with `old` (t=200) and `new` (t=300) pushed, the result is exactly `["new", "old", "main"]`.
- "no remote": `nil`, no error.
- "a remote with no branch": `newDiskRepo` plus `remote add origin <an empty bare repository>` and a fetch → an empty slice (`len == 0`), no error.

`TestClosestBranch` — one table, a `build func(t, dir)` per row, `want` the returned name; the client is built after `build`, base pinned with `SetBaseBranch` only where the row says so:

| case | history | source | want |
| --- | --- | --- | --- |
| a newer sibling against the direct parent | `main`; `parent` = main+1; `feature` = parent+1; `sibling` = parent+2, newest | `feature` | `parent` |
| a child of the source and a branch on the same commit are left out | `main`; `feature` = main+1; `child` = feature+1; `twin` at feature | `feature` | `main` |
| a tie between the base and another: the base wins | `main`; `alpha` on main's commit; `feature` = main+1 | `feature` | `main` |
| the base wins before rule 3 | `fork` on main's commit, then `main` gets one more commit (main = fork+1); `feature` = fork+1 | `feature` | `main` |
| a closer parent that is not the base | `main`; `epic` = main+2; `feature` = epic+1 | `feature` | `epic` |
| no candidate: the base branch | `main`; `feature` on main's commit; `child` = main+1, newest | `feature` | `main` |
| no candidate and the source is the base | `main`; `a` = main+1 (t=200); `b` = main+1 (t=300) | `main` | `b` (first line) |
| no base to detect | `git branch -m trunk`; `epic` = trunk+2; `feature` = epic+1; no remote | `feature` | `epic` |
| no base to detect, no candidate | `trunk`; `a` (t=200), `b` (t=300) children of trunk | `trunk` | `b` |
| a configured base that is not local | the tie row, `SetBaseBranch("gone")` | `feature` | `alpha` (rule 4) |
| no candidate and a configured base that is not local | `main`; `feature` on main's commit; `a` = main+1 (t=200); `b` = main+1 (t=300); `SetBaseBranch("gone")` | `feature` | `b` (first line, never `gone`) |
| a tag named as the source branch | "a closer parent…" plus tag `feature` on main's commit | `feature` | `epic` |
| a branch name holding `)` | "a closer parent…" with the source named `fix(a)` | `fix(a)` | `epic` |
| a tag named as a candidate | "a closer parent…" plus tag `epic` on main's commit | `feature` | `epic` (not `heads/epic`) |
| no other local branch | `main` alone | `main` | `""` |

In the tie row `alpha` and `main` share one commit, so one date: `for-each-ref` then orders them by name and `alpha` is listed first. Rule 2 is what makes `main` win there, and rule 4 what makes `alpha` win once the base is not local.

The row "no candidate and a configured base that is not local" is the one that fails an implementation whose fallback tests `base != ""` instead of "the base is in the list": the tie row never reaches the fallback.

Each row asserts the name in a `t.Run(tc.name, …)`; add one subtest asserting `err == nil` for the "no base to detect" rows and the two "not local" rows.

- [ ] **Step 2: Run them, they fail to compile**

Run: `mise exec -- go test ./git/... -run "TestLocalBranchesByDate|TestRemoteBranchesByDate|TestClosestBranch"`
Expected: FAIL, `undefined: (*Client).LocalBranchesByDate`.

- [ ] **Step 3: Implement the three methods in `git/branch_order.go`**

All three run `for-each-ref --sort=-committerdate`. `Client.output` trims its result, so no ref is `""`, and `strings.Split("", "\n")` is `[""]`: no method may turn that into a branch named `""`.

- `LocalBranchesByDate`: `--format=%(refname)` on `refs/heads/`, split with `strings.Fields` as `LocalBranchNames` does (a ref name holds no whitespace; no ref gives no name), strip `refs/heads/`.
- `RemoteBranchesByDate`: as `RemoteBranchNames` does (`strings.Fields`, same prefix, same two exclusions), sorted.
- `ClosestBranch`:
  1. `hash := rev-parse --verify refs/heads/<source>^{commit}` — the full ref, so a tag of that name is never read.
  2. `for-each-ref --sort=-committerdate --format=%(refname)%09%(ahead-behind:<hash>) refs/heads/`. Split on `\n` (a line holds a tab and a space) and skip an empty line. Each line is `refname TAB a SPACE b`: `a` is the commits the candidate is ahead of the source, **`b` is the commits the source is ahead of the candidate**. Skip the source's own line.
  3. `base, _ := c.DefaultBaseBranch()`; an error, or a name that is not one of the lines kept in step 2, is `""`. Membership in that list is the test, for rule 2 and for the fallback alike: `DefaultBaseBranch` returns a configured base without a look at the repository.
  4. Among the lines with `b > 0`, keep the best by: smallest `b`; then `name == base`; then smallest `a`; then the first in the list. A strict "better than" comparison over the list in order gives rule 4 for free.
  5. No line with `b > 0`: `base` when it is in the list, else the first line, else `""`.

- [ ] **Step 4: Run them, they pass**

Run: `mise exec -- go test ./git/... -run "TestLocalBranchesByDate|TestRemoteBranchesByDate|TestClosestBranch" -v`
Expected: PASS. If "a newer sibling against the direct parent" answers `sibling`, the two numbers are read the wrong way round.

- [ ] **Step 5: Leave the changes in the working tree** (no commit).

---

### Task 2: `branch merge` — the two pickers and the one sequence

**Files:**
- Modify: `cmd/branch/merge.go`, `cmd/branch/merge_prompter.go`, `cmd/branch/actions.go` (the closure only takes `currentBranch` here; Task 3 finishes it)
- Test: `cmd/branch/merge_prompter_test.go`, `cmd/branch/merge_e2e_test.go`

**Interfaces:**
- Consumes: Task 1's three methods.
- Produces (all in package `branch`, `cmd/branch`):
  - `type pickTargetFunc func(ctx context.Context, source string, targets []string, cursor string) (string, error)`
  - `MergePrompter.PickSource(ctx context.Context, sources []SourceBranch, cursor string) (SourceBranch, error)`
  - `MergePrompter.PickTarget(ctx context.Context, source string, targets []string, cursor string) (string, error)`
  - `func pickTargetForm(ctx context.Context, source string, targets []string, cursor string) (string, error)` — the one production target picker; returns huh's error unwrapped (`huh.ErrUserAborted` stays detectable).
  - `func currentBranch(ctx context.Context, c *git.Client) (string, error)` — `HeadBranch` plus the two existing errors (`resolve current branch: %w`, `checkout a branch before merging into it (HEAD is detached)`).
  - `mergeDeps.pickTarget pickTargetFunc` — a field beside `pushConfirm` and `tagForms`. `nil` (the zero value): the target is the current branch, no picker.
  - `func runMergeSource(ctx context.Context, d mergeDeps, prompter MergePrompter, current string, source SourceBranch) error` — its signature of today (5 parameters, the lint's limit): fetch, then `mergeSource`.
  - `func mergeSource(ctx context.Context, d mergeDeps, prompter MergePrompter, current string, source SourceBranch) error` — the sequence after the fetch; reads `d.pickTarget`.
  - `func targetFor(ctx context.Context, d mergeDeps, current string, source SourceBranch) (string, error)` — `current` with no `d.pickTarget`, else the list, the cursor and the picker.
  - `scriptedMergePrompter` fields: `Target string`, `SourcesOffered []SourceBranch`, `SourceCursor string`, `TargetsOffered []string`, `TargetCursor string`, `PickTargetCalls int`, `TargetErr error`, `OnConfirm func(source, target string)`.

- [ ] **Step 1: Extend `scriptedMergePrompter`**

`PickSource` records `SourcesOffered` and `SourceCursor`. `PickTarget` increments `PickTargetCalls`, records `TargetsOffered` and `TargetCursor`, returns `TargetErr` when set, else `Target`, else the cursor it was given. `ConfirmMerge` calls `OnConfirm(source, target)` when set, before answering. With these, every existing `runMerge` test keeps its script: started on `master` with another source, the offered cursor is `master`.

- [ ] **Step 2: Write the failing tests in `merge_e2e_test.go`**

Add the rig helper `commitAt(t, name string, unix int64)`: switches to `name`, makes an empty commit with `GIT_COMMITTER_DATE=@<unix>` in `cmd.Env`, switches back to the branch it started on. Unless said otherwise the prompter is squash, `Confirm: true`, a message, push declined.

- `TestRunMerge_SourceList` — `master` (current), locals `old` (t=200) and `new` (t=300), origin with `new` also pushed then advanced on the remote (the remote `new` is newer than the local one), remote-only `r-old` (t=250) and `r-new` (t=400); `Source` = `old`:
  - "locals newest first, then the remote-only ones": names are `new, old, master, r-new, r-old` — give `master` t=100 — and only the last two have `RemoteOnly`.
  - "a remote branch with a local one is listed once, as local": exactly one `new`, `RemoteOnly == false`.
  - "the cursor starts on the current branch": `SourceCursor == "master"`.
- `TestRunMerge_TargetList`:
  - "another source: the source is left out, newest first, cursor on the current branch" — from `master`, `Source` = `old`: `TargetsOffered == ["new", "master"]`, `TargetCursor == "master"`.
  - "the current branch as the source: cursor on the closest branch" — `master`; `epic` = master+2; `feature` = epic+1, current; `side` = master+1, newest; `Source` = `feature`: `TargetsOffered` has no `feature`, `TargetCursor == "epic"`.
- `TestRunMerge_IntoAnotherTarget` — on `feature` (one commit over master), `Source` = `feature`, `Target` = `master`, `DeleteSource: true`, `OnConfirm` records `HeadBranch`:
  - "no error"; "HEAD had not moved when the merge was confirmed" (`feature`); "the commit landed on master"; "the user is left on the target" (`HeadBranch == "master"`); "the closing line names the target" (`merged into "master"`); "the source the user stood on is deleted".
- `TestRunMerge_SourceRefused_NoTargetAsked` — table of three: a git-zf name (`7@feat@x`), a free name tracked in progress (`branchtest.SeedAs`), a source behind its remote (the setup of `TestRunMerge_SourceBehindRemote`). Each is run from a third branch `work`: "no target was asked" (`PickTargetCalls == 0`), "HEAD is still on the starting branch" (`work`), "nothing was merged" (`master` and `work` at their old hashes).
- `TestRunMerge_StaysPut` — started on `feature`, `Source` = `feature`, `Target` = `master`:
  - "a declined confirm" (`Confirm: false`): prints `Aborted.`, `HeadBranch == "feature"`, master unchanged.
  - "a target held by another worktree" (`git worktree add <tmp> master`; the main tree is on `feature`): the error names the worktree, `HeadBranch == "feature"`, master unchanged.
- `TestRunMerge_OneLocalAndOneRemoteOnly` — origin, `master` alone locally, `addOriginOnlyBranch("feat-r", "master")`, prompter with no `Source` scripted answering the first offered (make `PickSource` return `SourcesOffered[0]` when `Source` is the zero value):
  - "the remote-only branch is the only source" (`[{feat-r true}]`); "the source cursor is the first line" (`feat-r`: the current branch was dropped from the list); "the local branch is the only target" (`["master"]`); "it merged into master".
- `TestRunMerge_NoLocalTarget` — a second repository with no commit (`git init -b empty`, `remote add origin <the rig's origin>`, `fetch`), where `feat-r` is on the remote alone; `Source` = `{feat-r, RemoteOnly}`:
  - "the error names the source" (`no local branch to merge "feat-r" into`); "no target picker opened"; "the source was not materialized" (`refs/heads/feat-r` absent).
- `TestRunMerge_NoBaseToDetect` — `git branch -m trunk`, `feature` = trunk+1 current, `other` at trunk, `r.cfg.Branch.Base = ""`, no remote; `Source` = `feature`: "no error", "the target picker opened" (`PickTargetCalls == 1`), "the cursor is a listed branch".
- `TestRunMerge_OrphanCurrentBranch` (Review Focus 1 and 6) — origin, `addOriginOnlyBranch("lone", "master")`, `feature` local (dated newest), then `git switch --orphan lone`; `Source` = `feature`, `TargetErr: huh.ErrUserAborted`: "the source cursor is the first line" (`SourceCursor == SourcesOffered[0].Name`, not `lone`), "a remote branch named as the current one is not offered" (no `lone` in `SourcesOffered`), "the target cursor is the first line", "the error is the abort", "the current branch is still unborn" (`refs/heads/lone` absent).
- `TestRunMerge_EscOnTarget` (Review Focus 3) — remote-only `feat-r` as the source, `TargetErr: huh.ErrUserAborted`: "the abort is returned" (`errors.Is`), "no local copy of the source is left", "master unchanged".
- Update the existing tests:
  - `TestRunMerge_NoOtherBranches`: unchanged, must stay green.
  - `TestRunMerge_PullRequest_BaseIsNotTheCurrentBranch`: also assert the text `targets "develop", not "master"`.
  - `TestRunMerge_UnreachableRemote`, `TestRunMergeSource_SkipsThePicker`: the calls to `runMergeSource` do not change (`rig.deps` sets no `pickTarget`); add to the second "no target picker opened" (`PickTargetCalls == 0`).

- [ ] **Step 3: Run them, they fail**

Run: `mise exec -- go test ./cmd/branch/... -run "^TestRunMerge" `
Expected: FAIL to compile (`PickTarget`, the cursor of `PickSource`, the new prompter fields).

- [ ] **Step 4: Rework `merge.go` and `merge_prompter.go`**

- `collectSources(ctx, c, current string) ([]SourceBranch, error)`: `LocalBranchesByDate`; when it returns exactly one name, drop it; then `RemoteBranchesByDate` minus every local name (the full local set, the dropped one included) and minus `current`, flagged `RemoteOnly`. An error of the remote listing still degrades to the locals alone. `current` is no longer excluded from the locals; it stays excluded from the remote-only ones, as today: on an unborn or orphan branch `X`, materializing `origin/X` would create `refs/heads/X` under HEAD, with an index that deletes every file. A source named `current` is therefore always the local, checked-out branch.
- `runMerge`: `currentBranch`, `fetchForMerge`, `collectSources`, the empty message, the source cursor, `PickSource(ctx, sources, cursor)`, then `d.pickTarget = prompter.PickTarget` (`d` is a copy) and `mergeSource(ctx, d, prompter, current, source)`. The cursor is `current` when a source has that name, else `sources[0].Name` (the current branch is orphan, or was dropped as the only local one): a prompter is never given a cursor that is not in its list.
- `mergeSource`: `checkSource`; when it says stop, return its error (nil for the two issue refusals); `target, err := targetFor(ctx, d, current, source)`; `mergeFetched(ctx, d, prompter, target, source)`.
- `checkSource(ctx, d, source) (ok bool, err error)`: the two issue-branch blocks and `checkSourceRemote`, moved out of `mergeFetched` unchanged in their words.
- `targetFor(ctx, d, current string, source SourceBranch) (string, error)`: `d.pickTarget == nil` → `current`, nothing read. Else targets = `d.client.LocalBranchesByDate` minus `source.Name`; none → `fmt.Errorf("no local branch to merge %q into", source.Name)`; cursor = `d.client.ClosestBranch(ctx, source.Name)` when `!source.RemoteOnly && source.Name == current` (`ClosestBranch` reads `refs/heads/<source>`, which a remote-only source does not have), else `current`; a cursor not in `targets` becomes `targets[0]`; then `d.pickTarget`. Its error is returned as it is.
- `mergeFetched` starts at the pull request spinner. The pull request error becomes `pull request #%s targets %q, not %q`. Reword the comments that say "the current branch" for the target, the one above `RemoveWorktreeStep` included: `invokedFrom` stays `""` because `SourceTree` returns a worktree only when it is not the caller's.
- `runMergeSource`: `fetchForMerge`, then `mergeSource`: its signature does not change.
- `huhMergePrompter.PickSource`: `tui.MenuSelect("Branch to merge:", …, &picked)` with `picked` preset to the cursor, the `(origin)` label as today. `PickTarget` calls `pickTargetForm`, which is `tui.MenuSelect("Merge "+source+" into", …)` with the value preset to the cursor.
- `actions.go`: the closure uses `currentBranch`; `mergeDepsFor` sets no `pickTarget`, so it merges into the current branch as today (Task 3 sets it).

- [ ] **Step 5: Run the merge suite and its neighbours**

Run: `mise exec -- go test ./cmd/branch/... ./cmd/mergeflow/... ./cmd/issue/... -run "^TestRunMerge|^TestRun_|^TestClose_"`
Expected: PASS (the close suite is the regression net of the shared engine).

- [ ] **Step 6: Leave the changes in the working tree** (no commit).

---

### Task 3: The table's `m` on the current row

**Files:**
- Modify: `cmd/branch/table.go`, `cmd/branch/table_prompter.go`, `cmd/branch/actions.go`
- Test: `cmd/branch/table_e2e_test.go`, `cmd/branch/table_test.go`, `cmd/branch/branch_test.go`, `cmd/branch/merge_tag_e2e_test.go`

**Interfaces:**
- Consumes: `pickTargetFunc`, `pickTargetForm`, `currentBranch`, `runMergeSource`, `mergeDeps.pickTarget` (Task 2).
- Produces:
  - `tableDeps.merge func(ctx context.Context, source SourceBranch, pick pickTargetFunc) error` — `pick == nil` merges into the current branch.
  - `BranchMenuPrompter.PickTarget(ctx context.Context, source string, targets []string, cursor string) (string, error)`.
  - `scriptedBranchMenuPrompter` fields: `TargetCursor string`, `TargetCalls int`, `TargetErr error`; `PickTarget` answers `TargetErr`, else `Target`, else the cursor.

- [ ] **Step 1: Rewrite and add the tests**

Every stub of `tableDeps.merge` in the test files gets the third parameter (`table_e2e_test.go:511`, `:627`, `:640`, `table_test.go:103`), and the one direct call, `merge_tag_e2e_test.go:145` (`tableDepsFor(...).merge(t.Context(), SourceBranch{Name: "feat-x"})`), gets a trailing `nil`: it merges into the current branch, as today. The `m` tests below use the real sequence: a helper `realMerge(rig *pruneTestRig, mp *scriptedMergePrompter) func(context.Context, SourceBranch, pickTargetFunc) error` that reads `currentBranch` and calls `runMergeSource` with `mergeDeps{client: rig.client, cfg: &config.AppConfig{}, pickTarget: pick}`.

In `TestRunKey`:
- Replace "m on the current row asks the target, checks it out and merges the row into it" by "m on the current row asks the target and hands it to the merge" — on `spike` with a commit of its own, dated so that the locals are known newest first, `Target: "master"`, `mp.OnConfirm` records the target and `HeadBranch`:
  - "the target is handed to the merge" (`master`); "HEAD is still on the row's branch when the merge starts" (`spike`); "the list is newest first without the row" (the exact slice); "the cursor is the closest branch" (`TargetCursor`); "the table reopens" (`reopen`, no error); "the user is left on the target".
- "m on another row merges into the current branch with no question": the stub receives `pick == nil` and `TargetCalls == 0`.
- "m on the only local branch" — a rig with `master` alone, the row `master` current: the error is `no local branch to merge "master" into`, `TargetCalls == 0`, reopen true.
- "m on the current row with an unreachable remote" (`remote set-url` to a missing path, client rebuilt): `errors.Is(err, ErrRemoteUnreachable)`, `TargetCalls == 0`, HEAD on `spike`.
- "m on the current row behind its remote" (push `spike` with one more commit, then `gitIn(… "reset", "-q", "--hard", "HEAD~1")`, as `TestRunMerge_SourceBehindRemote` does): `errors.Is(err, ErrRemoteMoved)`, `TargetCalls == 0`, HEAD on `spike`.
- "m on the current row with no base to detect" — `master` renamed `trunk`, no remote: the picker opens, no error.
- "esc on the target returns to the table" (Review Focus 5) — `TargetErr: huh.ErrUserAborted`: `afterAction(reopen, err, …)` is true and prints nothing, HEAD on `spike`, `master` unchanged.

`TestMenuEntriesFor`, `TestKeyActions`, `TestOffersKey`, `TestTableDepsFor`: `actionMergeInto` is still offered on the current plain row and still needs `d.merge`; adjust only what no longer compiles.

- [ ] **Step 2: Run them, they fail**

Run: `mise exec -- go test ./cmd/branch/... -run "^TestRunKey|^TestRunBranchAction|^TestRunMenu|^TestOffersKey|^TestTableDepsFor"`
Expected: FAIL to compile.

- [ ] **Step 3: Implement**

- `table.go`: `runBranchAction` — `actionMerge` calls `d.merge(ctx, source, nil)`, `actionMergeInto` calls `d.merge(ctx, SourceBranch{Name: row.BranchName}, p.PickTarget)`. Delete `mergeInto`, and with it what it alone read: the `cfg` field of `tableDeps` and the `config` import (and `slices`, if the compiler says nothing else uses it). Keep `checkoutBranch` (the checkout action uses it). Fix the comment of `runBranchAction` ("merge into… leaves the user on another branch") to say it is the merge that moves them.
- `table_prompter.go`: `PickTarget` gets `cursor` and returns `pickTargetForm(...)`.
- `actions.go`: drop `cfg: b.appConfig` from the `tableDeps` literal (the closures read `b.appConfig` themselves). The closure takes `pick`, sets `md.pickTarget = pick` on the deps of `mergeDepsFor`, and calls `runMergeSource` with `currentBranch`'s answer.

- [ ] **Step 4: Run the package**

Run: `mise exec -- go test ./cmd/branch/... ./cmd/ -run "." && golangci-lint run ./cmd/branch/...`
Expected: PASS, `TestImportRules` and `TestBranchActions` included; no lint finding (`argument-limit`, `unused`).

- [ ] **Step 5: Leave the changes in the working tree** (no commit).

---

### Task 4: Help and documentation

**Files:**
- Modify: `cmd/branch/merge.go` (`Short`, `Long`), `cmd/branch/branch.go` (the group's `Long`), `CLAUDE.md`, `website/docs/workflows/close-an-issue.md`, `docs/technical/configuration-branch.md` (two rows of "Where `branch.base` is read": the `cmd/branch/merge.go:236` line reference, and the row of `m` on the current row, which cites the deleted `mergeInto` at `cmd/branch/table.go:326-342`), any other page found by the grep below
- Regenerate: `website/docs/reference/commands/git_zf_branch_merge.md`, `git_zf_branch.md`
- Test: `cmd/branch/branch_test.go` (`TestBranchRootCmd_Long`)

- [ ] **Step 1: Write the failing test**

In `TestBranchRootCmd_Long` (or a new `TestMergeCmd_Help` beside it): the `Long` of `branch merge` holds `then the branch to merge it into` and no longer holds `into the current branch`; the group's `Long` no longer holds `checks it out first`.

- [ ] **Step 2: Run it, it fails**

Run: `mise exec -- go test ./cmd/branch/... -run "TestBranchRootCmd_Long|TestMergeCmd_Help" -v`
Expected: FAIL on the old text.

- [ ] **Step 3: Rewrite the texts**

- `branch merge`: `Short: "Merge a branch into another"`. `Long` opens with: pick the branch to merge, then the branch to merge it into. Both lists are newest commit first (the local branches, then for the source the remote-only ones); the current branch is in the source list and preselected (the cursor starts on it, it is not moved to the top). On the target the cursor starts on the current branch, or on the closest branch in history when the current branch is the one merged; nothing is checked out before the merge is confirmed, and a merge leaves you on the target. The paragraphs on the fetch, the refusals and the version tag stay.
- The `branch` group: `m` on the current row asks the target; drop "and checks it out first"; the target list is the local branches newest first.
- `CLAUDE.md`, "Testing the merge flow": the one sequence (`mergeSource`: `checkSource`, `targetFor`, `mergeFetched`; a nil `mergeDeps.pickTarget` means the current branch), each entry fetching once, the target handed to `mergeflow.Run` and never checked out by the command, `git.Client.ClosestBranch` and its test command (`mise exec -- go test ./git/... -run "TestClosestBranch|TestLocalBranchesByDate|TestRemoteBranchesByDate" -v`). "Testing the branch table": replace the `mergeInto` sentence (`m` on the current row is `actionMergeInto`: `d.merge` with `BranchMenuPrompter.PickTarget`, no checkout).
- `website/docs/workflows/close-an-issue.md`, "A branch without an issue": the two questions, and "the current branch" becomes "the target" where the merge target is meant.
- `docs/technical/configuration-branch.md`, table "Where `branch.base` is read":
  - the row of `issue close`, `branch merge` (the rollback of a materialized source): refresh `cmd/branch/merge.go:236` to the line of `DeleteLocalBranchSafe` after the rework; its wording stays.
  - the row "`m` on the current row of the branch table | The base is listed first among the targets to merge into | `cmd/branch/table.go:326-342`" is replaced. Command: "`branch merge` when the current branch is the one merged, `m` on the current row of the branch table". Use: "Where the cursor of the target picker starts (`Client.ClosestBranch`): the base wins a tie between two equally close branches, and is the choice when no branch is closer. The list itself is newest commit first; a base that is not a local branch is ignored". Where: `git/branch_order.go` and `targetFor` in `cmd/branch/merge.go`, with their real line ranges.

- [ ] **Step 4: Regenerate and check the pages**

Run: `make docs-gen && make docs-check`
Then: `grep -rn "into the current branch\|merge into current\|checks it out first\|listed first\|mergeInto\|cmd/branch/table.go:3\|cmd/branch/merge.go:" website/docs docs/technical cmd/branch CLAUDE.md` — every hit that speaks of `branch merge` or of `m` on the current row is fixed, and so is a hit on `mergeInto` or on a line reference into the reworked code, in `docs/technical` as in a comment; `m` on another row still merges into the current branch and keeps its wording.

- [ ] **Step 5: Run everything**

Run: `mise exec -- go test ./... && golangci-lint run ./...`
Expected: PASS, no lint finding. Then GitNexus `detect_changes({scope: "all"})` and report what it lists.

- [ ] **Step 6: Leave the changes in the working tree** (no commit).

---

## Spec coverage

| Spec | Task |
| --- | --- |
| Behaviour 1 (checks before any question) | 2: `currentBranch`, `fetchForMerge` first; existing detached and unreachable tests |
| Behaviour 2 (source list, order, dedup, single local, empty, no remote, the remote branch named as the current one) | 1, 2: `collectSources`, `TestRunMerge_SourceList`, `_NoOtherBranches`, `_OneLocalAndOneRemoteOnly`, `_OrphanCurrentBranch` |
| Behaviour 3 (source checks before the target) | 2: `checkSource`, `TestRunMerge_SourceRefused_NoTargetAsked` |
| Behaviour 4 (target list, cursor, no target, Esc) | 2: `targetFor`, `TestRunMerge_TargetList`, `_NoLocalTarget`, `_EscOnTarget` |
| Behaviour 5 (merge with the target, where the user ends) | 2: `TestRunMerge_IntoAnotherTarget`, `_StaysPut` |
| The closest branch, base errors | 1: `TestClosestBranch`; 2: `_NoBaseToDetect` |
| The branch table | 3 |
| Pull request wording | 2 |
| Help, `CLAUDE.md`, website, `docs/technical` | 4 |

## Decision Log

- Plan review, round 1: the six findings are accepted, none rejected. Each was checked against the code first.
  1. Source cursor: `runMerge` normalizes it (Task 2, Step 4); `_OneLocalAndOneRemoteOnly` asserts it too.
  2. Remote-only source named as an unborn or orphan current branch: the guard asked for is in `pickTarget` (`targetFor` since round 2), and the fix goes one step further than the review. `collectSources` excludes that name today (`n == target`); the plan had dropped the exclusion for the remote branches as well, which would offer a source whose materialization creates the current branch under HEAD. The exclusion is kept for the remote-only ones (spec, Behaviour 2, amended), so the guard is a second line, not the fix.
  3. The row "no candidate and a configured base that is not local" is added to `TestClosestBranch`.
  4. Empty output: the two listings split with `strings.Fields`, as `LocalBranchNames` and `RemoteBranchNames` do, rather than on `\n` with an early return; `ClosestBranch` skips an empty line. Two empty-repository subtests are added.
  5. Task 1 is written for `main`, the branch of `newDiskRepo` and `newDiskRepoWithOrigin`, with a dated commit on it first. No helper renames it to `master`: Tasks 2 and 3 run on the `cmd/branch` rigs, which are on `master` already.
  6. The help says "preselected", not "offered first"; the row of `m` in `docs/technical/configuration-branch.md` is rewritten and the grep of Task 4 now finds it.
- Plan review, round 2: the two findings are accepted, none rejected. Both were checked against `.golangci.yml` and the code.
  1. `argument-limit` is 5: the picker is the field `mergeDeps.pickTarget` (nil: the current branch, no picker), so `runMergeSource` keeps its signature and its existing callers, and `mergeSource` and `targetFor` (the former `pickTarget` helper, renamed so the field and the function do not share a name) stay under the limit. `tableDeps.merge` keeps its third parameter (3 in all): the table decides per action, and the closure copies it into the deps.
  2. `mergeInto` was the only reader of `tableDeps.cfg`: the field, the `config` import of `table.go` and `cfg: b.appConfig` in `actions.go` go with it. `merge_tag_e2e_test.go:145` is listed with the stubs to update. Task 3 now runs the linter on `cmd/branch` itself, not Task 4 alone.
