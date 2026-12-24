# `git zf push` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `git zf push` runs the push proposal (preview, confirm, version tag question, pull request offer) on the current branch, on its own.

**Architecture:** The step `commit` runs after a commit moves from `cmd/commit` to `cmd/issueflow` as `ProposePush`, called by `commit` and by a new command package `cmd/push`. `pushflow.Propose` gets one field, `Opts.Explicit`, that turns its silent skips into a line or an error. The home screen gets the entry `push` with the key `p`.

**Tech Stack:** Go, Cobra, huh (`tui.Form`), the git CLI through `git.Client`, the fake tracker of `tracker/fake`.

**Spec:** `docs/superpowers/specs/2026-12-24-push-command-design.md`

## Global Constraints

- Go runs through `mise exec -- go …`.
- Every assertion or scenario of a test is in a named `t.Run`, with the standard `testing` package alone (`t.Errorf`, `t.Fatalf`): testify is not a dependency and none is added.
- Before the first Go edit load `golang-testing`, `golang-error-handling`, `golang-naming`, `golang-code-style`.
- Before editing a symbol: GitNexus `impact` (upstream) on it; report HIGH/CRITICAL to the user before the edit. `Propose` and `PushDryRun` are expected to be HIGH.
- No commit step: the user commits. Each task ends with its tests green and `mise exec -- go test ./cmd/ -run "^TestImport"` green.
- Import rules: `cmd/push` imports `cmd/issueflow`, `cmd/pushflow`, `cmd/cmdutil`, no command package. `cmd/issueflow` and `cmd/pushflow` import neither Cobra nor `cmd/cmdutil`.
- Forms are built with `tui.Form` or `tui.NewForm`, never `huh.NewForm`.
- A flag is bound where it is defined, and has a test that runs the real command.
- A function takes at most 5 arguments (revive).
- Without `Opts.Explicit`, `pushflow.Propose` does what it does today, case for case. `commit`, `issue close` and `branch merge` keep "Esc does nothing" on their push forms.
- Exact copy: `"<branch>" is up to date with <remote>.` (branch quoted with `%q`), `branch "<name>" has no commit to push`.

## Review Focus

1. A context cancelled while `git push --dry-run` runs: the error is `context.Canceled`, not `signal: killed` (Task 1).
2. Several remotes and no `branch.remote`: the error names `branch.remote`, not "no remote" (Task 2).
3. A tag that has the branch's name: the unborn-branch check reads `refs/heads/<branch>`, never the bare name (Task 4).
4. An up-to-date base branch whose tip already has a version tag: the line is printed, no form opens, success (Task 2).
5. Esc in the typed-name tag form of `git zf push`: the command ends, no tag is created (Task 2 for the form builders, Task 4 for the abort reaching the caller untouched).

---

### Task 1: `PushDryRun` keeps the cancellation

