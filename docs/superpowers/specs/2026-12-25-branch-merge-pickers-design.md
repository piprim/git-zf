# `branch merge`: pick the source, then the target

## Intent

`git zf branch merge` merges a picked branch into the current branch: the
target has to be checked out first. The command should ask both ends, so a
work branch is merged from where the user stands.

## Constraints

- Git 2.47 or later is assumed: no fallback for an older one.
- No change to the merge engine (`cmd/mergeflow`) or to `issue close`.
- HEAD does not move before the user confirmed the merge. `mergeflow.Run`
  already refuses a target held by another worktree (`targetFree`) and checks
  the target out itself, after `ConfirmMerge`, in every strategy and after a
  merge by the forge: the command passes it the target and checks nothing out
  on its own, as `issue close` does.

## Behaviour

1. **Checks before any question**, as today: a detached HEAD is refused, the
   remote is fetched (`fetchForMerge`), an unreachable remote stops the
   command.
2. **Pick the branch to merge** ("Branch to merge:"). Local branches, newest
   commit first, then the remote-only ones, newest first, labelled as today.
   The current branch is in the list and the cursor starts on it.
   - A remote branch that has a local one of the same name is never listed as
     remote-only, whichever is newer.
   - Nor is a remote branch that has the name of the current branch, as
     today: on an unborn or orphan branch there is no local ref of that name,
     and creating it from the remote would move HEAD. When the current branch
     is not in the list (that case, or the single local branch left out), the
     cursor starts on the first line.
   - A source needs a target: with a single local branch, that branch is left
     out. An empty list prints `No other branches to merge.` and ends, no
     picker opened, as today.
   - No remote, or remote branches that cannot be listed: the local ones
     alone, as today.
3. **Source checks**, before the target is asked: the two refusals of an
   issue branch (a git-zf name, a free name tracked in progress) and
   `checkSourceRemote` (behind or diverged from its remote branch). They read
   the source alone; the user is still on their branch, so "Nothing was
   changed" and the command printed are true.
4. **Pick the branch to merge into** ("Merge <source> into"). Local branches
   minus the source, newest commit first. The cursor starts on:
   - the current branch, when the source is another branch;
   - the closest branch in history, when the source is the current branch.

   No local branch to offer (`m` in the table on the only local branch, or a
   remote-only source in a clone with no local branch): an error naming the
   source. Esc ends the command, nothing done.
5. **Merge** with the picked target (`mergeFetched` from the pull request
   check on): pull request, strategy, confirm, merge, delete, push, tag. A
   refusal, a conflict found by the dry run or a declined confirm leaves the
   user where they were; a merge leaves them on the target.

### The closest branch

Computed only when the source is the current branch. Among the other local
branches, leaving out those the source is 0 commits ahead of (they hold all
of it):

1. the fewest commits the source is ahead of the candidate;
2. on a tie, the base branch (`git.Client.DefaultBaseBranch`, nothing else);
3. then the fewest commits the candidate is ahead of the source (the parent
   a sibling was also forked from wins over that sibling);
4. then the newest.

No candidate: the base branch; when it is not in the list, the first line.
It only places the cursor: a wrong guess costs one key.

An error from `DefaultBaseBranch` (no `[branch] base`, no `<remote>/HEAD`,
neither `main` nor `master`: a repository on `trunk`) is never returned: it
reads as "no base branch". Rule 2 then breaks no tie, and with no candidate
the cursor is on the first line. `mergeInto` discards that error today for
the same reason. A base that is not a local branch (the remote's HEAD names
a branch never checked out) reads the same way.

### The branch table

`m` on the current row (`mergeInto`) fetches first (`fetchForMerge`, the
fetch of step 1), then runs steps 3 to 5 with the row as the source: same
checks, same list, same order, same starting cursor. The remote is fetched
once: an unreachable remote stops before any question, the source checks
read fetched refs, and step 5 does not fetch again. It no longer checks the
target out before the merge, so a refusal no longer leaves the user on the
target. The base branch is no
longer forced to the top of its list. Esc on the picker returns to the table.

`m` on any other row is unchanged: that row is merged into the current
branch with no question.

## Non-goals

- No flag or argument to name the source or the target.
- No reading of the reflog to find where a branch was created.
- No remote-only branch as a target.
- Esc on the target picker does not go back to the source picker.

## Approaches

- **A. The command only.** `branch merge` gets the two pickers, the table
  keeps its own target list. Smallest diff, but two target pickers that order
  and preselect differently.
- **B. One target picker for both (picked).** The command and the table's `m`
  on the current row share the target step; the table's own list code goes.
- **C. Send the command to the branch table.** Dropped: it loses the plain
  two-question flow.

For the starting cursor on the target, "the branch it was created from" was
wanted. Git does not record it. The reflog has it only in the clone that
created the branch, for 90 days; plain branches are shared in the team. The
closest branch in history gives every clone the same answer and was picked.

A first draft checked the target out before the merge, as the table's `m`
does today. Dropped after review: every refusal that follows would leave the
user on the target, with a "Nothing was changed" that is false.

## Left to the builder

- Where the one target step lives and how the two prompter interfaces
  (`MergePrompter`, `BranchMenuPrompter`) share it. `tui.MenuSelect` in
  `tui.Form` takes a starting value and fits the split screen's band: use it
  for both pickers, the source one included.
