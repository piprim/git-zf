# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build & Install

```bash
make                   # build ./bin/git-zf binary
make install           # go install into Go's bin directory, no root; warns if an older git-zf shadows it
./bin/git-zf install   # copies the binary to $(git --exec-path), with sudo where that is root-owned
```

The Makefile builds for the host platform (`go build` defaults). Version info is injected via ldflags from `git describe` and `git log`.

## Running & Testing

```bash
mise exec -- go test ./...                    # run all tests
mise exec -- go test ./commit/... -run TestX  # run a single test
mise exec -- go build -o ./bin/git-zf .      # manual build
./bin/git-zf -d               # run with debug logging, printed to stdout
```

#### Testing the close flow

The close flow is end-to-end tested in `cmd/issue/close_e2e_test.go`. Tests
construct a real on-disk repo, a seeded branch chain, and the in-process
tracker fake at `tracker/fake/`, then drive the flow with a `scriptedPrompter`
that returns canned answers instead of opening huh forms.

To exercise just the close-flow tests:

    mise exec -- go test ./cmd/issue/... -run "^TestClose_" -v

`issue close <id>` filters the candidates by the issue (`TestClose_ByID`,
`TestCloseCmd_ByID`); `issue abandon [<id>]` closes a repository issue without
a merge (`TestRunAbandon`, `TestAbandonCmd`).

When adding a new merge strategy or changing the merge/record/tracker
sequencing, add a corresponding E2E test alongside the existing happy-path
and failure-mode tests.

Worktree-held branches are covered by `newWorktreeCloseRig` in the same file
(feature branch checked out in a linked worktree). The engine-level worktree
cases live in `cmd/mergeflow/mergeflow_worktree_test.go` (`newWorktreeRig`).

    mise exec -- go test ./cmd/issue/... -run "^TestClose_Worktree" -v
    mise exec -- go test ./cmd/mergeflow/... -run "Worktree" -v

### Testing the start flow

The issue-start flow (used by `issue start`, `branch new` and `s` in
`issue list`) is end-to-end tested in `cmd/issue/start_e2e_test.go`,
`start_record_e2e_test.go`, `start_row_e2e_test.go` and
`start_id_e2e_test.go`. The pattern mirrors
the close-flow tests: a real on-disk repo, the fake tracker at
`tracker/fake/`, and a `scriptedStartPrompter` that returns canned answers
for every form. `branch new` (`RunIssueStart`) opens the manual form at
once, whatever the repository holds: it creates a branch, never picks an
issue. The branch needs an ID for its first segment: a typed one is used
as is (an issue living where git-zf does not look, no record), an empty one
is minted by filing a repo issue.
`issue start <id>` resolves the ID after a fetch (`issueflow.StartID`; only
an unknown ID reconciles with the mirror, and an ID nothing knows opens the
manual form with it filled in) and `issue start` without an ID is `issue
list`, no sync, whose `s` starts the row under the cursor
(`issueflow.StartRow`; a test lists the rows with `rowOf`).

To exercise just the start-flow tests:

    mise exec -- go test ./cmd/issue/... -run "^TestRunIssueStart_|^TestStartRow_|^TestStartID_|^TestStartCmd_" -v

The question that creates the branch or the worktree answers an
`issueflow.ConfirmAnswer`: `e` (`ConfirmEdit`) opens
`StartPrompter.EditBranchSlug` on the branch's slug. `createFlow` owns the
loop (`confirmBranch`: conflict check, question, edit) and `editBranch` the
rule: an input left or slugging to the same slug gives the same branch, its
conflict variant included, and no second conflict check; any other gives
`Branch.WithSlug` with the flag's variant and goes back to
`ResolveBranchConflict`. After each call that may open a form the loop reads
`ctx.Err()` before the call's results. The terminal part is
`tui.EditConfirmBranch` / `EditConfirmWorktree` (`tui/edit_confirm.go`) and
`tui.BranchSlugInput`; `editConfirmResult` reads a done context first, and a
failed program is an error, never the default yes. The scripted prompter
answers from `Confirms` (a queue; empty, the bool fields) and `Slugs`, and
its `OnConflict` sees the branch the check is given (`ConflictSeen`).

    mise exec -- go test ./cmd/issue/... -run "^TestRunIssueStart_EditName_" -v
    mise exec -- go test ./tui/... -run "TestEditConfirm|TestConfirmFormHeight|TestBranchSlugInput" -v
    mise exec -- go test ./branch/... ./cmd/issueflow/... -run "TestWithSlug|TestRebuildVariantBranch" -v

`issueflow.BuildStartDeps` takes the client its command opened.
`IssueStartFlags.Tracker` is false for `branch new`, which never asks the
tracker, and true for `issue start` and `issue list`. When adding a toggle, confirm or picker form, extend
`StartPrompter` and add a matching E2E test alongside the existing
happy-path and failure-mode tests.

`git.Client.CreateWorktree` (`git/worktree.go`) is the only place a worktree
is created. After `git worktree add` it excludes an in-repo worktree
directory, then `initSubmodules` runs `git submodule update --init
--recursive` when the new worktree (not the main tree) holds a
`.gitmodules`. A failure there is a warning on Err with the command to
retry, never an error: the branch exists and must still be recorded.
`TestCreateWorktree_Submodules` (`git/worktree_test.go`) is not parallel: it
sets `protocol.file.allow=always` with `t.Setenv` to clone a local submodule.

    mise exec -- go test ./git/... -run "TestCreateWorktree" -v

A merge moves the commit recorded for a submodule and leaves its checkout
behind: `mergeflow.Run` ends with `git.Client.UpdateMovedSubmodules`, which
updates the submodules whose gitlink differs between the HEAD before the merge
and the one after, and no other, in the target's tree and in the source's
worktree (`TestRun_UpdatesMovedSubmodules`, `_SourceWorktree`). The target's tip
before the merge is compared too: with `submodule.recurse` the checkout of the
target rewinds the submodules and the merge does not recurse
(`_RecursingCheckout`).
`git.Client.RemoveWorktree` is the only place a worktree is removed. git
refuses one holding submodules, so it is removed with `--force`, but only
after `submoduleWorktreeSafe`: no modified or untracked file, no submodule
commit that is on no remote (the submodules of a worktree are stored in that
worktree alone). Otherwise it returns `git.ErrWorktreeHoldsWork`, for which
`mergeflow.removeHint` does not offer `--force`. Both tests set
`protocol.file.allow` and are not parallel.

    mise exec -- go test ./git/... -run "TestRemoveWorktree" -v
    mise exec -- go test ./cmd/mergeflow/... -run "TestRun_UpdatesMovedSubmodules|TestRemoveHint" -v

### Testing the prune flow

The branch-prune flow is end-to-end tested in `cmd/branch/prune_e2e_test.go`.
Tests construct a real on-disk repo + seeded branch chains, then drive the flow
with a `scriptedPrunePrompter` (canned confirm responses) or
`autoConfirmPrunePrompter` (mirrors `--yes`). `newPruneRigWithOrigin` adds a
remote, for the rules that depend on it (a branch still on the remote, an
unreachable remote).

To exercise just the prune-flow tests:

    mise exec -- go test ./cmd/branch/... -run "^TestRunPrune_" -v

`git.Client.DefaultBaseBranch` returns `branch.base` when it is configured:
`cmdutil.NewClient` pins it with `SetBaseBranch`, as it pins the remote. A
test that builds its client with `git.NewClientAt` gets the detected base.

    mise exec -- go test ./git/... -run "TestDefaultBaseBranch" -v
    mise exec -- go test ./cmd/... -run "ConfiguredBase|^TestRunBranchAction" -v

For non-interactive use (CI, cron), pass `--yes` to skip the confirmation
prompt:

    git zf branch prune --yes

`branch close <branch-name>` (one branch, no confirmation) is tested in
`cmd/branch/close_e2e_test.go` on the same rig:

    mise exec -- go test ./cmd/branch/... -run "^TestRunCloseBranch|^TestCloseCmd" -v


