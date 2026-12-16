# Roadmap

## Question

## Bug

- `branch prune-tracker` overwrites `merged` records to `closed` (`cmd/branch/prune_tracker.go:172-178,284-292`): `runPruneTracker` loads `branch.StatusAll` and unconditionally flips tracked candidates to `closed`. Keep allowing deletion of leftover local branches of closed tracker issues, while filtering `trackedByName` to `branch.StatusInProgress` so only in-progress records are flipped to `closed` (preserving `merged` records and avoiding redundant `set_status: closed` ops on already-`closed` records).
- `issue close` (Rebase) commits before checking whether `base` is checked out in another linked worktree (`cmd/mergeflow/strategies.go:153-161`, `cmd/issue/close.go:365-371`): unlike Squash and Classic, Rebase commits on the feature branch first, then fails the checkout/fast-forward, exits 0 without recording `merged`, and marks an approved review closed. Preflight that `base` is not held by another linked worktree before committing.
- `issue`/`branch`/`review track` fails to reopen an already-tracked closed free-named branch without a terminal (`cmd/issueflow/track.go:58-63`): `Track` returns `ErrNotTrackable` when `sp == nil` before checking `branch.Find`, even though reopening an already-bound branch needs no form.
- `[branch] base` config key ignored in four sites: `branch prune` (`cmd/branch/branch.go:344-351`), `branch prune-tracker` (`cmd/branch/prune_tracker.go:270-277`), `deleteRemoteBranch` in the branch table (`cmd/branch/table.go:428`, unlike `mergeInto` at `cmd/branch/table.go:326-332`), and the `branch merge` nudge in `issue close` (`cmd/issue/close.go:697`) all call `DefaultBaseBranch()` directly without reading `cfg.Branch.Base`. Update the `--base` help strings (`cmd/branch/branch.go:311`, `cmd/branch/prune_tracker.go:210`) alongside the fix.
- `--push` and `--no-push` validated late instead of at flag-group validation (`cmd/cmdutil/pushflags.go:5-14`): all 7 commands wired through `cmdutil.AddPushFlags` (`issue close`, `branch merge`, `commit`, `review request`, `review approve`, `review reject`, `branch pr`) defer conflict checks to `pushflow.ResolveFlags`, failing only after the merge, commit, or review op has landed (or silently accepting both when `approve`/`reject` has no reviewer commits or `branch pr` has nothing to push). Enforce `cmd.MarkFlagsMutuallyExclusive("push", "no-push")` in `AddPushFlags` and update `cmd/cmdutil/pushflags_test.go:32-34` (which pins `"both are kept for ResolveFlags to refuse"` via `cmd.ParseFlags`, whereas Cobra validates flag groups in `Execute()` / `ValidateFlagGroups()`).

## Enhancement

## New Feature

## Architecture cleanup

## To be discuss

- A failed fetch of the issue chains returns before the reconcile (`issue.fetch`), while `branch` and `review` still reconcile what the tracking refs hold (`git.FetchChains`): align `issue`, or keep the difference and say why?
- `pre-push` hook prompting under the push spinner (`cmd/pushflow/pushflow.go:104-106`, `internal/pkg/spin.go:41-49`): `PushBranch` runs while `Out`/`Err` are wrapped by `lineWiper` (not a tty). Verify manually in a split terminal whether an interactive `pre-push` hook works as `README.md` claims (`scripts/split-check.sh:22-28` currently seeds only a `pre-commit` hook and no remote, so verification needs a bare remote and a `pre-push` hook).
- `branch prune-tracker` stops on the first failed `force-delete` (`cmd/branch/prune_tracker.go:161-164,337-350`): aborts immediately and leaves later candidates untouched (while still pushing records and closing reviews for earlier candidates), unlike a refused `safe-delete` which warns and continues. Align with `safe-delete`, or keep aborting?
- `issue close` with the mirror on when a branch chain carries both `TrackerType` and a repo-born `IssueID` (`cmd/issue/close.go:763,773-814`, `cmd/issue/record.go:247-262`): normal `issue start` leaves `TrackerType` empty for repo-born issues (`cmd/issueflow/start.go:199-206,276-282`), so this only triggers on a chain carrying both. In that case the local repo issue closes *after* the tracker status picker (unlike non-mirror, where Ctrl-C leaves it closed), while `closeRepoIssue(..., mirror)` also calls `ReconcileIssues` (which would close the tracker issue prematurely if moved before the picker): separate local record closure from tracker reconcile, or skip the picker for repo-born issues?
- `branch close` / `branch prune` / `branch prune-tracker` exit 0 on a failed push (`cmd/branch/close.go:71-73`, `cmd/branch/branch.go:517-525`, `cmd/branch/prune_tracker.go:339-344`): print a warning and succeed when pushing branch refs fails, matching every other chain-push site (`issue start`, `track`, `issue close`, `issue new`/`abandon`, `review request`/`approve`/`reject`: the local chain commit succeeded and the next sync sends it). Keep the repo-wide convention, or fail on standalone record-mutating commands?