- One sequence for the three entries, each fetching exactly once: fetch,
  source checks, (target picker), the rest of `mergeFetched` with the target.
  `branch merge` picks the source between the fetch and the checks; `m` on
  the current row starts at the fetch with its row; `m` on another row
  (`runMergeSource`) is the same with the current branch as the target and
  no picker. How `tableDeps` exposes it is the builder's call.
- Reading the order and the counts: `git for-each-ref
  --sort=-committerdate` with `%(ahead-behind:<commit>)`. The traps:
  - the field prints `<ref ahead of commit> <commit ahead of ref>`: "the
    source is ahead of the candidate" is the **second** number;
  - give it the source's commit hash, never its name: a tag may have the
    branch's name, and a `)` in a name ends the field;
  - separate the name from the counts with a tab (`%09`);
  - print `%(refname)` and strip `refs/heads/` or `refs/remotes/<remote>/`,
    as `LocalBranchNames` and `RemoteBranchNames` do, never
    `%(refname:short)`: a branch that shares its name with a tag would print
    as `heads/<name>`, and that name is compared with the source, the current
    branch and the base, deduplicated against the remote ones and handed to
    `mergeflow.Run`;
  - under `refs/remotes/<remote>/`, keep the two exclusions of
    `RemoteBranchNames`: `HEAD` and the chains' tracking refs (`zf/*`) are
    not branches.
- The pull request error says `targets %q, not %q`: the target is no longer
  the current branch (`cmd/issue/close.go` words it that way).

## Tests

The closest-branch rule gets a table test in `git/`, on real repos:

- a newer sibling against the direct parent: the parent wins;
- a child of the source and a branch on the same commit: both left out;
- a tie between the base branch and another: the base wins;
- a closer parent that is not the base (`master` → `epic` → `feature`, the
  source ahead of `epic` by fewer commits than of `master`): `epic` wins,
  rule 1 comes before rule 2;
- no candidate, the source ahead of no branch: the base branch;
- no candidate and the source is the base branch (its children alone in the
  list): the first line;
- no base to detect (`trunk` and feature branches, no remote): no error,
  rules 1, 3 and 4 still pick, and with no candidate the first line;
- a configured base that is not a local branch: it wins no tie, and with no
  candidate the first line is returned, never its name;
- a repository with no branch, a remote with none: empty lists;
- a tag named as the source branch, a branch name holding `)`;
- a tag named as a candidate branch: the branch is listed under its own
  name, not `heads/<name>`;
- the remote-only list holds neither `HEAD` nor a `zf/` ref (a remote with
  `<remote>/HEAD` set and a pushed chain).

In `cmd/branch/merge_e2e_test.go` and `table_e2e_test.go`, on the existing
rigs. The scripted prompters record the lists and the cursor they were given;
`scriptedMergePrompter` gets `PickTarget`, which answers the offered cursor
when the test scripts none, so the existing tests stay short:

- the source list: the current branch in it, locals newest first then
  remote-only, cursor on the current branch; a remote branch newer than its
  local one is listed once, as local;
- an orphan current branch whose name is on the remote: that remote branch
  is not offered, both cursors start on the first line;
- the target list leaves the source out, newest first; the cursor is the
  current branch for another source, the closest branch for the current one;
- a merge into a target other than the current branch lands on it and leaves
  the user there;
- an issue branch as the source, and a source behind its remote: no target
  asked, HEAD still on the starting branch;
- a declined confirm, and a target held by another worktree: HEAD still on
  the starting branch, nothing merged;
- one local branch alone: `No other branches to merge.`, no picker
  (`TestRunMerge_NoOtherBranches` as it is); one local branch and one
  remote-only: the remote-only is the only source and merges into the local;
- no local branch to offer as a target: the table's `m` on the only local
  branch, and a remote-only source picked on an unborn branch (no local
  branch at all): the error names the source, no target picker opened,
  nothing merged;
- `m` on the current row and `branch merge` of the current branch in a
  repository with no base to detect: the target picker opens, no error;
- the table's `m` on the current row (the existing test in
  `table_e2e_test.go` asserts the current branch inside the stubbed merge and
  `master` first: rewrite it): the target handed to the merge, HEAD still on
  the row's branch when the merge starts, the newest-first list and its
  cursor;
- `m` on the current row with an unreachable remote, and with a source
  behind its remote: no target asked, HEAD where it was.

Update the help of `branch merge` and of the `branch` group
(`cmd/branch/branch.go`), the "Testing the merge flow" and "Testing the
branch table" sections of `CLAUDE.md`, and the pages that describe the
command: `website/docs/reference/commands/git_zf_branch_merge.md` and
`git_zf_branch.md` (regenerate them if they come from the help), and any
page under `website/docs/` or `docs/technical/` that says the merge goes
into the current branch.

## Decision Log

- Spec review, round 1: the three findings are accepted, none rejected. An
  error of `DefaultBaseBranch` reads as "no base branch" ("The closest
  branch"); `%(refname)` and the `HEAD` / `zf/*` exclusions are in "Left to
  the builder"; the missing cases are in "Tests".
- Plan review, round 1: one finding reaches the spec. A remote branch named
  as the current branch stays out of the source list (Behaviour 2), as
  `collectSources` does today; two closest-branch cases and the empty lists
  are added to "Tests".