### Testing the repo issues

Issues stored in the repository (`refs/zf/issues/*`) are tested at three
levels, all on real on-disk repos:

- `issue/record_test.go` — the fold (pure, no git).
- `git/issue_ref_test.go`, `git/issue_ref_sync_test.go` — plumbing: write and
  read a chain, fetch into `refs/remotes/<remote>/zf/issues/*`, reconcile, push.
- `issue/repo_test.go` — the glue (`Create`, `Append`, `Load`, `Resolve`,
  `Sync`), including two clones diverging and merging.
- `cmd/issue/record_e2e_test.go`, `record_ops_e2e_test.go` — the `new`, `show`,
  `edit`, `comment`, `label`, `sync` and `abandon [<id>]` commands, driven by a
  `scriptedRecordPrompter` on a `recordRig` (`newRecordRig(t, user, origin)`;
  pass `newBareOrigin(t)` to two rigs to get two clones of one remote).

    mise exec -- go test ./issue/... ./git/... -run "TestFold|TestIssueRef_|TestPushFetchSync" -v
    mise exec -- go test ./cmd/issue/... -run "^TestRun(New|Show|Edit|Comment|Label|Sync|Abandon)|^TestAbandonCmd" -v

The start, close and list integrations live next to their flows:
`start_record_e2e_test.go`, `close_record_e2e_test.go`, `list_record_test.go`.

When adding an op type, add its constant and its `Fold` case in
`issue/record.go` with a table case in `TestFold`. Unknown types must keep
being skipped: an older binary reads refs written by a newer one.

### Testing the tracker mirror

With `[issue-tracker] mirror = true`, the repo issues are mirrored with one
tracker project (`issue.Mirror`, `issue/mirror.go`). It is tested at four
levels, on real on-disk repos and the fake tracker:

- `issue/record_test.go` — `TestFold_Tracker`: the link and the tracker state.
- `git/chain_ref_test.go` — `TestChainRef_FixedRoot`: the deterministic root,
  pinned by a golden hash.
- `issue/mirror_test.go` — `Reconcile`: import, export, the eight rows of the
  state table (`TestReconcile_StateTable`), two clones importing offline.
- `issue/mirror_test.go` — the content: `TestReconcile_TitleAndDescription`,
  `TestReconcile_Labels`, `TestReconcile_LabelRuleRejection`,
  `TestReconcile_Comments`, `TestReconcile_StatusIsLabel`, `TestSyncOne`.
- `cmd/issue/mirror_e2e_test.go`, `close_mirror_e2e_test.go` — the commands.

    mise exec -- go test ./issue/... -run "TestReconcile|TestFold_Tracker|TestResolve_TrackerNumber" -v
    mise exec -- go test ./git/... -run "TestChainRef_FixedRoot" -v
    mise exec -- go test ./cmd/issue/... -run "^TestMirror|^TestClose_Mirror" -v
    mise exec -- go test ./issue/... -run "TestReconcile_(TitleAndDescription|Labels|LabelRuleRejection|Comments|StatusIsLabel)|TestSyncOne" -v
    mise exec -- go test ./cmd/issue/... -run "^TestMirror_(Edit|Comment|LabelPicker)|^TestClose_Mirror_StatusIsLabel" -v

The fake tracker is stateful for these calls: `CreateIssue` lists the issue,
`SetIssueOpen` / `CloseIssue` / `ReopenIssue` move it in and out of the open
listing. Use `CloseIssue` for "someone closed it in the tracker's UI": it is
not recorded in `RecordedOpens`.

`issue new` proposes to assign the issue to its creator (`--assign` without
the form): an `assign` op holding the git identity, shown by `issue show`.
The mirror's export then calls `AssignToMe` for a record assigned to the
clone's own identity (the fake: `RecordedAssigns`, `AssignErr`), and nowhere
else. When run interactively (`issue new` with no flags or `n` in `issue
list`), it then asks whether to start work on the issue right away
(`recordPrompter.ConfirmStart`, default no) and runs `issueflow.StartRow` on
yes (`runNewWithStart`, `TestRunNew_ProposeStart`,
`TestMirror_NewStartUsesTrackerNumber`).

    mise exec -- go test ./issue/... -run "TestFold_Assign|TestCreate_Assign|TestReconcile_ExportAssign" -v
    mise exec -- go test ./tracker/... -run "AssignToMe" -v
    mise exec -- go test ./cmd/issue/... -run "^TestRunNew_Assign|^TestNewCmd_Assign|^TestMirror_NewAssigns|^TestRunNew_ProposeStart|^TestMirror_NewStart" -v

