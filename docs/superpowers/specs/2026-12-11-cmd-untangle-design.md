# Untangle the `cmd/` tree — design

Date: 2026-12-11. Source: the architecture cleanup deferred by
`2026-11-18-review-health-check-design.md` (its roadmap entry, first half).
The second half, the chain glue of `branch`, `issue` and `review`, is a
separate design that follows this one.

## Intent

The user wants "a clean architecture and human understandable code". Nothing
is broken: this is a refactoring, with no change a user of git-zf can see.

Read here as: a reader can say in one sentence what may import what and where
a Cobra command may go, and the linter refuses code that breaks it. (This
reading is the author's, accepted by the user as the basis of the approaches
below. It is not a re-layering into ports and adapters.)

## The rule this design installs

1. **Package `cmd` is the composition root.** It is the only package that
   knows every command group: it builds them, lends one group what it opens
   in another, and runs the home screen.
2. **A command package** (`cmd/branch`, `cmd/commit`, `cmd/issue`, `cmd/log`,
   `cmd/review`, and the setup ones) holds its group's Cobra commands and
   screens. It imports flow packages and `cmd/cmdutil`, never another command
   package.
3. **A flow package** (`cmd/issueflow`, `cmd/mergeflow`, `cmd/pushflow`) holds
   behaviour more than one group uses. It imports no command package, not
   `cmd/cmdutil`, and neither Cobra nor pflag.
4. **A `*cobra.Command` never leaves its package, and a flag is bound where
   it is defined.** A command constructor binds its flags to typed variables
   (`StringVar`, `BoolVar`); nothing asks a command for a flag it does not
   define. Inside its package a command may be passed along for its context
   and its streams. It is never passed to another command package or to a
   flow, and never stored.

In short: commands stay home, flags are bound where they are defined. No
exception.

`cmd/cmdutil` is the one package that takes commands from all the others
(streams and client of a command, the menu runner, registering the push
flags): Cobra is its subject. It is a leaf: it imports no flow and no command
package. Rules 2 and 3 make the cross-package half of rule 4 mechanical: a
package that cannot import Cobra or a sibling cannot receive a command.

## Where the code stands

Five imports between command packages, nine symbols:

| From | To | Symbols |
| --- | --- | --- |
| `cmd/branch` | `cmd/issue` | `CloseIssue` |
| `cmd/branch` | `cmd/log` | `RunLog` |
| `cmd/branch` | `cmd/review` | `TrackCmd`, `TrackBranch`, `ErrNotTrackable` |
| `cmd/commit` | `cmd/branch` | `OpenPullRequest`, `PullRequestDraftFor`, `PullRequestForm`, `HuhPullRequestConfirm` |
| `cmd/issue` | `cmd/review` | `TrackCmd` |

A command leaves its package, or is asked for a flag it does not define, in
four ways:

- `cmdutil.RunSub` / `RunMenu` run a subcommand's `RunE` with its *parent*
  (the home screen, the review menu): Cobra v1.1.3 has no `SetContext`.
- The branch table runs `prDepsFor(cmd, …)` and `mergeDepsFor(cmd, …)` with
  the `branch` command, which defines none of their flags, and hands that
  command to `issuecmd.CloseIssue(ctx, cmd, …)`.
- `issueflow.BuildStartDeps(cmd, …)`: a flow that takes a command (its one use
  of `cmdutil`, at `cmd/issueflow/start.go:60`).
- `cmd/review`'s shared `withDeps` builder reads `--push` / `--no-push` for
  all ten review subcommands; only `request`, `approve` and `reject` define
  them.

Two helpers exist to tolerate that: `cmdutil.StringFlag` (six calls in five
files: `cmd/branch/branch.go`, `cmd/branch/pr.go`, `cmd/commit/commit.go`,
`cmd/issue/close.go`, and twice in `cmd/issue/start.go`) and the `Lookup`
guard of `pushflow.ReadFlags`.

## Goals

