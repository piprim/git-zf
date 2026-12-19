---
sidebar_position: 4
title: Merge engine internals
---

# Merge engine internals

`git zf issue close` and `git zf branch merge` share one merge engine
(`cmd/mergeflow`). This document describes how each strategy works under the
hood and what happens on failure. For day-to-day usage see the
[merge strategies](../reference/merge-strategies.md) page.

| Strategy | Mechanism | History on base | Submodule-safe |
|---|---|---|---|
| **Rebase** *(default)* | Real `git merge <remote>/<base>` + `git reset --soft <remote>/<base>` | one clean commit | ✅ yes |
| **Squash** | `git merge --squash` | one commit, no merge parent | ⚠️ no — `--squash` is known to mishandle submodule gitlinks |
| **Classic** | `git merge --no-ff --no-commit` + commitizen form (FF-syncs local base against `origin/<base>` first) | merge commit + full feature history | ✅ yes |

## Shared pre-flight

Every strategy starts the same way:

1. `git status --porcelain --untracked-files=no` — abort if the working tree
   has tracked modifications or staged changes. Untracked files are ignored on
   purpose: they survive rollback and do not put work at risk.
2. Checkout the feature branch (idempotent, no `post-checkout` hook fires when
   already there) and capture its tip SHA for rollback.
3. `git fetch <remote>` to pick up the latest remote base. No-op when no remote
   is configured (see [remote auto-detection](../reference/configuration.md#branch)); in that case
   `<remote>/<base>` below means the local `<base>` branch.
4. `git merge-base --is-ancestor feature <remote>/<base>` — abort cleanly if the
   feature has no commits ahead of the base ("already integrated?"). This avoids
   producing an empty commit.
5. `git merge-tree` dry-run of feature vs `<remote>/<base>` — abort with the
   conflict file list if the endpoint cannot merge cleanly. Nothing has been
   touched at this point.

## Rebase

Rebase produces the same end state as Squash (one clean commit on the local
base branch) but uses a mechanic that handles submodule pointers correctly. The
work happens on the feature branch, then fast-forwards onto local base.

```
1. Execute
   - `git merge --no-edit <remote>/<base>` — a *real* merge, which resolves
     submodule gitlinks three-way like any other file. `--no-edit` suppresses
     $EDITOR for the transient merge-commit message.
   - `git reset --soft <remote>/<base>` — collapse the merge into one staged
     diff. HEAD moves back, the working tree stays at the merged state, the
     index is fully staged.

2. TUI commit form
   - The commitizen form opens pre-filled with type, scope, and the subject
     `Squashed close of <feature-tip> into <base-tip>.`
   - Submit → `git commit` lands one clean commit on the feature branch.
   - Esc / Ctrl+C / hook rejection → atomic rollback (see below).

3. Deploy
   - Checkout local `<base>` (idempotent).
   - `git merge --ff-only feature` to land the new commit.

4. Bookkeeping
   - Record the branch as merged and (if configured) update the tracker; offer to remove
     the worktree and delete the feature branch.
```

When the feature branch is checked out in a linked worktree, steps 1 and 2 run
in that worktree and step 3 runs in the main checkout.

### Why a real `git merge` instead of `git rebase`

A `git rebase` would replay the feature's commits one at a time. If commit #2
conflicts but commit #4 fixes it, the merge-tree dry-run reports the endpoint
as clean, yet the rebase still halts on commit #2 and leaves a detached HEAD
with conflict markers. A real merge looks at the *endpoint* of both branches,
which is exactly what merge-tree predicts, so the dry-run's "clean" verdict is
a guarantee.

Submodules work because the gitlink quirk only affects `merge --squash`. Plain
`git merge` resolves submodule pointers three-way like any other file.

### Rollback semantics

The orchestrator captures the feature ref's SHA *before* mutating anything.
From that point until the base holds the final commit, any failure — TUI abort,
pre-commit hook rejection, commit-msg hook rejection, signing failure, a
fast-forward of the base that fails — runs
`git reset --hard <featureOrigSHA>` on the feature branch. The feature is
restored atomically and `Rolled back: feature branch "<name>" restored to
<sha>` is printed on stderr. If the rollback itself fails, both the original
error and the rollback error are surfaced, with `"<name>" was not restored to
<sha>`, so the operator knows the repo is in a half-state and why.

The rebased commit sits on `<remote>/<base>`, so a local `<base>` holding
commits the remote lacks (unpushed work) could never fast-forward to it. That
case is refused *before* anything is committed:

```
local <base> has commits that <remote>/<base> lacks: `git push <remote> <base>` first,
or the rebased commit cannot land on <base>
```

The *post-commit* failure mode is rarer: the commit is made on the feature
branch and the local base still cannot fast-forward to it (an untracked file
of the main checkout in the way of a file the feature adds, a failing
`post-checkout` hook). Nothing was merged, so the feature branch is reset to
the tip it had, as for any other failure, and the command fails:

```
Rolled back: feature branch "<feature>" restored to <orig-hash>
local <base> could not fast-forward to the commit made on "<feature>" (<new-hash>), nothing was merged: <git error>
```

Nothing is recorded and an approved review stays open: the branch is back at
the approved commit, so the same command runs again once the cause is gone.

## Squash

After the shared pre-flight: checkout local `<base>`, best-effort
`git merge --ff-only <remote>/<base>` so the squash commit lands on the current
remote tip, then `git merge --squash <feature>`, open the commitizen form with
the same prefill as Rebase, and commit. Squash always runs in the main
checkout.

Squash does not fetch on its own. `issue close` and `branch merge` both fetch
the remote before they ask anything and stop when it does not answer, whatever
the strategy: the remote may hold commits of the branch this clone never saw.
`branch merge` then refuses a source whose remote branch holds commits the
local one lacks and prints the command that takes them; `issue close` offers
to take them (see the close workflow).

On a TUI abort or hook rejection the staged squash diff is left on `<base>`
for inspection (`git reset --hard` discards it). The exception is a source
branch that was materialized from `origin/<branch>` for the merge: there the
engine resets `<base>` to its captured tip itself, so the clone is left as it
was found.

## Classic

1. **Sync local base** (skipped when no remote): checkout local `<base>` and
   run `git merge --ff-only <remote>/<base>`. Refuses with a remediation
   message if local base has diverged from the remote — run `git pull
   --ff-only` and retry.
2. **Stage the merge**: `git merge --no-ff --no-commit <feature>`. `MERGE_HEAD`
   and `MERGE_MSG` are left in place; nothing is committed yet.
3. **TUI form**, pre-filled with the subject `Merge <feature-tip-short> into
   <base-tip-short>.` and the same type / scope / authors defaults as the
   other strategies.
4. **Commit**: `git commit -F <msgfile>` plus the form options. Because
   `MERGE_HEAD` is present, git produces a two-parent merge commit on base.
5. **Bookkeeping**: same as Rebase. Classic uses safe delete (`git branch -d`)
   since the feature is now an ancestor of base; Rebase and Squash need
   `-D` because neither preserves ancestry.

If any step between 2 and a successful commit fails, `git merge --abort` runs
automatically to clear `MERGE_HEAD` / `MERGE_MSG` and restore the working tree.
The operator is left on base in a clean state. Classic always runs in the main
checkout.

## The review

The run of `issue close` that merges never changes the feature branch before
the strategy runs. A
reviewed branch is merged only when its local tip is the approved commit;
any other tip is refused before the branch, the index or the working tree
is touched. A rebase or a squash done by the strategy itself comes after
that check. See [the review at close](../workflows/close-an-issue.md#the-review-at-close).