**Files:**
- Modify: `git/push.go` (`PushDryRun`)
- Test: `git/push_test.go` (rig: `newDiskRepoWithOrigin`, `git/merge_test.go`; it starts up to date, which is enough: the dry run asks the remote's receive-pack first)

**Interfaces:**
- Produces: `PushDryRun` returns an error for which `errors.Is(err, context.Canceled)` holds whenever `ctx.Err() != nil` at the failure, and returns within about a second of the cancellation even when a process git started still holds its output.

- [ ] **Step 1: Write the failing test** `TestPushDryRun_Cancelled`, on the rig the existing `TestPushDryRun` uses :

  - `t.Run("cancelled before git starts")`: `ctx` cancelled, then `PushDryRun(ctx, branch)`; assert `errors.Is(err, context.Canceled)` and `ok == false`.
  - `t.Run("cancelled while git runs")`: set `remote.origin.receivepack` in the clone to `sh -c 'exec sleep 10'`, cancel the context from a goroutine after 200 ms; assert `errors.Is(err, context.Canceled)` and that the call returned in under 5 s. The kill reaches git alone: `sleep` keeps git's stderr pipe open, so without a wait delay `CombinedOutput` returns only when `sleep` ends.

- [ ] **Step 2: Run** `mise exec -- go test ./git/... -run TestPushDryRun_Cancelled -v`. Expected: the second subtest FAILS (over 5 s, then `signal: killed`).

- [ ] **Step 3: Implement.** In the `!parsed && runErr != nil` branch of `PushDryRun`: when `ctx.Err() != nil`, return `fmt.Errorf("push --dry-run %s: %w", branch, ctx.Err())`. Same pattern as `git/version_tag.go` (`read the remote's branches`). Set `cmd.WaitDelay = time.Second` on this command: an ssh or `git-remote-https` that outlives git must not hold the cancellation either.

- [ ] **Step 4: Run** `mise exec -- go test ./git/... -run "TestPushDryRun" -v`. Expected: PASS.

### Task 2: `pushflow.Opts.Explicit` and the Esc-leaving forms

**Files:**
- Modify: `cmd/pushflow/pushflow.go` (`Opts`, `Propose`, `proposeTagAlone`), `cmd/pushflow/confirm.go`
- Test: `cmd/pushflow/pushflow_test.go`, `cmd/pushflow/tag_test.go`

**Interfaces:**
- Produces:
  - `Opts.Explicit bool` — "the push is the command itself: no silent skip".
  - `func NewEscConfirm() ConfirmFunc` and `func NewEscTagForms() TagForms`: as `NewHuhConfirm` and `NewHuhTagForms` but built with `tui.Form`; the `huh.ErrUserAborted` stays reachable with `errors.Is`. Share the bodies through one unexported builder taking `func(...*huh.Group) *huh.Form`.

- [ ] **Step 1: Write the failing tests** `TestPropose_Explicit`, with the fake `Pusher` and the helpers of `pushflow_test.go` / `tag_test.go`. `fakePusher` gets two fields: `remoteErr error`, returned by `Remote()`, and `dryCalls int`, counted by `PushDryRun`. One `t.Run` per row, every one with `Explicit: true`:

  | Subtest | Setup | Assert |
  |---|---|---|
  | remote error | `Remote()` returns `errBoom` | `errors.Is(err, errBoom)`; nothing printed |
  | no remote | `Remote()` returns `""` | `err.Error()` contains `no remote to push to` |
  | dry run fails | `PushDryRun` returns `errBoom` | `errors.Is(err, errBoom)` |
  | dry run cancelled | `PushDryRun` returns an error wrapping `context.Canceled` | `errors.Is(err, context.Canceled)` |
  | dry run unreadable | `PushDryRun` returns `PushOutcome{}, false, nil` | error; contains `could not read` |
  | up to date, no tag offer | `Kind: PushUpToDate`, `Tag: nil` | nil; Out is exactly `"master" is up to date with origin.\n` |
  | up to date, tag picked | `Tag` with `Alone: true`, Pick returns `v0.2.0` | Out starts with the line, then `Pushed tag v0.2.0 to origin.`; the tag went alone |
  | up to date, "No tag" | Pick returns `""` | Out is exactly the line; nothing pushed |
  | up to date, form aborted | Pick returns `huh.ErrUserAborted` | `errors.Is(err, huh.ErrUserAborted)`; Out is exactly the line |
  | up to date, tagged tip | tag client reports the tip tagged | Out is exactly the line; Pick never called |
  | up to date, `AutoConfirm`+`NonInteractive` | — | nil; the line; no form |
  | non-interactive without auto-confirm | `NonInteractive: true` | error containing `nothing is pushed without a confirm`; `PushDryRun` never called |
  | would be rejected | `Kind: PushRejected`, confirm yes, `PushBranch` returns `errBoom` | preview line printed, Pick never called, `errors.Is(err, errBoom)` |
  | confirm declined | confirm returns false | nil; nothing pushed; nothing after the preview |

  Then `TestPropose_NotExplicit`: the rows "remote error", "no remote", "dry run fails", "dry run unreadable", "up to date, no tag offer" and "non-interactive without auto-confirm" with `Explicit: false`; each asserts `err == nil` and an empty Out (the preview line alone for the last).

  And `TestNewEscForms`: `t.Run` each asserting the returned funcs are non-nil (the forms themselves need a terminal).

- [ ] **Step 2: Run** `mise exec -- go test ./cmd/pushflow/... -run "TestPropose_Explicit|TestPropose_NotExplicit|TestNewEscForms" -v`. Expected: compile failure on `Explicit`.

- [ ] **Step 3: Implement** in `Propose`, each change behind `opts.Explicit`:
  - first, `NonInteractive && !AutoConfirm` → `errors.New("nothing is pushed without a confirm")`;
  - `Remote()` error → returned unwrapped; `remote == ""` → `errors.New("no remote to push to")`;
  - dry-run error → `fmt.Errorf("check the push: %w", err)`;
  - `!ok` and not up to date → `fmt.Errorf("could not read what a push of %q would send", opts.Branch)`;
  - up to date → `fmt.Fprintf(Out, "%q is up to date with %s.\n", opts.Branch, remote)` before `proposeTagAlone`.

  Add `NewEscConfirm` and `NewEscTagForms` in `confirm.go`.

- [ ] **Step 4: Run** `mise exec -- go test ./cmd/pushflow/... -v`. Expected: PASS, the existing tests included.

### Task 3: the shared step `issueflow.ProposePush`

**Files:**
- Create: `cmd/issueflow/push.go`, `cmd/issueflow/push_test.go`
- Delete: `cmd/commit/pullrequest.go`, `cmd/commit/pullrequest_test.go`, `cmd/commit/commit_merge_parent_test.go`
- Modify: `cmd/commit/commit.go` (`proposeCommitPush`, drop `resolveCommitMergeParent`)

**Interfaces:**
- Consumes: `pushflow.Opts.Explicit` (Task 2).
- Produces, in `cmd/issueflow/push.go`:

  ```go
  // PushStep is one push proposal of the current branch.
  type PushStep struct {
      Branch         string // read with HeadBranch
      Skip           bool
      AutoConfirm    bool
      NonInteractive bool
      Alone          bool // offer the tag with nothing left to push
      Explicit       bool // pushflow.Opts.Explicit
      Confirm        pushflow.ConfirmFunc
      TagForms       pushflow.TagForms
      PullRequest    PullRequestForm
  }

  func ProposePush(ctx context.Context, client *git.Client, cfg *config.AppConfig, step PushStep) error
  ```

  Unexported in the same file, moved as they are: `mergeParent` (was `resolveCommitMergeParent`), `pullRequestOffer`, `forgeOf`.

- [ ] **Step 1: Move the tests.** `TestPullRequestOffer`, `TestForgeOf` and `TestResolveCommitMergeParent` (renamed `TestMergeParent`) go to `cmd/issueflow/push_test.go` with their helpers (`newOfferRepo`, `newCfg`, `yesForm`), unchanged: they keep their base `master`, while `newChainRepo` of `rig_test.go` starts on `main`, so no helper is merged with it. Add `TestProposePush`, a clone with a bare origin, `cfg.IssueTracker.Type = "fake"`, scripted `Confirm`, `TagForms` and `PullRequest`. The forge is built by `tracker.New` at each offer, a fresh fake the test never holds: a pull request is asserted on Out (`Opened pull request #`) and on the count of the form, never on `RecordedPullRequests`.

  - `t.Run("base branch")`: one unpushed commit on the base, a `v0.1.0` tag on its parent, Pick returns `v0.1.1` → origin has the commit and the tag; the pull request form was not asked.
  - `t.Run("issue branch")`: a git-zf branch name, `42@feat@login`, seeded with `branchtest.Seed` (a plain name tracked for an issue gets no merge line) → Out holds a line starting with `Fast-forwards into ` or `Merges into `; the pull request form was asked once; Out holds `Opened pull request #`.
  - `t.Run("plain branch")`: a branch `spike` → no merge line; the pull request form asked once.
  - `t.Run("skip")`: `Skip: true` → nothing printed, nothing pushed.

- [ ] **Step 2: Run** `mise exec -- go test ./cmd/issueflow/... -run "TestProposePush|TestMergeParent|TestPullRequestOffer|TestForgeOf" -v`. Expected: compile failure.

- [ ] **Step 3: Implement** `ProposePush`: the body of `proposeCommitPush` from `mergeParent` on, with `Tag: pushflow.NewTagOffer(client, step.TagForms, step.Alone)`, `Explicit: step.Explicit`, and `pullRequestOffer(client, cfg, step.Branch, step.PullRequest)`. The three helpers are moved by hand, cut from `cmd/commit` and pasted into `push.go`: `resolveCommitMergeParent` is unexported with one caller and one test, both rewritten in this task, so its new name `mergeParent` is typed at the three places (GitNexus `rename` works on the index of before the move and has nothing to follow across packages).

- [ ] **Step 4: Rewire `commit`.** `proposeCommitPush` keeps `ResolveFlags`, `HeadBranch` and the nil for a detached HEAD, then calls `issueflow.ProposePush` with `Alone: false`, `Explicit: false`, `Confirm: c.pushConfirm`, `TagForms: c.tagForms`, `PullRequest: issueflow.HuhPullRequestConfirm()`.

- [ ] **Step 5: Run** `mise exec -- go test ./cmd/issueflow/... ./cmd/commit/... ./cmd/ -run . ` (whole packages). Expected: PASS; `TestImportRules` green.

### Task 4: the command `cmd/push`

**Files:**
- Create: `cmd/push/push.go`, `cmd/push/push_e2e_test.go`
- Modify: `cmd/root.go` (import, `push.New(appConfig)`, `AddCommand`), `cmd/root_test.go` (`binaryName` gets `push`)
- Generated: `website/docs/reference/commands/git_zf_push.md`, `git_zf.md`

**Interfaces:**
- Consumes: `issueflow.ProposePush`, `issueflow.PushStep` (Task 3); `pushflow.NewEscConfirm`, `pushflow.NewEscTagForms` (Task 2).
- Produces:

  ```go
  type Push struct {
      appConfig   *config.AppConfig
      isTTY       func() bool // stdin is a terminal
      confirm     pushflow.ConfirmFunc
      tagForms    pushflow.TagForms
      pullRequest issueflow.PullRequestForm
  }

  func New(appConfig *config.AppConfig) Push
  func (p Push) GetRootCmd() *cobra.Command // Use "push", Args cobra.NoArgs, flag -y/--yes
  ```

  `New` sets `isTTY` as `newHomeDeps` does, `confirm: pushflow.NewEscConfirm()`, `tagForms: pushflow.NewEscTagForms()`, `pullRequest: issueflow.HuhPullRequestConfirm()` (already `tui.Form`).

- [ ] **Step 1: Write the failing tests** in `cmd/push/push_e2e_test.go`. A `pushRig`: a real repository (`t.Chdir`, so not parallel), a bare origin, `master` pushed with the tag `v0.1.0`, `cfg.IssueTracker.Type = "fake"`, a `Push` whose three forms are scripted and counted and whose `isTTY` returns true. `rig.run(t, args...)` builds `GetRootCmd()`, sets `SilenceUsage` and `SilenceErrors` (the root's `PersistentPreRun` does not run here), `SetIn`, `SetOut`, `SetErr`, `SetArgs`, runs `ExecuteContext(t.Context())` and returns Out, Err and the error. A pull request is asserted on Out (`Opened pull request #`), as in Task 3. The test file registers the fake adapter as the other test packages do (the blank import of `tracker/fake`, or what `cmd/commit/pullrequest_test.go` does today); same in `cmd/issueflow/push_test.go`. One `Test*` per line, assertions in `t.Run`:

  - `TestPush_FeatureBranch_PullRequestAccepted`: branch on origin; Out holds `Opened pull request #`; confirm asked once, pull request form once, tag form never.
  - `TestPush_FeatureBranch_PullRequestDeclined`: branch on origin; pull request form asked once; Out has no `Opened pull request`.
  - `TestPush_BaseBranch_Tag`: Pick returns `v0.1.1` → `git ls-remote origin` shows the commit and `refs/tags/v0.1.1`.
  - `TestPush_BaseBranch_AlreadyPushed`: `git push origin master` first, then the command → Out starts with `"master" is up to date with origin.`; confirm never asked; the tag is on origin.
  - `TestPush_UpToDate`: feature branch pushed by hand → the line; no form; `err == nil`; pull request form never asked.
  - `TestPush_RemoteGone`: origin directory renamed → error holding git's stderr; Out empty.
  - `TestPush_UnbornBranch`: `git checkout --orphan new` → `branch "new" has no commit to push`; with a tag named `new` in the repository the error is the same.
  - `TestPush_DetachedHead`: `git checkout --detach` → error containing `detached HEAD`.
  - `TestPush_ProposeOff`: `cfg.Push.Propose = false` → still asks and pushes.
  - `TestPush_EscLeaves`: confirm returns `huh.ErrUserAborted` → `errors.Is(err, huh.ErrUserAborted)`; nothing on origin. Same with the abort from the tag Name form: no local tag either (`git tag -l` unchanged).
  - `TestPushCmd_ArgRefused`: `run(t, "master")` → error (Cobra's `unknown command` / `accepts 0 arg`), nothing pushed.
  - `TestPushCmd_NoTTYWithoutYes`: `isTTY` false → error containing `--yes`; nothing pushed; checked before the repository is opened (run it outside a repository too: same error).
  - `TestPushCmd_YesFlag`: one `t.Run` for `--yes` and one for `-y` (a rig each), on a feature branch with the forge, `isTTY` false → pushed; the three forms never asked.
  - `TestPushCmd_YesFlag_UpToDateBase`: `--yes`, base pushed by hand → the line; `err == nil`; no form.

- [ ] **Step 2: Run** `mise exec -- go test ./cmd/push/... -v`. Expected: compile failure.

- [ ] **Step 3: Implement `cmd/push/push.go`.** `RunE`, in this order:
  1. `!yes && !p.isTTY()` → `errors.New("no terminal to ask on: pass --yes to push without a confirm")`;
  2. `cmdutil.NewClientForCmd`;
  3. `HeadBranch`: error returned wrapped; `""` → `errors.New("detached HEAD: check a branch out to push it")`;
  4. `client.BranchExists(name)` (`show-ref --verify refs/heads/<name>`): its error wrapped (`check branch %q: %w`, wrapcheck); false → `fmt.Errorf("branch %q has no commit to push", name)`;
  5. `issueflow.ProposePush` with `Skip: false`, `AutoConfirm: yes`, `NonInteractive: yes`, `Alone: true`, `Explicit: true` and the three forms.

  `Short`: `Push the current branch: preview, confirm, version tag, pull request`. `Long`, written with `git zf`: what is shown, the tag question on the base branch (also when the branch is pushed already), the pull request offer, `--yes` (no question, no tag, no pull request), Esc leaves, `[push] propose` does not apply.

- [ ] **Step 4: Register** in `cmd/root.go`: `ps := push.New(appConfig)`, `ps.GetRootCmd()` in `AddCommand`. Then `mise exec -- go run ./internal/docgen -out website/docs/reference/commands`: `TestGenerate_MatchesCommitted` (`internal/docgen`) compares every page.

- [ ] **Step 5: Run** `mise exec -- go test ./cmd/push/... ./cmd/ ./internal/docgen/... -v -run "TestPush|TestImport|TestGetRootCmd_help|TestGenerate"`. Expected: PASS.

### Task 5: the home screen entry and the docs

**Files:**
- Modify: `cmd/root.go` (`rootMenu`, `rootCmd.Long`), `cmd/home_data.go` (`homeKeys`, `gatherHome`), `cmd/root_test.go`, `cmd/home_data_test.go` (the file holding `TestGatherHome`), `CLAUDE.md`, `website/docs/reference/commands/git_zf.md` (generated again: the root's `Long` changed)

**Interfaces:**
- Consumes: the `push` command registered in Task 4.

- [ ] **Step 1: Write the failing tests.**
  - `TestGetRootCmd_menu`: the menu is `commit, push, issue, branch, review, log`, and `homeKeys["push"] == "p"`.
  - `TestGatherHome`, two `t.Run`: a branch 2 commits ahead of its upstream → `hints["push"] == "2 commits to push"`; a branch level with it, and a branch without upstream → no `push` key.

- [ ] **Step 2: Run** `mise exec -- go test ./cmd/ -run "TestGetRootCmd_menu|TestGetRootCmd_help|TestGatherHome" -v`. Expected: FAIL.

- [ ] **Step 3: Implement.** `rootMenu` and `homeKeys`; in `gatherHome`, inside the block that read the status: `if bs.HasAB && bs.Ahead > 0 { hints["push"] = plural(bs.Ahead, "commit") + " to push" }`. In `rootCmd.Long`: `c commit, p push, i issue, b branch, v review, l log`.

- [ ] **Step 4: Docs.** `CLAUDE.md`: a section "Testing `git zf push`" after "Testing the version tag question" (what `Explicit` changes, the check order, `--yes`, Esc, the test commands of Tasks 2 to 5); add `push` to the list of command packages in "Architecture" and to "Testing the menus" (`To add an entry…` example unchanged). Website: `mise exec -- go run ./internal/docgen -out website/docs/reference/commands` again, for the root page.

- [ ] **Step 5: Run** `mise exec -- go test ./...` then `mise exec -- golangci-lint run ./cmd/... ./git/...`. Expected: tests PASS; no finding in the files this plan touched. Then GitNexus `detect_changes(scope: all)` and report its risk to the user.