1. The five imports are gone.
2. Rule 4 holds, without exception.
3. Cobra is at v1.10.2 and a menu runs a subcommand as itself.
4. `cmdutil.StringFlag` and `pushflow.ReadFlags` are deleted.
5. `depguard` (already enabled in `.golangci.yml`) enforces rules 2 and 3 and
   keeps `cmd/cmdutil` a leaf.
6. `CLAUDE.md` states the rule and no longer describes the parent-command
   trick.

## Non-goals

- Moving the close flow out of `cmd/issue` (approach 3 below). It can follow
  later on its own.
- The chain glue of `branch`, `issue`, `review`: next design.
- Splitting `cmd/issueflow` (2,000 lines, eleven files, already more than
  issue flows). It receives two more pieces here; sorting it is another day.
- Typing the functions that take a command of their own package for its
  context and streams: the `xxxRunE(cmd, …)` methods, `issueListRunE` called
  by `startRunE`, `runTable` called by `listRunE`, `writeHomeDest` and
  `writeRepoDest` (`cmd/config`), `retireHook` (`cmd/init`). Rule 4 allows
  them.
- Rebinding flags that are read today on the command that defines them and
  are not in the table of step 3 (`rejectReasonFromFlags`, `commitOptions`,
  `--yes` of `commit`). `Changed` stays where "given" matters.
- Enforcing the import rules in test files. `.golangci.yml` has
  `tests: false`, so `depguard` does not see them; a test that imports a
  sibling command package is not refused. Accepted: no architecture test is
  written for it.
- Decoupling the home screen and `RunMenu` from Cobra: they list subcommands.
- `isDebug` / `appConfig` in `cmd/root.go`.

## Anti-goals

- A change a user can see: the command set, flags, help text, prompts,
  output, exit codes. Two exceptions, both named below: what the Cobra
  upgrade itself changes (shown to the user before going on), and one warning
  line that no longer prints (step 4b).
- A `*cobra.Command` hidden in a struct or a context to get around rule 4.
- An interface with one implementation, a generic `RunE` wrapper, or a new
  package for one function.

## Constraints

- Go runs through mise: `mise exec -- go …`.
- Tests wrap every distinct assertion in `t.Run`.
- GitNexus: `impact` before editing a symbol (warn on HIGH/CRITICAL), its
  `rename` for renames, `detect_changes` before a commit.
- The user commits themselves. **The builder stops after each of the six
  steps**, the tree building and passing `go test ./...` and lint, and leaves
  the work uncommitted for the user to review and commit: `cmd/branch/
  branch.go` is edited by four steps, so one final diff could not be split
  back. This document is not committed either.
- The E2E suites (close, start, prune, merge, review, pull request) are the
  regression net and stay green without being weakened.
- `make docs-check` fails when the committed command pages drift from the
  code (`internal/docgen`, built on `cobra/doc`).
- `.golangci.yml`: `staticcheck` is enabled (a deprecated API fails
  `make lint`); `revive` refuses a function with more than five arguments
  (`argument-limit`) and a file over 500 lines (`file-length-limit`).

## Approaches

1. **The root wires everything.** No code moves, about 100 lines change:
   `cmd/root.go` hands `branch` its three borrowed actions, hands `commit` the
   pull-request step, adds `track` to its groups. The imports go, but the
   pull-request step still lives in `cmd/branch` while `commit` uses it, and
   the track logic stays split across three files.
2. **Shared logic moves to a flow; opening another command's screen goes
   through the root.** — picked. About 250 lines move with their tests. Each
   piece lands where a reader would look for it, in a diff that can be
   reviewed in one sitting.
3. **Every shared flow leaves its command package.** As 2, plus the close
   flow becomes `cmd/closeflow` beside `mergeflow`. The simplest rule, and the
   roadmap line read literally, but 1,200 lines of source and about 5,000
   lines of tests in ten files move, and the rigs shared with the rest of
   `cmd/issue` (`newRecordRig`, `runGit`) have to be split. Rejected for now;
   nothing in 2 blocks it.