`issue show` prints who opened an issue (`Record.Author`: the tracker's user
for an issue born in the tracker, the create op's git identity otherwise) and
who works on it (`Record.AssignedTo()`: the tracker's assignees, else the
local `assign` identity); `issue list` shows the first assignee, cut to 8
runes, in its `Assigned` column (`issue.AssignedCell`). The adapters report
`tracker.Issue.Author` and `Assignees`, and the mirror keeps them in the
`tracker_seen` snapshot, assignees in the tracker's order: `sameSnapshot`
comparing them is the whole backfill, so never make `contentSettled`,
`recordSettled` or `pullComments` look at them. The fake needs no knob: set
the fields on the issue, or through `Edit` for a reassignment in the web UI.

    mise exec -- go test ./tracker/... -run "AuthorAndAssignees" -v
    mise exec -- go test ./issue/... -run "TestFold_AuthorAndAssignees|TestReconcile_AuthorAndAssignees|TestAssignedCell|TestRecordRow_Assignee" -v
    mise exec -- go test ./cmd/issue/... -run "AuthorAndAssignee|TestBuildRows_TrackerAndRepository" -v

`m` (mine) in `issue list` reads `Row.AssignedToMe`. With the mirror on the
list never asks the tracker: `Reconcile` keeps the name the tracker's
assignees give the user in the clone's config (`zf.tracker-user`,
`git.Client.TrackerUser`; `rememberUser` asks `tracker.Tracker.CurrentUser`,
the fake's `User` and `UserErr`) and `mergeRepoIssues` compares it, and the git identity for an
issue assigned locally, with `Record.AssignedTo()` (`assignedToMe`).

    mise exec -- go test ./tracker/... -run "CurrentUser" -v
    mise exec -- go test ./git/... ./issue/... -run "TestTrackerUser|TestReconcile_TrackerUser" -v
    mise exec -- go test ./cmd/issue/... -run "^TestMirror_ListAssignedToMe" -v

The fake's `Edit` and `WebComment` play the tracker's web UI (not recorded, the
issue's `UpdatedAt` moves); `StatusIsLabel` makes it behave like Redmine. A
reconcile runs state, content, state again, then writes `tracker_seen`; a
`SetLabels` that returns `tracker.ErrLabelRule` makes the record take the
tracker's labels back, any other error keeps the local change.

`importRootTemplate` (`issue/mirror.go`) is frozen: the ID of every imported
issue is the hash of a commit holding those bytes. Never edit it; if
`TestChainRef_FixedRoot` fails on the golden hash, the code is wrong. Only
`issue sync` (`r` in the table), the `issue start` picker (it has no `r`)
and the commands that create an issue or change its state reconcile;
`issue list` and any read-only command must not: the repo issues are the
mirror. `issue list` does not fetch either (`issueflow.ListRows` is local
work; `r` syncs): a picker that must be fresh fetches before calling it, as
`RunIssueStart` does. `Mirror.Labels` asks the tracker for its labels once
per process (a reconcile forgets them).

`issue.List` reads every issue with `ReadAllChains` (three git processes) and
`issue.PushAll` pushes many issues in one `git push` (`PushChainRefs`); a loop
of `Load` or `Push` over many issues is the thing to avoid.

    mise exec -- go test ./git/... -run "TestPushChainRefs" -v
    mise exec -- go test ./issue/... -run "TestPushAll|TestList_" -v

### Testing the branch chains

Tracked branches live in the repository (`refs/zf/branches/<slug>`, one chain
per issue): there is no local database. They share the chain plumbing of the
issues and reviews (`git.BranchRefs`) and are tested at the same levels:

- `branch/record_test.go` — the fold (pure, no git): `TestFold`, `TestRows`.
- `git/chain_ref_test.go` — `ReadAllChains` (every chain in three git
  processes), the leased delete of a legacy blob.
- `branch/repo_test.go` — `Start`, `SetStatus`, `Load`, `List`, `Find`, `Sync`,
  two clones starting variants offline, legacy blobs.
- the start, close, prune and review E2E suites — the commands.

    mise exec -- go test ./branch/... -v
    mise exec -- go test ./git/... -run "TestChainRef_ReadAllChains|TestChainRef_DeleteLease" -v

Seed a tracked branch in a test with `branchtest.Seed` (never by writing refs by
hand); `branchtest.Amend` fills the parent, tracker type or issue ID of a branch
a rig already seeded; `branchtest.SeedAs` seeds a branch whose name does not
hold its slug (a plain branch tracked under its own name). A git client caches
its remote name: add the remote before the first seed.

`branch.Bound` (`branch/record.go`, `TestBound`) is the one rule for the
record that binds a branch name: an entry in progress first, whichever chain
holds it; else the first entry, except that a merged entry never binds a name
that is not a git-zf branch name (`spike` is used again). `branch.Find` reads a
git-zf name on the chain of its issue and gives any other name to `List` then
`Bound`; `TableRows` and the home screen's `branchIssue` go through `Bound`
too. A reader of "the issue of this plain branch" calls one of those, never
its own scan.

    mise exec -- go test ./branch/... -run "TestBound|TestFind_PlainName|TestTableRows_PlainNames" -v
    mise exec -- go test ./cmd/ -run "^TestBranchIssue" -v

When adding a branch op type, add its constant and its case in `apply`
(`branch/record.go`) with a table case in `TestFold`. Unknown types must keep
being skipped. A command that offers a choice of in-progress branches calls
`branch.Fetch` first; `commit` never does: its hint reads the name of a
git-zf branch, and `branch.Find` for a free name, which gives a hint only when
tracked in progress (`issueHintFromClient`, `plainBranchState`).

### Testing the review chains

Reviews stored in the repository (`refs/zf/reviews/*`) share the chain plumbing
of the issues (`git/chain_ref.go`, `git/chain_ref_sync.go`, parameterized by
`git.IssueRefs` / `git.ReviewRefs`) and are tested at the same levels:

- `internal/chain/chain_test.go` — the op ordering the three folds use.
- `internal/chain/glue_test.go` — `Encode`, `Decode`, `Family.Read`: the glue
  the families share between a fold and the git plumbing.
- `review/record_test.go` — the fold (pure, no git), including the concurrent
  cases.
- `git/chain_ref_test.go` — the review namespace, tracking refs under
  `refs/remotes/<remote>/zf/`, legacy blob refs.
- `review/repo_test.go` — `Append`, `Load`, `List`, `Sync`, two clones
  approving offline.
- `cmd/review/*_e2e_test.go` — the commands (`request_e2e_test.go`,
  `start_e2e_test.go`, `decision_e2e_test.go` for approve and reject,
  `cancel_e2e_test.go`, `sync_e2e_test.go`, `chain_e2e_test.go`).
- `cmd/issueflow/reviewed_test.go` and `cmd/issue/close_rule_a_e2e_test.go`,
  `close_remote_e2e_test.go`, `^TestClose_SignedGate` /
  `^TestClose_ReviewPreflight` in `close_e2e_test.go` — the review at close.

    mise exec -- go test ./internal/chain/... ./review/... -v
    mise exec -- go test ./git/... -run "TestChainRef|TestCommitSignature" -v
    mise exec -- go test ./cmd/review/... -run "^TestReview(Request|Start|Approve|Reject|Cancel|Sync)" -v
    mise exec -- go test ./cmd/issueflow/... -run "TestReviewedBranch|TestApprovedCommit|TestCheckApprovedTip" -v
    mise exec -- go test ./cmd/issue/... -run "^TestClose_(RuleA|Remote|SignedGate|ReviewPreflight|Variant_)" -v

The review happens on the feature branch: there is no `<ID>@review` branch,
no lock and no hook. `review request` records the branch and the commit
submitted, `review start` checks the branch out and brings it to the remote
one, `review approve` records the commit approved (`approved_sha`, the
branch's tip, which must be on the remote). `issue close` then applies three
checks before any merge (`cmd/issue/close.go`, `close_remote.go`):

- the fetch itself: a remote that does not answer stops the close with
  `ErrRemoteUnreachable`, whatever the strategy (`TestClose_Remote_Unreachable`).
- `checkRemoteBranch`: after a fetch, a remote branch holding commits the
  local one lacks stops the close with `ErrRemoteMoved`, whether the user
  took them (fast-forward or merge) or not; the close is run again.
  A diverged remote branch that was rewritten (`issueflow.RewrittenRemote`, read from
  the reflog of the tracking ref with `git.Client.RefLog`) is never merged:
  the close stops without a question and prints the command to follow it
  (`TestClose_Remote_Rewr`).
- `reviewPreflight`: only for the branch the review names
  (`issueflow.ReviewedBranch`; a variant is not gated). In review → refused;
  approved → the local tip must be the approved commit
  (`issueflow.ApprovedCommit`, `CheckApprovedTip` and their sentinels), and
  with `require-signed` one approval of that commit must be verified.

A request carries the requesting clone's `require-signed`
(`Op.RequireSigned`, `require_signed` in op.json, absent when off) and the
fold keeps it on the round (`State.RequireSigned`): `recordReviewDecision`
signs an approval when the reviewer's config or the round asks for it. Of two
concurrent requests the stricter wins, whichever sorts first. `issue close`
reads its own clone's setting alone.

    mise exec -- go test ./review/... ./cmd/review/... -run "TestFold|TestDecodeOp|RequireSigned|RequiresSigned" -v

A forced push of the reviewed branch during a round: `errNotOnRemote`
(`cmd/review/start.go`) is the one refusal of `startNeed` and
`checkApprovable` when the remote branch does not hold `FeatureSHA` (not
pushed, or rewritten; a remote that dropped it is *behind* the reviewer's
copy, so the check runs before the behind/diverged test). When it still holds
it, `followRewritten` (`issueflow.RewrittenRemote`) replaces the `git merge`
advice of `bringLocal` and `checkApprovable` by `git checkout -B` or `git
rebase --onto`. It is asked only for a local branch diverged from the remote
one or ahead of it (`needWarnDiverged`, `needAhead`): a branch contained in
the remote one reads as an old copy.

    mise exec -- go test ./cmd/review/... -run "Rewritten" -v

A request may name a branch tracked under a free name: `reviewedBranch`
(`review/record.go`) keeps any ref-safe name that is not a git-zf branch name
of another issue (`HEAD`, `@`, an empty path segment are refused). An older
binary reads such a request as naming no branch and falls back to the issue's
tracked one. `issue close` needs nothing for such a branch (its candidates and
its gate come from the chains); `branch merge` refuses one tracked in progress
(`fetchForMerge` fetches the branch chains for that: the name does not say it)
and `issueflow.PullRequestDraftFor` prefills from its record only then; a
sub-issue started from one records it as its parent (`resolveParentSlug`).

    mise exec -- go test ./cmd/issue/... -run "^TestClose_PlainNamedBranch" -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunMerge_RefusesIssueBranchSource" -v
    mise exec -- go test ./cmd/issueflow/... -run "^TestPullRequestDraftFor" -v

`review cancel` closes an open review without a decision
(`issueflow.CloseReview`, the one step that closes a review outside a merge).
On a round still in review it writes a reject op before the close op, never the
close alone: `apply` ignores a request on top of `in_review` as a duplicate,
closed or not, so the review could not be requested again.

`issueflow.ReviewOfBranch` returns the open review that ends with a branch
that ended outside a merge: the one whose request names that branch (a
variant takes no review with it), or, for a request that recorded no branch,
the review of the issue once no other branch of it is in progress.
`closeReviews` (`cmd/branch/review_close.go`) syncs the reviews once, then
closes it with `CloseReview` for every branch `executePrune`,
`runPruneTracker` or `closeRecord` just recorded as merged or closed; a
failure is a warning, the branch is recorded already. A branch prune found
merged keeps its review open when the commit the review covers is not in
the base (`reviewLanded`: a stale local branch is "merged" too).

    mise exec -- go test ./cmd/issueflow/... -run "TestReviewOfBranch" -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunCloseBranch_Review|^TestRunPrune_(ClosesReviews|DryRun_KeepsReviews|StaleBranchKeepsReview|MergedVariantOfAReviewedBranch)|^TestPruneTracker_Reviews" -v

`review guard` and `review guard-commit` are hidden commands that do
nothing: the hooks of an older `git zf init` still call them. `git zf init`
installs no hook and deletes those three scripts when a hook file still
holds one unchanged (`retiredHooks`, `cmd/init/init.go`).

    mise exec -- go test ./cmd/init/... -v
    mise exec -- go test ./cmd/review/... -run "^TestReviewGuard" -v

Seed a review in another package's test with `reviewtest.Seed` (never by
writing refs by hand). Tests that sign use `gittest.SSHSigner`, which skips
when `ssh-keygen` is missing.

When adding a review op type, add its constant and its case in `apply`
(`review/record.go`) with a table case in `TestFold`. Unknown types must keep
being skipped.

### Testing the log view

`git zf log` runs one of the log commands of `[log]` (`config.LogConfig`,
`config/log.go`: a shell line split with shlex, validated in `normalize`) in a
bubbletea list (`tui.LogModel`): enter shows the commit's stat and patch
(`git.ShowCommit`) in a dialog that scrolls both ways, `/` filters the lines
like the issue table does, 1-9 and `c` switch the command (`LogActions.Load`).
Without a TTY on stdout the default command is printed as `git log` would
(`git.PrintLog`). Arguments after `--` reach `git log`.

    mise exec -- go test ./config/... -run "TestLoad_Log|TestLogCmd" -v
    mise exec -- go test ./git/... -run "TestLog|TestShowCommit|TestPrintLog" -v
    mise exec -- go test ./tui/... -run "TestCommitHash|TestLogModel" -v
    mise exec -- go test ./cmd/log/... -v

The hash of a graph line is read by `commitHash` (`tui/log.go`) after
stripping colors; a graph-only line (`|/`) has none and enter ignores it, so a
command's format must start with the hash. In the dialog `/` searches as
`less` does (`tui/log_search.go`, `TestHighlight`, `TestLogModel_Search`):
matches in reverse video (the current one in yellow, `currentOn`), `n` next,
`p`/`N` previous, `/` again edits the last search. `y` copies the commit, or
in the list the line from its hash on, through OSC 52 (`copyClipboard`,
`plainCommit`, `plainLine`: no colors, no graph; `TestLogModel_Copy`). The built-in commands live in
`config/default.toml`; a user `[[log.cmds]]` array replaces them wholesale.

`L` on a merge at the tip of a local branch replaces it by one commit holding
its tree (`git.LinearizePlan`, `LinearizeMerge`, `PushLinearized` in
`git/linearize.go`): the plan fetches the branch's remote and refuses a merge
under the tip or an upstream that moved; the push that follows is leased on the
hash the plan fetched. The view runs each step as a `tea.Cmd` and asks y/n in
the hint (`LogActions.Plan`, `tui.Linearization`); `cmd/log.planLinearize`
words the questions.

    mise exec -- go test ./git/... -run "TestLinearize" -v
    mise exec -- go test ./tui/... -run "TestLogModel_Linearize" -v
    mise exec -- go test ./cmd/log/... -run "TestPlanLinearize" -v

### Testing the menus

`git zf` (no subcommand) opens the home screen (`runHome`, `cmd/home.go`): a
header read from the repository, then the commands of `rootMenu` with a key
each (`homeKeys`) and a hint. `gatherHome` (`cmd/home_data.go`) reads it on
every display, with a fresh client, from one `git.Client.Status` (`git status
--porcelain=v2 --branch`) and one `List` of each chain family: local work
only, never the tracker, no `Load` or `branch.Find`. The screen is
`tui.NewHomeModel` (`tui/home.go`), which ends with a `tui.HomePick`; the
loop talks to it through `homePrompter`, scripted in the tests. `s` is a mode
of the model (the files as `tui.StatusPanel` groups them), `r` is
`refreshHome`: the quiet fetches (`git.Client.FetchQuiet`, `issue.FetchQuiet`,
`branch.FetchQuiet`, `review.FetchQuiet`) and one warning line when the
remote is down. On the home menu Esc does nothing and q quits. No TTY on
stdin → the help alone, checked before the repository; a TTY outside a
repository → `not a git repository` on stderr, then the help.

    mise exec -- go test ./git/... -run "TestParseBranchHeaders|TestStatus$|FetchQuiet" -v
    mise exec -- go test ./tui/... -run "TestCountStatus|TestHomeModel" -v
    mise exec -- go test ./cmd/ -run "^TestRunHome|TestGatherHome|TestHomeEntries|TestRefreshHome|^TestGetRootCmd_menu" -v
    mise exec -- go test ./issue/... ./branch/... ./review/... -run "FetchQuiet" -v

Every command returns to the home screen: the issue table, the branch table
and the log close on q, and on Esc once nothing is left to dismiss (an armed
`a` / `D`, then an applied `/` filter: `updateEsc`, `tui/esc_test.go`).

    mise exec -- go test ./tui/... -run "_Esc" -v

`git zf review` opens an action menu built on `cmdutil.RunMenu`
(`cmd/cmdutil/menu.go`): it takes the parent command, a title, the ordered
subcommands to offer, and a `MenuPrompter`, and shows the menu again after
each action until Esc. The picked subcommand runs as itself (`sub.RunE(sub,
nil)` after `SetContext`): its flags are at their defaults, so it runs
interactively; `cmdutil.RunSub`, which the home screen shares, ignores a
form left with Esc and prints any other error as `error: <name>: <err>`. No
TTY on stdin → the group's help is printed.

    mise exec -- go test ./cmd/cmdutil/... -run "^TestRunMenu|^TestMenuOptions" -v
    mise exec -- go test ./cmd/review/... -run "^TestReviewRootCmd" -v

To add an entry, append the subcommand to `rootMenu` (`cmd/root.go`) with its
key in `homeKeys`, or to `Review.menuSubs` (`cmd/review/review.go`), and
extend the matching test.
`git zf branch` has no menu either: it opens the branch table (see "Testing
the branch table"). `git zf issue` has no
menu: it runs `issue list` (`TestIssueRootCmd_ListsByDefault`), whose table
prints to stdout when stdin is not a terminal. Enter opens a per-row menu
(`issueMenuEntries`, `TestIssueMenuEntries`, `TestIssueTable_Menu`), and the
keys `s`, `n`, `c` (the merge flow of `issue close <id>`), `a` (pressed
twice: an abandon has no undo), `l` and `r` stay as shortcuts: the menu and
the keys quit the table with a `tui.IssuePick` (`TestIssueTable_ActionKeys`),
comment and edit included (`tui.IssuePickComment`, `tui.IssuePickEdit`: `e`,
also in the show dialog, which the table then reopens on:
`IssueTableOptions.Show`);
`listAction` (`cmd/issue/list.go`, `TestListAction`) runs the command behind
the pick with the terminal free and the list loop reopens the table from
`tui.IssueTableState`. To add a
key, add its `IssuePick`, its case in `updateNormal` and in `listAction`. The
forms a key opens are built with `tui.Form`, never `huh.NewForm`: esc aborts
them (huh's default is ctrl+c alone) and `listAction` reopens the table on
`huh.ErrUserAborted`, `s` included. A
command binds its flags to variables where it defines them (`StringVar`,
`BoolVar`, `cmdutil.AddPushFlags`), and never reads by name a flag another
command defines: each bound flag
has a test that runs the real command (`Test*Cmd_*Flag*`, through a prompter
field of the group such as `Review.prompter` when a form is in the way).

    mise exec -- go test ./cmd/... -run "Cmd_.*Flag|TestPrCmd_YesRefused|TestReviewCmd_Track" -v

### Testing the branch table

`git zf branch` opens a table of every local branch (`branch.TableRows`,
`tui.BranchTableModel`): S/T/R filter, enter opens a per-row menu
(`menuEntriesFor`, `cmd/branch/table.go`), the keys `C`, `c`, `m`, `u`, `a`
(twice), `t`, `l`, `D` (twice) act on the row directly (`keyActions`,
`offersKey`, `runKey`, `TestBranchTable_ActionKeys`; `m` on the current
row is `actionMergeInto`: `d.merge` with `BranchMenuPrompter.PickTarget` as
its target picker, no checkout; on any other row the picker is nil and the
target is the current branch), and `runBranchAction`
runs the entry with the terminal free, as `listAction` does for the issue
table. After an action `runBranchTable` calls `tui.DiscardInput`
(`tui/discard_linux.go`, `TestDiscardInput`): the keys typed while the action
had the terminal are dropped before the table reopens. The actions of other
command groups are lent by the root: `branch.Actions` (`CloseIssue`, `Log`),
filled by `branchActions` in `cmd/root.go` and wired by `tableDepsFor`
(`cmd/branch/actions.go`) into `tableDeps` funcs; a nil func removes its
entry, and each close gets its own streams (`cmdutil.IOForCmd`). A record in
progress whose branch is nowhere in the clone is a `NoBranch` row (marked
`∅`, abandon alone): the table shows every branch the home screen counts. A remote-only row
recorded in progress is listed without `R` and offers abandon; `D` on a
remote-only row deletes the branch on the remote after
`ConfirmDeleteRemote` and closes a record in progress (`deleteRemoteBranch`, `closeRecord`).
`git.Client.Fetch` prunes (`git/merge.go`): the tracking ref of a branch deleted on
the remote goes, and a negative refspec keeps `--prune` off the chains'
tracking refs (`refs/remotes/<remote>/zf/*`, `TestFetchQuiet`).
`issueflow.TrackPlain` (`cmd/issueflow/track.go`) renames a
free-named branch to `<id>@<type>@<slug>` after the `branch new` form, except
one that is on the remote: it keeps its name and is recorded under it (a
rename would leave the old name there; it asks the remote by exact name with
`LsRemoteBranches`; when the remote does not answer, a branch with a
remote-tracking ref is tracked in place and any other is refused: `onRemote`). The form opens with the leading issue
ID of the name (`issueflow.ExtractIssueID`), and an ID holding `/`, `@` or a
space is refused before anything is written. A name already bound opens no
form (in progress: nothing; closed: reopened). `issueflow.Track` is the one
entry of `t` in the table and of `review track` (registered by the root under
`issue` and `branch` too): a git-zf name is recorded for its issue, any other
goes to `TrackPlain`, which is `ErrNotTrackable` without a prompter for a name
nothing binds (`runTrack` with a nil prompter, no terminal on stdin, words it
as the naming error); a bound name needs none. A detached HEAD (the branch name `HEAD`) is refused by
`runTrack` and by `TrackPlain` before anything is asked (`TestReviewTrack_DetachedHead`).

    mise exec -- go test ./branch/... -run "TestTableRows" -v
    mise exec -- go test ./tui/... -run "TestBranchTable_|TestRelativeTime" -v
    mise exec -- go test ./cmd/branch/... -run "^TestMenuEntriesFor|^TestKeyActions|^TestOffersKey|^TestRunBranchAction|^TestRunMenu|^TestRunKey|^TestRunBranchTable_|^TestTrackPlain|^TestTableDepsFor" -v
    mise exec -- go test ./cmd/ -run "^TestBranchActions|^TestGetRootCmd_LendsBranchActions|^TestTrackCmd_ThreeGroups" -v
    mise exec -- go test ./cmd/issueflow/... -run "^TestTrack$" -v
    mise exec -- go test ./cmd/review/... -run "^TestReviewTrack_(PlainBranch|DetachedHead)" -v
    mise exec -- go test ./cmd/issue/... -run "^TestClose_ByBranchName" -v
    mise exec -- go test ./cmd/log/... -run "TestRunLog_Branch|TestWithoutAllRefs" -v

### Testing the merge flow

The shared merge engine (`cmd/mergeflow`) is unit-tested in
`cmd/mergeflow/mergeflow_test.go` (real on-disk repo, scripted
`mergeflow.Prompter`, one path per strategy plus conflict / abort / materialized
rollback). The `branch merge` command is end-to-end tested in
`cmd/branch/merge_e2e_test.go` with a `scriptedMergePrompter`.

    mise exec -- go test ./cmd/mergeflow/... -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunMerge_" -v

`branch merge` fetches before it asks anything (`fetchForMerge`, in `runMerge`
and in `runMergeSource` for `m` in the table) and stops with
`ErrRemoteUnreachable` when the remote does not answer, as `issue close` does
(`TestRunMerge_UnreachableRemote`). `checkSourceRemote` then refuses a source
behind or diverged from its remote branch with `ErrRemoteMoved` and prints the
command to take the commits, with no offer (`TestRunMerge_SourceBehindRemote`). A table reuses its client across actions:
`runBranchTable` and `listAction` call `git.Client.RetryRemote` before each one.

The three entries (`branch merge`, `m` on the current row, `m` on another
row) fetch exactly once, then run one sequence, `mergeSource`
(`cmd/branch/merge.go`): `checkSource` (the two refusals of an issue branch,
`checkSourceRemote`), `targetFor`, `mergeFetched`. `branch merge` picks the
source between the fetch and that sequence (`collectSources`: the local
branches newest first, then the remote-only ones; a single local branch and
the remote branch named as the current one are left out). The target comes
from `mergeDeps.pickTarget`: nil means the current branch and no question
(`m` on another row); `runMerge` sets `MergePrompter.PickTarget`, the table
`BranchMenuPrompter.PickTarget`, both served by `pickTargetForm`. The command
checks nothing out: it hands the target to `mergeflow.Run`, which checks it
out after `ConfirmMerge`, so a refusal, a declined confirm or Esc leaves the
user on their branch (`TestRunMerge_StaysPut`, `_SourceRefused_NoTargetAsked`,
`_IntoAnotherTarget`). A picker is never given a cursor that is not in its
list (`_OrphanCurrentBranch`).

The lists and the target's starting cursor are read in `git/branch_order.go`:
`LocalBranchesByDate`, `RemoteBranchesByDate` and `ClosestBranch`, asked only
when the branch merged is the current one. It reads `%(refname)` and
`%(ahead-behind:<hash of the source>)`, whose second number is "the source is
ahead of the branch"; an error of `DefaultBaseBranch` or a base that is not a
local branch reads as "no base branch", never as an error.

    mise exec -- go test ./git/... -run "TestClosestBranch|TestLocalBranchesByDate|TestRemoteBranchesByDate" -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunMerge_(SourceList|TargetList|IntoAnotherTarget|SourceRefused|StaysPut|OneLocal|NoLocalTarget|NoBaseToDetect|OrphanCurrentBranch|EscOnTarget)|^TestRunKey|^TestMergeCmd_Help" -v

`issue close` and `branch merge` share `cmd/mergeflow` as their merge engine.
`branch merge` REFUSES issue branches as the source (it redirects to `issue
close`). When changing the refusal or the shared engine, keep the close E2E
suite green — it is the regression net for the extraction.


### Testing the pull requests

On GitHub and Forgejo the tracker is also the forge: `tracker.PullRequests`
(`tracker/tracker.go`, discovered with `tracker.PullRequestsOf`) finds, opens
and merges a pull request. `git zf commit` and `git zf push` offer one after a push of a
feature branch (one yes/no question, `pushflow.PullRequestOffer`), `git zf
branch pr [branch]` opens one with an editable form (`cmd/branch/pr.go`;
`issueflow.OpenPullRequest` is the shared step, with `PullRequestDraftFor`
and the two forms in `cmd/issueflow/pullrequest.go`), and `issue close` / `branch merge`
merge a branch that has an open pull request on the forge
(`mergeflow.ForgeMerge`): strategy picker and confirm as today, then the
forge merges and the local base is fast-forwarded. The branch must be at the
remote's tip (`issueflow.CheckPushed`). The fake tracker plays the forge:
`PullRequests`, `RecordedPullRequests`, `RecordedMerges`, `MergeError`; wrap
it in `struct{ tracker.Tracker }{fake}` for a tracker without the capability.

    mise exec -- go test ./tracker/... -run "PullRequest" -v
    mise exec -- go test ./cmd/pushflow/... -run "PullRequest" -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunPr_|^TestPrCmd|^TestRunMerge_PullRequest" -v
    mise exec -- go test ./cmd/issueflow/... -run "TestOpenPullRequest|TestPullRequestDraftFor" -v
    mise exec -- go test ./cmd/issueflow/... -run "TestPullRequestOffer|TestForgeOf" -v
    mise exec -- go test ./cmd/mergeflow/... -run "TestRun_Forge|TestMethodOf" -v
    mise exec -- go test ./cmd/issueflow/... -run "TestCheckPushed|TestForgePullRequest" -v
    mise exec -- go test ./cmd/issue/... -run "^TestClose_PullRequest" -v

The head of a branch's pull request is `issueflow.PullRequestHead`: the bare
branch when the clone's remote is the tracker's project, `owner:branch` when
the remote is a fork of it (the remote URL's owner differs from the
project's; a path remote is never a fork). Both adapters take the head as
given: GitHub's head filter is `owner:branch`, Forgejo matches the owner of
`head.repo.full_name` and the ref. A fork's pull request is found only by
that head: asked with the bare branch, it is not the branch's. After a forge
merge from a fork the base is fetched from the upstream
(`issueflow.ForkUpstream`, `ForgeMerge.Upstream`), fast-forwarded and pushed
to the fork.

    mise exec -- go test ./cmd/issueflow/... -run "TestPullRequestHead" -v
    mise exec -- go test ./cmd/branch/... -run "^TestRunPr_FromAFork" -v

### Testing the version tag question

A push of the base branch by `commit`, `issue close` or `branch merge` offers
the next versions and pushes the picked tag with the branch, or neither. The
rules live in `git/version_tag.go`: which tag is the last version, what is
proposed, which name is refused (pure functions), then `VersionTags`,
`TagNameCheck`, `PushBranchAndTag` and `PushTagAlone`. Every push gives full
ref names (`fullRefspec`): a tag may have the branch's name, so the target is
read with `HeadBranch`, never `CurrentBranch`.

The question is `pushflow.TagOffer` on `Opts.Tag` (`cmd/pushflow/tag.go`): nil
opens no form, which is what `review`, `branch pr` and a rig that sets no
`tagForms` get. `--push` never asks and never tags. Whatever sets the push
confirm of the three commands sets the tag forms too: `commit.New`,
`mergeDepsFor`, and `closeDeps.setPushForms` for `buildCloseDeps` and
`listInfra`.

`TagOffer.Alone` offers the tag with nothing left to push, after a merge by the
forge. After such a merge the caller sets `Opts.Tag` only when
`issueflow.PullRequestHead` is the bare branch: from a fork the tag would go to
the fork, also when the fork missed the merge and its base is still to push.
`ForgeMerge.Upstream` is not that test, it is `""` too for a fork whose upstream
URL cannot be derived.

The push of a tag runs under `tui.InterruptContext`: ctrl+c cancels git and not
the process, so the tag just created is deleted. The check `TagNameCheck`
returns never asks the remote, it runs inside a form: the remote's branches are
read once before it. `gittest.SSHRemote` stands in for ssh when a test needs
the URL of a forge.

    mise exec -- go test ./git/... -run "TestLastVersion|TestNextVersions|TestTagNameError|TestVersionTags|TestTagNameCheck|TestPushBranch|TestPushTagAlone|TestPushDryRun" -v
    mise exec -- go test ./tui/... -run "TestTagSelect|TestTagName" -v
    mise exec -- go test ./cmd/pushflow/... -run "TestNewTagOffer|TestPropose_Tag" -v
    mise exec -- go test ./cmd/commit/... ./cmd/branch/... ./cmd/issue/... -run "VersionTag" -v

### Testing `git zf push`

`git zf push` (`cmd/push`) runs the push proposal of the current branch on its
own: what `commit` offers after a commit, for a commit made with plain `git
commit`. Both call `issueflow.ProposePush` (`cmd/issueflow/push.go`), which
builds the `pushflow.Opts`: the merge-into-parent line of a git-zf issue branch
(`mergeParent`), the tag offer, the pull request offer (`pullRequestOffer`,
`forgeOf`). The three questions are fields of `issueflow.PushStep`.

`pushflow.Opts.Explicit` is what the command sets and `commit` does not: the
skips `Propose` makes without a word after another action become an error (a
failing `Remote()` as it is, no remote, a dry run that fails or cannot be
read, no one to confirm) or a line (`"<branch>" is up to date with <remote>.`,
printed before the tag question). A failed dry run is reported with git's
words, never as "the remote did not answer": git does not say which failure it
was. `git.PushDryRun` wraps `ctx.Err()` when its context is done and has a
`WaitDelay`: a transport that outlives a killed git must not hold the wait.

The command checks, in this order and before the remote is asked: no argument
(`cobra.NoArgs`), a terminal on stdin or `--yes` (`Push.isTTY`, checked before
the repository is opened), a branch (`HeadBranch`), a commit on it
(`BranchExists`: an unborn branch has a name). `--yes` sets `AutoConfirm` and
`NonInteractive`: no confirm, no tag question, no pull request. `[push]
propose` does not apply. Its tag offer is `Alone`: a base branch pushed
already still gets the question. Its forms are `pushflow.NewEscConfirm` and
`NewEscTagForms`, built with `tui.Form`: Esc leaves with nothing pushed (on
the pull request question, asked after the push, it only declines), where the forms of
`commit`, `issue close` and `branch merge` (`NewHuhConfirm`, `NewHuhTagForms`)
keep "Esc does nothing", their action being done already.

The forge is built by `tracker.New` at each offer, a fresh fake no test holds:
these tests assert a pull request on the output (`Opened pull request #`) and
on the count of the form, never on `RecordedPullRequests`. The tests of
`cmd/push` `t.Chdir`: not parallel.

    mise exec -- go test ./git/... -run "TestPushDryRun" -v
    mise exec -- go test ./cmd/pushflow/... -run "TestPropose_Explicit|TestPropose_NotExplicit|TestNewEscForms" -v
    mise exec -- go test ./cmd/issueflow/... -run "TestProposePush|TestMergeParent|TestPullRequestOffer|TestForgeOf" -v
    mise exec -- go test ./cmd/push/... -v
    mise exec -- go test ./cmd/ -run "TestGatherHome_PushHint|^TestGetRootCmd_menu" -v

### Testing the sticky issue of `commit`

`git zf commit --issue <id>` refers the commits of a plain branch to one
issue: the ID is kept in the clone's own config, `branch.<name>.zf-issue`
(`git/branch_issue.go`: `BranchIssue`, `SetBranchIssue`, `UnsetBranchIssue`,
every call with `--local`, a key in `~/.gitconfig` must never be read). The
branch is read with `git.Client.HeadBranch` (`symbolic-ref`), not
`CurrentBranch`: it works on an unborn branch, gives `""` when detached and
never `heads/<name>` when a tag has the branch's name.

`issueHintFromClient` (`cmd/commit/commit.go`) reads the name once, then in
order: a git-zf branch name, a record in progress, and only then the key
(`stickyHint`, `resolvedHint`: `issue.Resolve`, the ID as typed on any
error). `commit` still never fetches. `checkIssueFlag` runs before the form
and writes nothing: it drops one leading `#`, refuses a detached HEAD, a bad
ID (`issueflow.ValidID`, a leading `-`, `#` alone, `##12`) and a branch that
belongs to an issue, and returns the errors of `HeadBranch` and
`branch.Find` that the hint swallows. `issueFlag.store` writes or unsets the
key after the form is submitted and before `client.Commit`: an aborted form
changes nothing. "Given" is `cmd.Flags().Changed("issue")`, false from the
home screen; `--issue` is not in `commitOptions`' list, so it never skips
the options page. `Commit.fillForm` is the seam that lets
`TestCommitCmd_Issue` play the form, aborted or submitted (those tests
`t.Chdir` and make real commits: not parallel).

    mise exec -- go test ./git/... -run "TestHeadBranch|TestBranchIssue" -v
    mise exec -- go test ./cmd/commit/... -run "TestIssueHintFromClient|TestIssueFlag|TestCommitCmd_Issue" -v

### Testing the AI fill of `commit`

With `[commit-message] ai-cmd` set, `ctrl+g` in the commit form pipes an
instruction, a JSON schema, the form's answers and the diff to that command
and overlays the JSON object it prints on the answers. git-zf knows no AI
tool: no tool name, flag or built-in `ai-cmd` in the code, only the three
envelope shapes `parseAIOutput` reads. No test calls a real agent: the
command under test is a `sh -c` line.

- `config/config.go` — `CommitMessageConfig.AICmd`, `AIEnabled`, `AIArgs`
  (shlex, then `{schema}` replaced in each token; no shell). Never validated
  at load: a bad value must not break another command (`config/ai_test.go`).
- `git/diff.go` — `Client.Diff(ctx, DiffOptions)`: the diff a commit with
  those toggles would record, computed live (never from the `entries`
  snapshot of the status panel), `HEAD^` for `--amend`, the empty tree for an
  unborn HEAD, `StagedOnly` for a merge, cut at 200 KB on a line boundary. A
  git that dies is an error, never "unborn" or "nothing staged".
- `tui/runner.go` — `FormRunner` catches `ctrl+g` only when `RunForm` is
  told `ai`; `WantAI()` mirrors `WantHistory()`. The history picker and the
  "no history" note run with it off: a quit there reads as an answer.
- `tui/session.go` — `tui.InterruptContext`: ctrl+c cancels the wait instead
  of ending the process. The session's watcher is the one consumer of SIGINT
  (`onSignal` calls the cancel); `signal.NotifyContext` only when the watcher
  never started. Never a second `signal.Notify` beside it.
- `commit/ai.go` — `aiSchema`, `aiPrompt`, `parseAIOutput`, `overlayAI`
  (pure), `aiFiller.fill` (diff, process, parse, overlay) and `step` (the
  spinner and the one `warning: ai: <reason>` line).
- `commit/form.go` — `fillOutFormWith` handles `WantAI()` as it does the
  history, and reopens the form on page one with `extractMsg()` and
  `extractOpts()`.

    mise exec -- go test ./config/... -run "TestLoad_AICmd|TestAIArgs" -v
    mise exec -- go test ./git/... -run "^TestDiff$" -v
    mise exec -- go test -race ./tui/... -run "TestFormRunner_AI|TestCommitMessageGroup_AIHint|TestSession_Interrupt" -v
    mise exec -- go test -race ./commit/... -run "TestAI|TestParseAIOutput|TestOverlayAI|TestNewAIFiller|TestFillOutForm_AI" -v
    mise exec -- go test ./cmd/mergeflow/... -run "TestRun_Worktree_(Rebase|Squash)$|TestRun_Rebase$" -v

Rules a change must keep:

- A `ctrl+g` never submits: `WantAI()` reopens the form even with the key
  off, it never falls through to `assembleMessage`.
- No failure is returned out of `commit`: each is one warning line on
  `IO().Err`, read at the write, after an explicit `stop()` of the spinner
  (never a `defer` in the loop), and the form reopens with the answers and
  toggles it had.
- The interrupt context is taken before the diff (git runs under the spinner
  too) and released before the form reopens. `aiInterrupted` is the
  one grace after a failed child: the terminal's ctrl+c can kill git or the
  command before the watcher cancelled the context.
- `parseAIOutput` tries the text as JSON before it looks for a fence, read
  by lines: a body holding a code block must never be cut at its backticks.
- A value replaces the form's only when `overlayAI` finds it usable
  (`text.Line` or `text.Clean`, non-empty, a known type or option); a payload
  with no usable value is a failure (`errAINoField`).
- `Prompter.ComposeMessage` (`cmd/mergeflow`) gets the working tree that
  commits: for a rebase whose source is in a linked worktree the staged merge
  is there, not in the main tree.

What only a terminal shows (the spinner, ctrl+c during the wait, the hint
line) is checked by hand, with a scratch repository and
`ai-cmd = "sh -c 'sleep 3; echo {\\\"subject\\\":\\\"from ai\\\"}'"`.

### Testing the spinner

A step that waits on the remote, the forge or the tracker is wrapped in
`client.IO().Spin(msg)` (`internal/pkg/spin.go`), which returns an idempotent
`stop`: `issue close` (`runClose`, `getPickedBranch`, `updateClosedStatus`,
`doDeleteBranch`), `branch merge` (`runMergeSource`), the forge merge and the
rebase's fetch (`cmd/mergeflow`), `pushflow.Propose`, and the helpers every
issue command syncs through (`issueflow.FetchIssues`, `ReconcileIssues`,
`pushIssue`, `syncOne`, `labelChoices`; a Spin under a caller's Spin is a
no-op). It is a no-op when Err
is not a terminal, so the E2E rigs never spin; `spinOn` is tested on a buffer.

    mise exec -- go test -race ./internal/pkg/... -run "TestSpin" -v

While it spins, `IO.Out` and `IO.Err` are writers that wipe the spinner's line
first (a subprocess gets a pipe, not the TTY), and an unfinished line holds
the spinner until its newline. Two rules for a new call site: stop before any
form or bubbletea program (they draw on the terminal directly), and never
keep a writer read from `IO()` across a `Spin` or a `stop` — read
`IO().Err` at each write (`writerFunc` in `cmd/issue/close.go`).

### Testing the split screen

With `[ui] split = true` (the default, `config/ui.go`) git-zf's screens stay
in the top rows of the terminal and the rest is the terminal's scroll region,
where commands, hooks and forms run on the real TTY. Every screen starts
through `tui.RunScreen` (`tui/session.go`), never `tea.NewProgram`: split, the
model is wrapped in a `band` (`tui/split.go`) and runs inline; otherwise it
takes the alternate screen (`split = false`, a band under 10 rows, or stdin,
stdout or stderr not a terminal). The band tells the screen its height and
cuts or pads the view to exactly that many lines, the last being the
separator: with a constant line count bubbletea never erases below the view.
The escape sequences are the methods of `layout`, pinned by
`TestLayout_Sequences`; `main` and `fatalError` call `tui.CloseScreen`, and
`tui/session_unix.go` restores the terminal on SIGINT, SIGTERM, SIGQUIT, SIGHUP and Ctrl-Z
between two screens.

`session.kept` is the one question about a resize: the terminal still has
the size the active layout was built for, and both bands their 10 rows
(`layout.fits`). A band resized while its screen is open keeps its top and
the next screen reuses it; a screen that ends on a layout that is not kept
closes the split and writes no region (it could be invalid); a terminal
resized during an action is laid out again by the next screen, and
`tui.Pause` is silent only while the layout is kept. `OutputHeight` is
never 0 while the terminal is split: 0 is how `clampHeight` reads "not
split".

    mise exec -- go test ./config/... -run "TestLoad_UI" -v
    mise exec -- go test ./tui/... -run "TestNewLayout|TestLayout_Sequences|TestBand|TestSession|TestPause|TestClampHeight" -v

A screen must render within the `tea.WindowSizeMsg.Height` it is told: the
band cuts what exceeds it. The tables size their rows from what is under
them (`below`, `resize`, called by a `defer` in `Update` because of its early
returns), inline forms are fitted with `fitForm` (`tui/fit.go`), and
`renderPicker` windows its options around the cursor. A model that was told
no size keeps its 20 rows, which is what the tests of the tables rely on.

    mise exec -- go test ./tui/... -run "FitsHeight|TestRenderPicker|TestHomeModel" -v

A form run as its own program (`tui.NewForm`, `tui.Form`, `tui.RunForm`) gets
`clampHeight` as a program filter: split, it is told the output band's height.
`tui.Pause` (`[enter] to continue` after an error a full screen would cover)
is silent while the terminal is split. The commit form, its history picker
and its "no history" note are built with `tui.Form` (`commit/form.go`): Esc
leaves them, back to the home screen. The E2E rigs have no terminal and
never split. What only a terminal shows is checked by hand:

    scripts/split-check.sh    # seeds a repo with a stdin-reading hook, lists the steps

## Architecture

Main packages under `github.com/piprim/git-zf`:

- **`cmd/`** — the Cobra CLI, under four rules:
  - Package `cmd` is the composition root: the only one that knows every command group. It builds them, lends one group what it opens in another (`branchActions`), and runs the home screen.
  - A command package (`cmd/branch`, `cmd/commit`, `cmd/issue`, `cmd/log`, `cmd/push`, `cmd/review`, the setup ones) holds its group's commands and screens. It imports flow packages and `cmd/cmdutil`, never another command package.
  - A flow package (`cmd/issueflow`, `cmd/mergeflow`, `cmd/pushflow`) holds behaviour more than one group uses. It imports no command package, not `cmd/cmdutil`, and neither Cobra nor pflag.
  - A `*cobra.Command` never leaves its package, and a flag is bound where it is defined.

  `cmd/cmdutil` is a leaf: it imports nothing under `cmd/`. `TestImportRules` (`cmd/imports_test.go`) fails on an import that breaks these rules, in any package under `cmd/` (the directory directly under `cmd/` says what a package is, and a flow package is one whose name ends in `flow`; `TestImportAllowed` holds the cases). `depguard` states them again for the linter (`command-packages`, `flow-packages`, `cmdutil-leaf` in `.golangci.yml`): a new flow package is added to the two `allow` lists there, and its globs cover the packages directly under `cmd/` alone.

      mise exec -- go test ./cmd/ -run "^TestImport" -v
- **`tui/`** — TUI form logic using `github.com/charmbracelet/huh`.
- **`git/`** — Thin wrappers around `go-git` and the git CLI, including the commit-chain plumbing (`chain_ref.go`).
- **`branch/`**, **`issue/`**, **`review/`** — what git-zf records in the repository, one chain family each under `refs/zf/`: a pure fold (`record.go`) and the git glue (`repo.go`). What the three share lives in `internal/chain` (`Order`, `Encode`, `Decode`, and `Family` for the two families keyed by slug). There is no database.

## Configuration

Config file: `.git-zf.toml` in the repository's git dir (`<repo>/.git/.git-zf.toml`) or `$HOME`. The repo-level file takes priority. The `commit-message.items` array overrides the default form fields; `commit-message.template` is a Go `text/template` string. If no config is found, the embedded `config/default.toml` is used.

## Go Toolchain

- Go is managed by **mise**. Run `mise install` if the expected Go version is not active.
- To launch Go command the proper way is to use `mise exec -- go…`

<!-- gitnexus:start -->
# GitNexus — Code Intelligence

This project is indexed by GitNexus as **git-zf** (6282 symbols, 26192 relationships, 493 execution flows).

> Index stale? Run `node .gitnexus/run.cjs analyze --index-only` from the project root — it auto-selects an available runner. No `.gitnexus/run.cjs` yet? Bootstrap with `npx`, `bunx`, or `pnpm dlx` — e.g. `bunx gitnexus@latest analyze` (npm 11 npx crash; #1939).

## Always Do

- **MUST run impact before editing.** Use `impact({target: "symbolName", direction: "upstream"})` or `node .gitnexus/run.cjs impact "symbolName" --direction upstream --repo .`; report callers, processes, and risk. Never substitute grep for graph analysis.
- **MUST analyze graph changes before committing.** Use `detect_changes({scope: "all"})` (MCP) or `node .gitnexus/run.cjs detect-changes --scope all --repo .` (CLI fallback). `partial: true` or `truncated: true` is not a clean check — a zero means unseen, not unaffected; re-run it. For regression review: `detect_changes({scope: "compare", base_ref: "main"})` or `node .gitnexus/run.cjs detect-changes --scope compare --base-ref "main" --repo .`.
- MUST warn on HIGH/CRITICAL `risk` pre-edit; never use `riskSharedAxes` to waive a HIGH/CRITICAL `risk` warning. Compare File/symbol: MCP File omits axes; Graph-RAG expands File.
- **MUST treat `risk: UNKNOWN` as unresolved, not as low.** An empty caller set is not evidence the symbol is unused — it can also mean the callers are not resolvable by the index (plain-object property access, dynamic dispatch, cross-language calls). `impact` pairs `UNKNOWN` with a `riskNote` saying so. Confirm with a text search before treating the symbol as safe to change or delete; do not proceed on the strength of a zero.
- **MUST use `query({search_query: "concept"})` for concepts/flows, `context({name: "symbolName"})` for a named symbol, or `impact` for blast radius, on read-only callers, dependencies, imports, or execution flow.** Graph first; text search only for empty/`UNKNOWN`/literals.
- For security review, `explain({target: "fileOrSymbol"})` lists taint findings (source→sink flows; needs `analyze --pdg`).

## Never Do

- NEVER edit a function, class, or method before MCP/CLI impact analysis.
- NEVER ignore HIGH or CRITICAL risk warnings from impact analysis, and never read `UNKNOWN` as an all-clear — it means the walk could not answer, which is the one verdict that requires confirming by other means.
- NEVER rename symbols with find-and-replace — use `rename` which understands the call graph.
- NEVER commit before MCP/CLI graph change analysis.

## Resources

| Resource | Use for |
| --- | --- |
| `gitnexus://repo/git-zf/context` | Codebase overview, check index freshness |
| `gitnexus://repo/git-zf/clusters` | All functional areas |
| `gitnexus://repo/git-zf/processes` | All execution flows |
| `gitnexus://repo/git-zf/process/{name}` | Step-by-step execution trace |

## CLI

| Task | Read this skill file |
| --- | --- |
| Understand architecture / "How does X work?" | `.claude/skills/gitnexus-exploring/SKILL.md` |
| Blast radius / "What breaks if I change X?" | `.claude/skills/gitnexus-impact-analysis/SKILL.md` |
| Trace bugs / "Why is X failing?" | `.claude/skills/gitnexus-debugging/SKILL.md` |
| Rename / extract / split / refactor | `.claude/skills/gitnexus-refactoring/SKILL.md` |
| Tools, resources, schema reference | `.claude/skills/gitnexus-guide/SKILL.md` |
| Index, status, clean, wiki CLI commands | `.claude/skills/gitnexus-cli/SKILL.md` |

<!-- gitnexus:end -->