Two kinds of crossing, then, treated differently:

- *Two groups do the same thing* → the code moves to a flow (the pull-request
  step, track).
- *One group opens another group's screen* → the root hands it a typed func
  (the branch table opening `issue close` and `log`).

## Design

Six steps, **in this order**. Step 5 needs step 3 (the close action it lends
takes no command only after it), step 3 needs step 2 (a bound flag is at its
default only when the subcommand runs as itself), step 6 locks what the
others did. Step 4 depends on none and could go earlier; a fixed order is
simpler to review.

### 1. Cobra v1.1.3 → v1.10.2

- This flips the roadmap's order ("typed arguments, then upgrade Cobra"):
  `SetContext` is what removes the parent-command trick with the least code.
- `go get github.com/spf13/cobra@v1.10.2`, `go mod tidy` (it brings pflag
  v1.0.9 and mousetrap v1.1.0).
- `cobra.ExactValidArgs(1)` (`cmd/completion/completion.go:44`) is deprecated
  in v1.10.2 and `staticcheck` (SA1019) fails `make lint` on it: it becomes
  `cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs)`, which is its
  body in v1.10.2, so the error text of a bad argument does not change. Any
  other deprecation `make lint` reports after the bump is fixed in this step.
- Before the bump, capture a baseline; after it, capture again and diff:
  - `--help` of the root and of every command and subcommand;
  - the four scripts of `git zf completion`, and its error for a missing and
    for an unknown shell;
  - the generated pages (`make docs-gen`, then `git diff
    website/docs/reference/commands`).
- Help text and pages are expected unchanged. The completion scripts are
  Cobra's own generated code and may differ. **Every difference in help or
  pages is shown to the user before step 2**; regenerated pages belong to
  this step.
- `gitBridge` (`cmd/completion/completion.go`) appends `_git_zf` to the bash
  script: it rewrites `COMP_WORDS`, `COMP_CWORD`, `COMP_LINE`, `COMP_POINT`
  and calls `__start_git-zf`, the entry point of Cobra's v1 bash completion.
  The regenerated bash script must still define `__start_git-zf` and read
  those four variables; the user checks by hand that `git zf <TAB>` and
  `git-zf <TAB>` complete in bash.
- Cobra ≥ 1.2 adds a default `completion` command only when the root has
  none: ours (`cmd/completion`) stays the one.

### 2. A menu runs a subcommand as itself

- `cmdutil.runAction(cmd, sub)` becomes `sub.SetContext(cmd.Context())`, then
  `sub.RunE(sub, nil)`. A failure is still printed on `cmd.ErrOrStderr()` as
  `error: <name>: <err>`; `RunSub`'s pause and `RunMenu`'s loop are unchanged.
- `sub` is a child of `cmd` in both callers (the home screen runs the root's
  children, the review menu runs `review`'s): its streams resolve through the
  parent chain. One test pins it: output set on the parent is where the
  subcommand writes.
- The subcommand's flags are never parsed on this path, so they hold their
  defaults: the same interactive run as today.
- Every comment that describes the parent-command run is rewritten: `RunMenu`
  and `RunSub` (`cmd/cmdutil/menu.go`), `runHome` (`cmd/home.go:58`), the
  `issue` root (`cmd/issue/issue.go:35`).
- Tests that assert or play the parent-command run change with it. A test
  that calls a subcommand's `RunE` directly gives it a context first
  (`sub.SetContext(t.Context())`) or goes through `cmdutil.RunSub`; its name
  says "as itself", not "with the parent".
  - `cmd/home_test.go`, `TestRunHome` "runs the picked command with the
    parent and asks again" asserts `ran[0] == cmd`: it now asserts the
    subcommand itself, holding the parent's context;
  - `cmd/cmdutil/menu_test.go`;
  - the `ExecuteContext` priming of a no-op parent in `cmd/home_test.go:46`
    and `cmd/cmdutil/menu_test.go:70` ("cobra v1.1.3 has no SetContext")
    becomes `SetContext`;
  - `sub.RunE(root, nil)` in `cmd/branch/branch_test.go`,
    `cmd/issue/start_test.go` and `cmd/commit/commit_issue_test.go`;
  - `cmd/issue/close_test.go`, `TestCloseRunE_InteractiveDispatch`: the
    dispatch it guards (`closeRunE(root, nil)`) no longer exists. Its "close
    defines `--base`" subtest stays; the root-dispatch subtest goes here, the
    two `StringFlag` subtests in step 3.

### 3. Typed arguments

The table is the whole scope of this step:

| Today | After |
| --- | --- |
| `issue.CloseIssue(ctx, cmd, cfg, slug, name)` and `buildCloseDeps(ctx, cmd, cfg)` | take the IO streams (`*pkg.IO`) and typed values; no command. The push flags are false for a caller outside `issue close`. |
| `Branch.prDepsFor(cmd, c)`, `Branch.mergeDepsFor(cmd, c)` | take the flag values; the table passes zeros, the `RunE` closure passes its bound variables. |
| `issueflow.BuildStartDeps(cmd, cfg, flags)` | takes the client; its two callers (`Branch.newRunE`, `Issue.startRunE`) open it. `cmd/issueflow` then imports neither Cobra nor `cmd/cmdutil`. |
| `cmdutil.StringFlag` for `--variant` (`branch new`, `issue start`), `--parent` (`issue start`), `--base` (`issue close`), `--issue` (`commit`) | bound with `StringVar` in the command constructor, the pattern `listCmd`, `pruneCmd` and `issue new` already follow. |
| `cmdutil.StringFlag(cmd, "yes") == "true"` (`cmd/branch/pr.go`) | bound with `BoolVarP`. |
| `checkIssueFlag(ctx, cmd, c)` (`cmd/commit`) | `checkIssueFlag(ctx, c, given, raw)`: the closure passes `Changed("issue")` and the bound value. |
| `pushflow.AddFlags(cmd)` then `pushflow.ReadFlags(cmd)` (thirteen call sites in production code, three in `cmd/commit/commit_push_test.go`) | `cmdutil.PushFlags{Push, NoPush bool}` and one helper that registers `--push` and `--no-push` bound to it; `ReadFlags` is deleted. |
| `cmd/review`: `buildReviewDeps(ctx, cmd, cfg)` reads the push flags for every subcommand | `buildReviewDeps(cmd, cfg)`: it keeps the command of its own package to open the client (rule 4 allows it), drops its unused context, and no longer reads the push flags. Its two callers are `withDeps` and `getRejectCmd`. `request`, `approve` and `reject`, which define the flags, set the push flags of `reviewDeps` from their bound value. |

- **The push flags are one value, not two booleans**, so that no signature
  goes past five arguments. The type lives in `cmd/cmdutil`, which stays a
  leaf; the flows keep taking booleans (`pushflow.ResolveFlags` is
  unchanged), and `cmd/pushflow` no longer imports Cobra.
- **Streams.** `cmdutil` gets `IOForCmd(cmd)`, which returns a *fresh*
  `*pkg.IO` on a command's streams, and client constructors that take a
  `*pkg.IO` (plain and main-tree); `NewClientForCmd` and
  `NewMainClientForCmd` become the two lines that combine them.
  `(*pkg.IO).Spin` replaces `Out` and `Err` in place: two clients must never
  share one `*pkg.IO`. Today each client gets its own; that stays true, so a
  client's `IO()` is never handed to the constructor of another.
- `cmdutil.StringFlag` and its two subtests in `cmd/issue/close_test.go` are
  deleted once it has no caller.
- `cmd/commit/commit_issue_test.go`: the five calls of `checkIssueFlag`
  follow the new signature. The `issueCmd` helper stays as it is: the
  `commitOptions` subtests ("--issue alone does not skip the options form")
  still need a command. The subtest "a command that does not define the flag
  leaves a stored key alone" goes: no command is asked for a flag it does not
  define any more. `cmd/commit/commit_push_test.go` is deleted:
  it tested `ReadFlags` on a synthetic command, and the helper's own test
  plus `TestResolveFlags` cover both halves. `make docs-check` still pins
  that `--push`, `--no-push` and `-y` are registered on `git zf commit`.
- The comments that explain a run with a foreign command go too
  (`checkIssueFlag`, `prDepsFor`, `mergeDepsFor`, `CloseIssue`, the two
  `StringFlag, not GetString` notes).

### 4. Shared logic moves to `cmd/issueflow`

Tests follow the function they exercise. A test that needs its package's rig
stays there and calls the moved function, as `TestTrackPlain` in
`cmd/branch/track_e2e_test.go` already does for `issueflow.TrackPlain`.

**a. The pull-request step.** From `cmd/branch/pr.go` into the existing
`cmd/issueflow/pullrequest.go` (93 lines today; the result stays far under
the 500-line limit), names unchanged: `PullRequestDraft`, `PullRequestForm`,
`OpenPullRequest`, `PullRequestDraftFor`, `HuhPullRequestForm`,
`HuhPullRequestConfirm`. `cmd/branch` keeps `prCmd`, `prDeps` and `runPr`;
`cmd/commit` stops importing `cmd/branch` (`cmd/commit/pullrequest_test.go`
included).

- `TestOpenPullRequest` and `TestPullRequestDraftFor` move to
  `cmd/issueflow`. The second stands on `newMergeRig`, a `cmd/branch` rig,
  and is rebuilt on what the `cmd/issueflow` tests use (`newChainRepo`,
  `newPushedRepo`). `newChainRepo` initialises `main` where `newMergeRig`
  has `master`: the expected base branches change with the rig.
- `scriptedPullRequestForm` (`cmd/branch/pr_test.go`) stays in `cmd/branch`:
  `pr_e2e_test.go` uses it throughout. The moved tests get their own stub;
  `PullRequestForm` is a func type, a literal is enough.
- `TestRunPr_*` and `TestPrCmd` stay.

**b. Track.** One function, `issueflow.Track(ctx, client, cfg, sp, name)`,
next to `TrackPlain`:

- a git-zf name (`branch.Parse` accepts it) is recorded in progress: today's
  `runTrackDeveloper` (best-effort fetch of the branch chains, "already
  tracked" for a record not closed, else `branch.Start`, `branch.Push`, the
  same two messages);
- any other name goes to `TrackPlain` when `sp` is not nil;
- with a nil `sp` it returns `issueflow.ErrNotTrackable` (moved from
  `cmd/review`), which `review`'s `runTrack` words as today.

`cmd/review/track.go` keeps `TrackCmd` and `runTrack` (the detached-HEAD
check, the wording). `cmd/branch/track.go` goes: the table's `track` entry
calls `issueflow.Track`. The "try `TrackBranch`, fall back to `TrackPlain`"
written in both packages exists once.

- `TestTrackBranch` and `TestReviewTrack_ReviewBranchNameRefused`
  (`cmd/review/review_e2e_test.go`) call `review.TrackBranch`: they become
  tests of `issueflow.Track` with a nil prompter, expecting
  `issueflow.ErrNotTrackable` where they expect `ErrNotTrackable` today.
- `cmd/branch/track_e2e_test.go` calls `trackBranch` once (a git-zf name from
  the table): it calls `issueflow.Track`.
- One new test drives `issueflow.Track` with a prompter on a plain name: the
  fallback to `TrackPlain`, now inside `Track`, is covered where it lives.

**The accepted difference: `track` builds no tracker.** `runTrack` never
used the tracker `withDeps` built for it, nor did `review.TrackBranch` the
one of `newReviewDeps`. `TrackCmd` now opens its client itself
(`cmdutil.NewClientForCmd`) and the table calls `issueflow.Track`. With a
tracker that fails to initialise, the line `warning: init tracker: …` no
longer prints for `review track`, `issue track`, `branch track` or the
table's entry: the same everywhere, about a tracker the command does not use.

### 5. The root lends what one group opens in another

- `cmd/branch` receives the two actions its table opens elsewhere as funcs,
  through its constructor: `issue close` for a row and the log of a ref.
  Neither takes a `*cobra.Command`.
- The client and its streams are opened per run, in `runTable`, not when the
  root builds the group. So the injected funcs take them as parameters: the
  log gets the run's `*git.Client`, the close a fresh `*pkg.IO` (never the
  table client's `IO()`, see step 3). `runTable` wraps each into the
  `closeIssue` / `log` func of `tableDeps`; the close wrapper calls
  `cmdutil.IOForCmd(cmd)` inside the closure, once per close, so that a close
  left half-way shares nothing with the next one when the table reopens.
- A nil func in `tableDeps` removes the entry. `runTable` therefore wraps an
  injected func **only when it is not nil**: a closure around a nil func is
  not nil, keeps the entry and panics when picked. One test builds the group
  with no action and checks both entries are absent.
- `cmd/root.go` fills them from `cmd/issue` and `cmd/log`, in closures that
  capture a local `cfg := appConfig`: the package variable is overwritten by
  each `GetRootCmd` call. One test in package `cmd` fails when the root
  leaves an action unset.
- `review.TrackCmd` stays in `cmd/review` (the review menu lists it, its
  help is the review workflow's). `cmd/issue` and `cmd/branch` stop calling
  it; `cmd/root.go` registers one instance under each of `issue` and
  `branch`. Help lists subcommands sorted, so nothing moves.
  - The test that `branch track` exists (`cmd/branch/branch_test.go`) moves
    to the tests of package `cmd`. It checks that `review track`,
    `issue track` and `branch track` are three distinct commands, each with
    its own `CommandPath()`: one `*cobra.Command` added to two parents keeps
    a single parent and breaks help and docgen.
  - The doc comment of `TrackCmd` ("Both command groups call this
    constructor") and the comment "The registration order is also the menu
    order" (`cmd/branch/branch.go:44`) are stale and rewritten.

### 6. Lock it

- `.golangci.yml`, three `depguard` rules, each with its own `files` globs
  (golangci-lint v2.15.0 is the installed version; confirm the syntax against
  it):
  - *command packages*: files `**/cmd/*/*.go` except `**/cmd/*flow/*.go` and
    `**/cmd/cmdutil/*.go`. They may import, under `cmd/`, the flow packages
    and `cmd/cmdutil` only. The glob must not catch `cmd/*.go`: the
    composition root imports them all.
  - *flow packages*: files `**/cmd/*flow/*.go`. They may import, under
    `cmd/`, other flow packages only; `github.com/spf13/cobra` and
    `github.com/spf13/pflag` are denied.
  - *`cmd/cmdutil`*: files `**/cmd/cmdutil/*.go`. It imports nothing under
    `cmd/`: the whole tree is denied, with no exception to write (a package
    does not import itself).
- Preferred form: deny the whole `github.com/piprim/git-zf/cmd` tree and
  allow the exceptions (`list-mode: lax`, the more specific entry wins), so
  that a new command package is refused without touching the config and a
  new flow package fails loudly until it is allowed. If the installed
  depguard cannot express that, enumerate the eleven command packages
  (`branch`, `commit`, `completion`, `config`, `init`, `install`, `issue`,
  `log`, `review`, `uninstall`, `version`) with exact-match entries (a
  trailing `$`: `cmd/issue` is a prefix of `cmd/issueflow`) and say in
  `CLAUDE.md` that a new command package is added there.
- A rule whose glob matches nothing passes in silence. **Each rule is
  proven to bite**: a forbidden import added by hand fails `make lint`, then
  is removed.
- `CLAUDE.md`: the Architecture section states the four rules and that
  `cmdutil` is a leaf; "Testing the menus" loses the parent-command paragraph
  and the `cmdutil.StringFlag` sentence; the pull-request, branch-table and
  start-flow sections name the moved symbols and the right test commands.
- `ROADMAP.md` is the user's: untouched.

## Verification

After every step:

    mise exec -- go build ./... && mise exec -- go test ./...
    make lint
    make docs-check

After step 1, the help, completion and pages diff described there.

Nothing below is left to a hand-check list (decided with the user on
2026-12-11): each line is pinned by a test that runs the real command or the
real screen model with a scripted prompter.

| What must still work | Test |
| --- | --- |
| home screen: each key runs its command and the screen comes back; a failing action prints `error: <name>: …` | `TestRunHome`, `TestHomeEntries` |
| review menu: each entry runs as itself; Esc leaves | `TestRunMenu`, `TestReviewRootCmd` |
| branch table: pull request, new branch, merge, close issue, log, track | `TestRunBranchAction`, `TestRunKey`, `TestTableDepsFor`, `TestGetRootCmd_LendsBranchActions` |
| the close run from the table has its own streams (its spinner) | `TestTableDepsFor` |
| `commit --issue 12`, and `commit` from the home screen | `TestCommitCmd_Issue` |
| `issue close --base`, `issue start --variant --parent`, `branch new --variant`, `branch pr --yes` | `TestCloseCmd_BaseFlag`, `TestStartCmd_VariantAndParentFlags`, `TestNewCmd_VariantFlag`, `TestPrCmd_YesRefused` |
| `--push` / `--no-push` on `commit`, `issue close`, `branch merge`, `branch pr`, `review request`, `approve`, `reject` | `TestCommitCmd_PushFlags`, `TestCloseCmd_PushFlags`, `TestMergeCmd_PushFlags`, `TestPrCmd_PushFlags`, `TestReviewCmd_PushFlags` |
| bash completion of `git zf` and `git-zf` | `TestCompletionBash_GitSubcommand` (and the user's check after step 1) |

What only a terminal shows is one smoke run at the end: open `git zf`, run one
action from the home screen, one from the review menu and "close issue" from
the branch table, and see the forms and the spinner draw.

## Left to the builder

- Names and exact signatures: the constructor argument of `cmd/branch`, the
  `*pkg.IO` client constructors, the bound variables.
- How the help baseline of step 1 is captured.
- Whether a moved test lands in `cmd/issueflow` or stays on its package's rig
  and calls the moved function.
- The seams of the two tests of step 5. A suggestion: a `tableDepsFor`
  helper in `cmd/branch` that builds `tableDeps` without opening the table,
  and a `branchActions(cfg)` helper in `cmd/root.go`.

## Decisions that are the author's, not the user's

The user picked approach 2 and asked for a clean, readable result. These
follow from that but were not discussed one by one:

1. Cobra is upgraded first, not last, and the six steps run in the order
   written.
2. Rule 4 as worded: a command may be passed along inside its own package, so
   the `xxxRunE(cmd, …)` methods and five same-package helpers stay as they
   are, and step 3 is the table and no more.
3. Flags of the table are bound to variables (`StringVar`, `BoolVar`) rather
   than read by name; `pushflow.ReadFlags` is deleted and `cmd/review` reads
   the push flags only on the three subcommands that define them.
4. The builder stops after each step for the user to review and commit.
5. `TrackCmd` stays in `cmd/review` and the root registers it under `issue`
   and `branch`: those two groups are complete only once the root has built
   them, as `branch` is for its two lent actions.
6. `track` builds no tracker: the `warning: init tracker` line no longer
   prints for it, from any of its four entry points.
7. `depguard` enforces the rules for production code; test files are not
   covered.
8. `cmd/issueflow` is not split, though it grows.
