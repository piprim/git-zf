# Untangle the `cmd/` tree — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Command packages stop importing each other, a Cobra command never leaves its package, Cobra moves to v1.10.2, and the linter enforces it, with no change a user can see.

**Architecture:** Package `cmd` is the composition root and lends one group what it opens in another. Logic two groups share moves to `cmd/issueflow`. Flags are bound to typed variables where they are defined; a menu runs a subcommand as itself (`SetContext`), which removes every "tolerant" flag read.

**Tech Stack:** Go 1.25 (through `mise exec --`), Cobra v1.1.3 → v1.10.2, golangci-lint v2.15.0 (`depguard`, `staticcheck`, `revive`), GitNexus.

**Spec:** `docs/superpowers/specs/2026-12-11-cmd-untangle-design.md`. Read it first: the plan argues from it. Spec step N maps to: step 1 → Task 1, step 2 → Task 2, step 3 → Tasks 3 and 4, step 4 → Task 5, step 5 → Task 6, step 6 → Task 7.

## Global Constraints

- No change a user can see: command set, flags, help text, prompts, output, exit codes. The two accepted exceptions are in Task 1 (what Cobra changes, shown to the user) and Task 5 (`track` builds no tracker).
- Tasks run in the order written.
- Run Go through mise: `mise exec -- go …`.
- Tests wrap every distinct assertion in `t.Run("label", …)`.
- GitNexus before each edit of a symbol: `impact({target, direction: "upstream"})`; report HIGH/CRITICAL to the user before editing; `risk: UNKNOWN` is confirmed with a text search. Renames go through its `rename`.
- Never `git commit`, never a worktree: work in place on the current branch. **Stop at every "Hand over" step** and wait for the user, who reviews and commits.
- `revive`: at most five arguments per function, at most 500 lines per non-test file. `staticcheck`: no deprecated API.
- `.golangci.yml` has `tests: false`: lint does not see test files.
- Two clients never share one `*pkg.IO` (`Spin` replaces `Out` and `Err` in place).
- No `*cobra.Command` in a struct or a context. No interface with one implementation, no generic `RunE` wrapper, no new package.
- The E2E suites stay green without a weakened assertion.

**The check block** (referred to as "run the checks" below):

    mise exec -- go build ./... && mise exec -- go test ./...
    mise exec -- make lint
    mise exec -- make docs-check

Expected: all three pass, no output from `go build`. Wherever a task says `make …`, run it as `mise exec -- make …`: the Makefile calls bare `go`.

**Naming:** a `*pkg.IO` parameter is named `ioStreams`, as in `git/git.go` and `internal/pkg/helper.go`. Never `io`: `revive`'s `import-shadowing` is on and several of the files import `io`.

**The hand-over block** (referred to as "hand over" below): run the checks; run GitNexus `detect_changes({scope: "all"})` and re-run it if `partial` or `truncated`; write a conventional commit message (subject, then a bulleted body with backticked identifiers) to `COMMIT_MSG` at the repo root; list the changed files to the user; stop.

## Review Focus

Inputs the spec implies and that are most likely to bite, each pinned by a test or a check in the task that owns the code:

1. A mistyped command or flag (`git zf isue`, `git zf commit --nosuch`) and `git zf help <cmd>`: the user expects the same message and exit code after the Cobra upgrade. → Task 1, baseline.
2. A menu inside a menu (home screen → `review` → `request`): the leaf expects a context and the terminal's streams. → Task 2, test.
3. `git zf commit --issue ""` and `git zf branch pr -y`: an explicitly empty value and a shorthand must survive the move from by-name reads to bound variables. → Task 4, tests.
4. A branch table opened by a group that was lent no action: the user expects no "close issue" or "log" entry, never a panic. → Task 6, test.
5. A `depguard` rule whose glob matches no file: lint passes and the rule guards nothing. → Task 7, each rule proven to bite.

---

### Task 1: Cobra v1.1.3 → v1.10.2

**Files:**
- Modify: `go.mod`, `go.sum`
- Modify: `cmd/completion/completion.go:44`
- Possibly regenerated: `website/docs/reference/commands/*.md`
- Scratch (not in the repo): `helpdump.sh` and its outputs, in the session's scratch directory

**Interfaces:**
- Produces: `(*cobra.Command).SetContext`, used by Task 2.

`S` below is your session's scratch directory. Shell variables do not persist between calls, so each block sets it; replace the value if your session's differs from the one that wrote this plan.

- [ ] **Step 1: Write the baseline script** at `$S/helpdump.sh`

```bash
#!/usr/bin/env bash
# usage: helpdump.sh <binary> > out.txt   (run from an empty dir, HOME empty)
bin=$1
dump() {
  echo "### $* --help"; "$bin" "$@" --help 2>&1; echo "exit=$?"
  "$bin" "$@" --help 2>&1 |
    awk '/^Available Commands:/{f=1;next} /^$/{f=0} f{print $1}' |
    while read -r sub; do [ "$sub" = help ] || dump "$@" "$sub"; done
}
dump
for args in "help" "help issue" "isue" "commit --nosuch" "completion" "completion nosuch"; do
  echo "### $args"; "$bin" $args 2>&1; echo "exit=$?"
done
for sh in bash zsh fish powershell; do echo "### completion $sh"; "$bin" completion "$sh" 2>&1; done
```

- [ ] **Step 2: Capture the baseline**

```bash
S=/tmp/claude-1000/s/986059606434/scratchpad
mise exec -- go build -o $S/git-zf-before .
mkdir -p $S/empty $S/home && (cd $S/empty && HOME=$S/home bash $S/helpdump.sh $S/git-zf-before > $S/before.txt)
make docs-gen && git status --short website/docs/reference/commands
```

Expected: `before.txt` holds a `###` block per command; `git status` prints nothing (the pages are current).

- [ ] **Step 3: Upgrade**

Run: `mise exec -- go get github.com/spf13/cobra@v1.10.2 && mise exec -- go mod tidy`
Expected: `go.mod` has `github.com/spf13/cobra v1.10.2`, `github.com/spf13/pflag v1.0.9`, `github.com/inconshreveable/mousetrap v1.1.0`.

- [ ] **Step 4: Replace the deprecated argument check** in `cmd/completion/completion.go`

`Args: cobra.ExactValidArgs(1)` becomes `Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs)`.

- [ ] **Step 5: Run the checks**; fix any other `SA1019` deprecation `make lint` reports the same way (its replacement, no behaviour change).

- [ ] **Step 6: Capture again and diff**

```bash
S=/tmp/claude-1000/s/986059606434/scratchpad
mise exec -- go build -o $S/git-zf-after .
(cd $S/empty && HOME=$S/home bash $S/helpdump.sh $S/git-zf-after > $S/after.txt)
diff $S/before.txt $S/after.txt > $S/help.diff; make docs-gen; git diff --stat website/docs/reference/commands
grep -c "__start_git-zf" <($S/git-zf-after completion bash)
```

Expected: the last command prints at least `2` (Cobra's definition and `gitBridge`'s call). In the bash script, `COMP_WORDS`, `COMP_CWORD`, `COMP_LINE` and `COMP_POINT` are still read. `TestCompletionBash_GitSubcommand` already runs real bash against `__start_git-zf` and `_git_zf`: it passing in step 5 is the stronger proof where bash-completion is installed (check it did not skip).

- [ ] **Step 7: Hand over.** Show the user every hunk of `help.diff` outside the four `### completion <shell>` blocks and every changed page, or say there is none. Ask them to check by hand that `git zf <TAB>` and `git-zf <TAB>` complete in bash. Suggested subject: `chore(deps): upgrade cobra to v1.10.2`. **Do not start Task 2 until the user has accepted the differences.**

---

### Task 2: A menu runs a subcommand as itself

**Files:**
- Modify: `cmd/cmdutil/menu.go` (`runAction`, the comments of `RunMenu` and `RunSub`)
- Modify: `cmd/home.go:56-59`, `cmd/issue/issue.go:35` (comments)
- Test: `cmd/cmdutil/menu_test.go`, `cmd/home_test.go`, `cmd/branch/branch_test.go:134,201`, `cmd/issue/start_test.go:44`, `cmd/commit/commit_issue_test.go:771`, `cmd/issue/close_test.go`

**Interfaces:**
- Consumes: `(*cobra.Command).SetContext` (Task 1).
- Produces: a subcommand's `RunE` always receives the command that defines its flags. Tasks 3 and 4 rely on it.

- [ ] **Step 1: Write the failing tests** in `cmd/cmdutil/menu_test.go`

`newParent` primes with `parent.SetContext(t.Context())` instead of the `ExecuteContext` trick. In `TestRunMenu`, the subtest "dispatches to the picked subcommand with the parent command" becomes:

```go
t.Run("runs the picked subcommand as itself, holding the parent's context", func(t *testing.T) {
	// … same setup …
	if gotIssue != issue {
		t.Errorf("issue RunE received %v, want the subcommand itself", gotIssue)
	}
	if gotIssue.Context() != parent.Context() {
		t.Error("the subcommand does not hold the parent's context")
	}
})
```

Add two subtests:

```go
t.Run("a subcommand writes where the parent's output is set", func(t *testing.T) {
	// sub's RunE does fmt.Fprint(cmd.OutOrStdout(), "hello"); parent from newParent
	// after RunMenu picking it: out.String() contains "hello"
})
t.Run("a menu inside a menu: the leaf holds the context and the streams", func(t *testing.T) {
	// leaf records its cmd and does fmt.Fprint(c.OutOrStdout(), "leaf");
	// mid.RunE = func(c, _) { return RunMenu(c, "mid:", []*cobra.Command{leaf}, pickLeaf) }
	// mid.AddCommand(leaf); parent, out := newParent(t, mid); RunMenu(parent, …, pick "mid")
	// want: got == leaf && got.Context() == parent.Context() && out.String() contains "leaf"
})
```

In `cmd/home_test.go`: `homeCmd` primes with `SetContext`; the subtest is renamed "runs the picked command as itself and asks again" and asserts `len(ran) == 1 && ran[0] == commit && ran[0].Context() == cmd.Context()`.

- [ ] **Step 2: Run them to see them fail**

Run: `mise exec -- go test ./cmd/cmdutil/... ./cmd/ -run "TestRunMenu|TestRunSub|TestRunHome" -v`
Expected: FAIL on "want the subcommand itself" and on `ran[0] == commit`.

- [ ] **Step 3: Change `runAction` in `cmd/cmdutil/menu.go`**

`sub.SetContext(cmd.Context())`, then `sub.RunE(sub, nil)`. The failure line still goes to `cmd.ErrOrStderr()`. Rewrite the doc comments of `RunMenu` and `RunSub`: the subcommand runs as itself, its flags hold their defaults because they are never parsed on this path, and it must be a child of `cmd` for its streams.

- [ ] **Step 4: Update the comments and the tests that play the old dispatch**

- `cmd/home.go` ("with cmd, the executing parent") and `cmd/issue/issue.go:35` ("The git zf menu runs this with the root command"): say "as itself".
- `cmd/branch/branch_test.go:134,201`, `cmd/issue/start_test.go:44`, `cmd/commit/commit_issue_test.go:771`: `sub.SetContext(t.Context())` then `sub.RunE(sub, nil)`. Not `cmdutil.RunSub`: it prints the error and returns nil, and these tests assert on the error.
- `cmd/commit/commit_issue_test.go:927-935` ("from the home screen a stored key is read and left alone") primes a synthetic parent with `ExecuteContext`: it runs the commit command as itself with `SetContext`, as the home screen now does.
- The three "InteractiveDispatch" tests guard a dispatch that no longer exists. Each loses its "root command defines no --<flag> flag" subtest and its doc comment about the parent, keeps "<sub> still defines --<flag>", and its RunE subtest becomes "<sub> run as itself fails outside a repository" (error not nil):
  - `TestNewRunE_InteractiveDispatch` (`cmd/branch/branch_test.go`) → `TestNewCmd_Flags`;
  - `TestStartRunE_InteractiveDispatch` (`cmd/issue/start_test.go`) → `TestStartCmd_Flags`;
  - `TestCloseRunE_InteractiveDispatch` (`cmd/issue/close_test.go`) → `TestCloseCmd_Flags`: its root-dispatch subtest (`closeRunE(root, nil)`) is deleted; its two `StringFlag` subtests stay until Task 4.
  - `TestPrCmd` (`cmd/branch/branch_test.go:190`): "pr's RunE on the root command tolerates the undefined flags" becomes "pr run as itself fails outside a repository".

- [ ] **Step 5: Run the checks.**

- [ ] **Step 6: Hand over.** Suggested subject: `refactor(cmdutil): run a menu's subcommand as itself`.

---

### Task 3: Streams and push flags (spec step 3, first half)

**Files:**
- Modify: `cmd/cmdutil/git.go`
- Create: `cmd/cmdutil/pushflags.go`, `cmd/cmdutil/pushflags_test.go`, `cmd/cmdutil/git_test.go`
- Modify: `cmd/pushflow/pushflow.go` (delete `AddFlags`, `ReadFlags`, the Cobra import; they have no test in `cmd/pushflow`)
- Modify: `cmd/branch/merge.go`, `cmd/branch/pr.go`, `cmd/branch/branch.go` (table closures), `cmd/commit/commit.go`, `cmd/issue/close.go`, `cmd/review/deps.go`, `cmd/review/request.go`, `cmd/review/approve.go`, `cmd/review/reject.go`
- Delete: `cmd/commit/commit_push_test.go`

**Interfaces:**
- Produces (`cmd/cmdutil`):

```go
// IOForCmd returns a fresh *pkg.IO on cmd's streams. Never share one between two clients.
func IOForCmd(cmd *cobra.Command) *pkg.IO
func NewClient(ioStreams *pkg.IO, cfg *config.AppConfig) (*git.Client, error)
func NewMainClient(ioStreams *pkg.IO, cfg *config.AppConfig) (mainClient *git.Client, invokedFrom string, err error)
// NewClientForCmd and NewMainClientForCmd keep their signatures: NewClient(IOForCmd(cmd), cfg).

type PushFlags struct{ Push, NoPush bool }
// AddPushFlags registers --push and --no-push on cmd, bound to f.
func AddPushFlags(cmd *cobra.Command, f *PushFlags)
```

- Produces (`cmd/branch`): `func (b Branch) mergeDepsFor(c *git.Client, pf cmdutil.PushFlags) mergeDeps`; `func (b Branch) prDepsFor(c *git.Client, pf cmdutil.PushFlags, yes bool) (prDeps, error)` (`yes` is still read with `StringFlag` by the caller until Task 4).
- Produces (`cmd/review`): `func buildReviewDeps(cmd *cobra.Command, cfg *config.AppConfig) (reviewDeps, error)`.
- Unchanged: `pushflow.ResolveFlags(push, noPush, propose bool)`; the `push, noPush bool` fields of `closeDeps`, `mergeDeps`, `prDeps`, `reviewDeps`.

- [ ] **Step 1: Write the failing tests**

`cmd/cmdutil/git_test.go`:

```go
func TestIOForCmd(t *testing.T) {
	// cmd with SetIn/SetOut/SetErr on three distinct buffers
	t.Run("holds the command's three streams", …)   // io.In, io.Out, io.Err are those buffers
	t.Run("is a fresh value at each call", …)       // IOForCmd(cmd) != IOForCmd(cmd) (pointers)
}
```

`cmd/cmdutil/pushflags_test.go`:

```go
func TestAddPushFlags(t *testing.T) {
	// new := func(args ...string) PushFlags { cmd; var f; AddPushFlags(cmd, &f); cmd.ParseFlags(args); return f }
	t.Run("no flag leaves the zero value", …)        // PushFlags{}
	t.Run("--push sets Push", …)                     // PushFlags{Push: true}
	t.Run("--no-push sets NoPush", …)                // PushFlags{NoPush: true}
	t.Run("the usage texts are the ones of pushflow.AddFlags", …)
	// "push the resulting branch to the remote after the action (skips the prompt)"
	// "skip the post-action push proposal"
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `mise exec -- go test ./cmd/cmdutil/... -run "TestIOForCmd|TestAddPushFlags" -v`
Expected: FAIL to compile, `undefined: IOForCmd`, `undefined: AddPushFlags`.

- [ ] **Step 3: Implement the `cmdutil` functions** of the Interfaces block. `NewMainClient` is today's `NewMainClientForCmd` body on `NewClient`.

- [ ] **Step 4: Run them to see them pass** (same command). Expected: PASS.

- [ ] **Step 5: Move every command to `AddPushFlags`**

Each constructor declares `var pf cmdutil.PushFlags`, calls `cmdutil.AddPushFlags(cmd, &pf)` where it called `pushflow.AddFlags(cmd)`, and passes `pf` on:

| Constructor | What receives `pf` |
| --- | --- |
| `Branch.mergeCmd` | `b.mergeRunE(cmd, pf)` → `b.mergeDepsFor(c, pf)` |
| `Branch.prCmd` | `b.prDepsFor(c, pf, yes)` |
| `Commit.GetRootCmd` | `c.runE(cmd, flags, pf)` → `proposeCommitPush(cmd, client, cfg, pf)` (it keeps `cmd` for its context and its own `--yes`) |
| `Issue.getCloseCmd` | `i.closeRunE(cmd, args, pf)`: `deps.push, deps.noPush = pf.Push, pf.NoPush` |
| `Review.getRequestCmd`, `getApproveCmd` | first line of the `withDeps` closure: `deps.push, deps.noPush = pf.Push, pf.NoPush` |
| `Review.getRejectCmd` | the same line, right after its own `buildReviewDeps` call (it does not use `withDeps`) |

- `cmd/branch/branch.go`, the table's `pr` and `merge` closures: pass `cmdutil.PushFlags{}` (and `false` for `yes`).
- `issue.CloseIssue`: drop its `pushflow.ReadFlags(cmd)` line (the flags are false for a caller outside `issue close`); it still takes `cmd` until Task 4.
- `cmd/review/deps.go`: `buildReviewDeps(cmd, cfg)` no longer reads the flags nor takes a context; `withDeps` and `getRejectCmd` follow.
- Delete `pushflow.AddFlags` and `pushflow.ReadFlags`; `cmd/pushflow` must no longer import `github.com/spf13/cobra`.
- Delete `cmd/commit/commit_push_test.go`. `TestCommitPushDecision` builds a synthetic command, not `commit`'s: it tested `ReadFlags` feeding `ResolveFlags`, and pflag parsing `-y`. `TestAddPushFlags` (here) and `TestResolveFlags` (`cmd/pushflow`) cover both halves. Tell the user at the hand-over of Task 4 that this file went.

- [ ] **Step 6: Run the checks.**

Also run: `grep -rn "spf13/cobra" cmd/pushflow/ ; grep -rn "ReadFlags\|pushflow.AddFlags" --include=*.go cmd`
Expected: no output.

No hand-over here: Task 4 completes spec step 3.

---

### Task 4: Flags read by name and foreign commands (spec step 3, second half)

**Files:**
- Modify: `cmd/branch/branch.go` (`newCmd`, `newRunE`, the table's `closeIssue` closure), `cmd/branch/pr.go` (`prCmd`)
- Modify: `cmd/issue/close.go` (`getCloseCmd`, `closeRunE`, `CloseIssue`, `buildCloseDeps`), `cmd/issue/start.go`
- Modify: `cmd/issueflow/start.go` (`BuildStartDeps`)
- Modify: `cmd/commit/commit.go` (`GetRootCmd`, `runE`, `checkIssueFlag`)
- Modify: `cmd/cmdutil/git.go` (delete `StringFlag`)
- Test: `cmd/commit/commit_issue_test.go`, `cmd/issue/close_test.go`, `cmd/branch/pr_e2e_test.go`

**Interfaces:**
- Consumes: `cmdutil.IOForCmd`, `cmdutil.NewMainClient`, `cmdutil.PushFlags` (Task 3).
- Produces:

```go
// cmd/issue
func CloseIssue(ctx context.Context, ioStreams *pkg.IO, cfg *config.AppConfig, issueSlug, branchName string) error
func buildCloseDeps(ctx context.Context, ioStreams *pkg.IO, cfg *config.AppConfig) (closeDeps, error)
func (i Issue) closeRunE(cmd *cobra.Command, args []string, base string, pf cmdutil.PushFlags) error

// cmd/issueflow
func BuildStartDeps(client *git.Client, cfg *config.AppConfig, flags issue.IssueStartFlags) (StartDeps, error)

// cmd/commit
type commitInput struct {
	push       cmdutil.PushFlags
	issueGiven bool   // --issue was passed, even empty
	issue      string // its raw value
}
func (c Commit) runE(cmd *cobra.Command, flags tui.CommitOption, in commitInput) error
func checkIssueFlag(ctx context.Context, c *git.Client, given bool, raw string) (issueFlag, error)
```

- [ ] **Step 1: Write the failing tests**

`cmd/commit/commit_issue_test.go`: the five `checkIssueFlag` calls take `(ctx, c, given, raw)`; the `checked` helper (line ~350) reads `given` and `raw` from `issueCmd(t, args...)` (`Flags().Changed("issue")`, `Flags().GetString("issue")`), so its callers do not change. Delete the subtest "a command that does not define the flag leaves a stored key alone". `issueCmd` stays. `TestCommitCmd_Issue` already plays `--issue ""` and no `--issue` through the real command: it must stay green unchanged, and is what pins the bound `--issue`.

`cmd/branch/pr_e2e_test.go` (not parallel: it changes directory). `runPr` checks the tracker and the forge before `--yes`, and `prCmd` opens the repository first, so the test needs both:

```go
func TestPrCmd_YesRefused(t *testing.T) {
	// r := newMergeRig(t); r.cfg.IssueTracker = the fake tracker config pr_e2e_test.go:184 already builds;
	// t.Chdir(r.dir)
	for _, flag := range []string{"--yes", "-y"} {
		t.Run(flag+" is refused: a pull request needs a title", func(t *testing.T) {
			// root := New(r.cfg).GetRootCmd(); root.SilenceUsage, root.SilenceErrors = true, true (the real root's
			// PersistentPreRun does it); root.SetArgs([]string{"pr", flag}); err := root.ExecuteContext(t.Context())
			// err != nil && strings.Contains(err.Error(), "a pull request needs a title: run without --yes")
		})
	}
}
```

It passes before the change (the by-name read works on `branch pr` itself): it is a guard for the rebinding, written first and run before and after.

- [ ] **Step 2: Run them to see them fail**

Run: `mise exec -- go test ./cmd/commit/... ./cmd/branch/... -run "TestIssueFlag|TestCommitCmd_Issue|TestPrCmd" -v`
Expected: FAIL to compile in `cmd/commit` (`checkIssueFlag` arity); `TestPrCmd_YesRefused` PASS.

- [ ] **Step 3: Bind the flags and type the handlers**

- `Commit.GetRootCmd`: `--issue` bound with `f.StringVar(&issueRaw, "issue", "", <same usage>)`; the closure builds `commitInput{push: pf, issueGiven: cmd.Flags().Changed("issue"), issue: issueRaw}`. `checkIssueFlag` returns the zero `issueFlag` when `!given`; its doc comment loses the home-screen paragraph.
- `Branch.prCmd`: `--yes` bound with `BoolVarP(&yes, "yes", "y", false, <same usage>)`.
- `Branch.newCmd`: `--variant` bound with `StringVar`; the closure calls `b.newRunE(cmd, variant)`.
- `Issue.getStartCmd`: `--variant` and `--parent` bound with `StringVar`; `startRunE` keeps its signature.
- `Issue.getCloseCmd`: `--base` bound with `StringVar`; `RunE` is a closure calling `i.closeRunE(cmd, args, base, pf)`, which passes `cmdutil.IOForCmd(cmd)` to `buildCloseDeps`.
- `BuildStartDeps` takes the client; its doc comment no longer says "from a cobra command" nor "if the repo cannot be opened". Its two callers open it with `cmdutil.NewClientForCmd(cmd, cfg)` and keep today's error text: `startRunE` returns the client error as is (`//nolint:wrapcheck // already names the cause`, as `cmd/branch/branch.go:137`), `newRunE` wraps it in `build start deps: %w`. `cmd/issueflow` must no longer import Cobra or `cmd/cmdutil`.
- `cmd/branch/branch.go`, the table's `closeIssue` closure: `issuecmd.CloseIssue(ctx, cmdutil.IOForCmd(cmd), b.appConfig, slug, name)`, with `IOForCmd` called inside the closure.
- Delete `cmdutil.StringFlag`, the two `StringFlag` subtests of `TestCloseCmd_Flags` (`cmd/issue/close_test.go`; drop the imports they alone used), and every comment that explains a foreign command (`prDepsFor`, `mergeDepsFor`, `CloseIssue`, `closeRunE`, the two "StringFlag, not GetString" notes).

- [ ] **Step 4: Run the tests of step 2 again.** Expected: PASS.

- [ ] **Step 5: Run the checks.**

Also run: `grep -rn "StringFlag" --include=*.go cmd ; grep -rn "spf13/cobra\|cmd/cmdutil" cmd/issueflow/*.go | grep -v _test.go`
Expected: no output.

- [ ] **Step 6: Hand over.** Every flag this step rebinds is pinned by a test that runs the real command (added at the user's request, 2026-12-11: no hand-check list): `TestCloseCmd_BaseFlag`, `TestCloseCmd_PushFlags`, `TestStartCmd_VariantAndParentFlags` (`cmd/issue/flags_e2e_test.go`), `TestNewCmd_VariantFlag`, `TestMergeCmd_PushFlags` (`cmd/branch/new_flags_e2e_test.go`), `TestPrCmd_YesRefused`, `TestPrCmd_PushFlags`, `TestCommitCmd_PushFlags`, `TestReviewCmd_PushFlags`. Four command groups got a prompter seam for them, as `Commit.fillForm`: `Review.prompter`, `Branch.startPrompter`, `Branch.mergePrompter`, `Issue.closePrompter`. Tell the user `cmd/commit/commit_push_test.go` was deleted (Task 3). Suggested subject: `refactor(cmd): bind flags where they are defined, keep commands in their package`.

---

### Task 5: Shared logic moves to `cmd/issueflow` (spec step 4)

**Files:**
- Modify: `cmd/issueflow/pullrequest.go`, `cmd/issueflow/track.go`
- Modify: `cmd/branch/pr.go`, `cmd/branch/branch.go` (the table's `track` closure), `cmd/commit/commit.go`, `cmd/commit/pullrequest.go`, `cmd/review/track.go`
- Delete: `cmd/branch/track.go`
- Test: `cmd/issueflow/pullrequest_test.go`, `cmd/issueflow/track_test.go` (create if absent), `cmd/branch/pr_test.go`, `cmd/branch/track_e2e_test.go`, `cmd/commit/pullrequest_test.go`, `cmd/review/review_e2e_test.go`, `cmd/review/track_plain_e2e_test.go`, `cmd/review/legacy_branch_e2e_test.go`

**Interfaces:**
- Produces (`cmd/issueflow`), moved with names and signatures unchanged: `PullRequestDraft`, `PullRequestForm`, `OpenPullRequest`, `PullRequestDraftFor`, `HuhPullRequestForm`, `HuhPullRequestConfirm`.
- Produces (`cmd/issueflow`):

```go
// ErrNotTrackable is Track's answer for a name that is not <id>@<type>@<slug> when it has no prompter.
var ErrNotTrackable = errors.New("branch name is not <id>@<type>@<slug>")

// Track records name as a branch in progress. A git-zf name is recorded for
// its issue (a closed record is reopened); any other name goes to TrackPlain
// when sp is not nil, and is ErrNotTrackable otherwise.
func Track(ctx context.Context, c *git.Client, cfg *config.AppConfig, sp StartPrompter, name string) error
```

- Produces (`cmd/review`): `func runTrack(ctx context.Context, c *git.Client, cfg *config.AppConfig, sp issueflow.StartPrompter) error`.

- [ ] **Step 1: Write the failing tests in `cmd/issueflow`**

`pullrequest_test.go`: `TestOpenPullRequest` and `TestPullRequestDraftFor`, carried from `cmd/branch/pr_test.go` with their subtests and assertions unchanged, except: the form stub is a func literal of type `PullRequestForm`; the rig is `newChainRepo` (which is on `main`), so the expected base is `"main"` where the `cmd/branch` test has `"master"`, and `baseCfg` is called with `"main"`. `baseCfg` moves with them: it has no other caller in `cmd/branch`.

`track_test.go`:

```go
func TestTrack(t *testing.T) {
	t.Run("a git-zf name is recorded in progress", …)
	// local branch X.2@feat@part-two; Track(ctx, c, cfg, nil, name) == nil;
	// branch.Find(name): entry with Status == branch.StatusInProgress
	t.Run("a git-zf name already in progress is left alone", …)   // second call: nil, still one entry
	t.Run("a plain name without a prompter is ErrNotTrackable", …) // "spike"
	t.Run("a review branch name is ErrNotTrackable", …)            // "42@review"
	t.Run("a plain name with a prompter goes through TrackPlain", …)
	// "feat/login", the trackForm stub answering issue ID "77": nil;
	// branch.Load(ctx, c, "77") has one entry, Status == branch.StatusInProgress
}
```

The prompter of the last subtest is a stub in `track_test.go`, the pattern of `cmd/review/track_plain_e2e_test.go:17-25`: a struct embedding `StartPrompter` whose `PickIssueFromUser` returns a fixed `*issue.Issue`. `TrackPlain` needs `feat/login` to exist as a local branch, `cfg.CommitTypes` to hold the issue's type, and an answer about the remote: give the rig a bare origin, as `track_plain_e2e_test.go` does.

A closed record being reopened stays covered where it is: `TestTrack_Developer_ReopensAClosedBranch` (`cmd/review/legacy_branch_e2e_test.go`) goes through `runTrack` into `Track`.

- [ ] **Step 2: Run them to see them fail**

Run: `mise exec -- go test ./cmd/issueflow/... -run "TestTrack$|TestOpenPullRequest|TestPullRequestDraftFor" -v`
Expected: FAIL to compile, `undefined: Track`, `undefined: OpenPullRequest`.

- [ ] **Step 3: Move the pull-request step**

Cut the six symbols from `cmd/branch/pr.go` into `cmd/issueflow/pullrequest.go` (inside the package, `issueflow.PullRequestHead` and `issueflow.ResolveParentBranch` lose their qualifier). `cmd/branch/pr.go`, `cmd/commit/commit.go`, `cmd/commit/pullrequest.go` and `cmd/commit/pullrequest_test.go` qualify them with `issueflow.`; `cmd/commit` drops its import of `cmd/branch`. In `cmd/branch/pr_test.go`, delete the two moved tests and keep `scriptedPullRequestForm` (on `issueflow.PullRequestDraft` / `issueflow.PullRequestForm`).

- [ ] **Step 4: Write `issueflow.Track`**

Its git-zf branch is `runTrackDeveloper` of `cmd/review/track.go`, moved with its two messages verbatim and with its own best-effort fetch (`branch.Fetch`, on failure `warning: fetch branch refs: %v` on the client's stderr). Then:

- `cmd/review/track.go`: delete `TrackBranch`, `trackBranch`, `runTrackDeveloper`, `ErrNotTrackable`. `TrackCmd`'s `RunE` opens the client with `cmdutil.NewClientForCmd` (no `withDeps`: `track` builds no tracker) and calls `runTrack`, which keeps the detached-HEAD refusal and words `issueflow.ErrNotTrackable` with today's text (`current branch %q does not match the git-zf naming convention\n(expected <ID>@<type>@<slug>)`).
- `cmd/branch/track.go`: delete. The table's `track` closure calls `issueflow.Track(ctx, c, b.appConfig, issueflow.NewHuhStartPrompter(), name)`.
- `cmd/review/review_e2e_test.go`: delete `TestTrackBranch` and `TestReviewTrack_ReviewBranchNameRefused` (now in `TestTrack`).
- The nine `runTrack(ctx, rig.deps(), sp)` calls follow its new signature, `runTrack(ctx, rig.client, rig.cfg, sp)`: `cmd/review/review_e2e_test.go:902,945,971`, `cmd/review/track_plain_e2e_test.go:39,48,93`, `cmd/review/legacy_branch_e2e_test.go:40,133,167`.
- `cmd/branch/track_e2e_test.go:316`: call `issueflow.Track`.

- [ ] **Step 5: Run the tests of step 2 again.** Expected: PASS.

- [ ] **Step 6: Run the checks.**

Also run: `grep -rn "git-zf/cmd/branch\"" cmd/commit/ ; grep -rn "TrackBranch\|review.ErrNotTrackable" --include=*.go cmd`
Expected: no output.

- [ ] **Step 7: Hand over.** Tell the user the one accepted difference: `warning: init tracker: …` no longer prints for `track`. Suggested subject: `refactor(issueflow): hold the pull-request step and track`.

---

### Task 6: The root lends what one group opens in another (spec step 5)

**Files:**
- Create: `cmd/branch/actions.go` (`Actions`, `tableDepsFor`: `branch.go` is 563 lines and `revive` caps a file at 500 without comments and blanks, so the table's wiring leaves it)
- Modify: `cmd/branch/branch.go` (`Branch`, `New`, `GetRootCmd`, `runTable`)
- Modify: `cmd/issue/issue.go:44`, `cmd/review/track.go` (doc comment of `TrackCmd`)
- Modify: `cmd/root.go`
- Test: `cmd/branch/branch_test.go`, `cmd/branch/close_e2e_test.go:128`, `cmd/branch/pr_e2e_test.go`, `cmd/root_test.go`

**Interfaces:**
- Consumes: `issue.CloseIssue(ctx, ioStreams, cfg, slug, name)` (Task 4), `logcmd.RunLog(ctx, client, cfg.Log, ref, isTTY)` (exists), `review.TrackCmd(cfg)` (exists), `cmdutil.IOForCmd` (Task 3).
- Produces:

```go
// cmd/branch
// Actions are what the branch table opens in other command groups. The root
// fills them; a nil func removes the entry from the table.
type Actions struct {
	CloseIssue func(ctx context.Context, ioStreams *pkg.IO, issueSlug, branchName string) error
	Log        func(ctx context.Context, c *git.Client, ref string) error
}
func New(appConfig *config.AppConfig, actions Actions) Branch
// tableDepsFor is the production tableDeps of one run of the table.
func (b Branch) tableDepsFor(cmd *cobra.Command, c *git.Client, remote string) *tableDeps

// cmd (root.go)
func branchActions(cfg *config.AppConfig) branch.Actions
```

- [ ] **Step 1: Write the failing tests**

`cmd/branch/branch_test.go`:

```go
func TestTableDepsFor(t *testing.T) {
	// c: a client on a temp repo; cmd: New(cfg, actions).GetRootCmd()
	t.Run("without actions, close issue and log are not wired", …)
	// d := New(cfg, Actions{}).tableDepsFor(cmd, c, ""); d.closeIssue == nil && d.log == nil
	t.Run("without actions, the table offers neither entry", …)
	// offeredEntries(d, <a tracked in-progress row>) holds neither actionIssueClose nor actionLog
	t.Run("with actions, each call reaches the lent func", …)
	// Actions recording their arguments: d.closeIssue(ctx, "12", "12@feat@x") → slug, name and a non-nil *pkg.IO;
	// d.log(ctx, "main") → the client c and "main"
	t.Run("each close gets its own streams", …)
	// two d.closeIssue calls: the two recorded *pkg.IO differ, and neither is c.IO()
}
```

`cmd/root_test.go`:

```go
func TestBranchActions(t *testing.T) {
	a := branchActions(&config.AppConfig{})
	t.Run("close issue is lent", …)  // a.CloseIssue != nil
	t.Run("log is lent", …)          // a.Log != nil
}

func TestTrackCmd_ThreeGroups(t *testing.T) {
	root, err := GetRootCmd()        // as the other tests of this file build it
	// for each of "review", "issue", "branch": sub, _, err := root.Find([]string{g, "track"})
	t.Run("<g> track exists under its group", …)  // err == nil, sub.Name() == "track", sub.CommandPath() == root.Name()+" "+g+" track"
	t.Run("the three are distinct commands", …)   // pairwise different pointers
}
```

`TestTrackCmd_ThreeGroups` does not call `t.Parallel()`: `GetRootCmd` writes the package variable `appConfig`, as `TestGetRootCmd_menu` notes.

Delete the `track` lookup of `cmd/branch/branch_test.go:209-215`. Every `New(…)` call of the package's tests gains `, Actions{}`: those of `branch_test.go`, `close_e2e_test.go:128` and `TestPrCmd_YesRefused` in `pr_e2e_test.go` (Task 4).

The root's own wiring is tested too (no hand check): `GetRootCmd` builds the branch group through a package variable, `var lendBranchActions = branchActions`, that one test replaces by a recorder:

```go
func TestGetRootCmd_LendsBranchActions(t *testing.T) {
	// not parallel; restore lendBranchActions with t.Cleanup
	// lendBranchActions = func(cfg *config.AppConfig) branch.Actions { calls++; got = cfg; return branchActions(cfg) }
	// GetRootCmd()
	t.Run("the root asks for the actions once, with its config", …)  // calls == 1 && got == appConfig
}
```

The result is passed inline, `branch.New(appConfig, lendBranchActions(appConfig))`: a call whose result is dropped does not compile into a group with actions, and `TestTableDepsFor` proves a group built with them offers both entries.

- [ ] **Step 2: Run them to see them fail**

Run: `mise exec -- go test ./cmd/branch/... ./cmd/ -run "TestTableDepsFor|TestBranchActions|TestTrackCmd_ThreeGroups" -v`
Expected: FAIL to compile, `undefined: Actions`, `undefined: branchActions`.

- [ ] **Step 3: Implement in `cmd/branch`**

`Branch` holds the `Actions`. `runTable` builds its deps through `tableDepsFor`, which sets `closeIssue` and `log` **only when the lent func is not nil**; the close wrapper calls `cmdutil.IOForCmd(cmd)` inside the closure. `GetRootCmd` no longer adds `review.TrackCmd`, and its comment "The registration order is also the menu order" goes. `cmd/branch` drops its imports of `cmd/issue`, `cmd/log` and `cmd/review`.

- [ ] **Step 4: Implement in `cmd/root.go` and `cmd/issue/issue.go`**

`branchActions(cfg)` returns closures over its parameter (never over the package variable `appConfig`): `CloseIssue` calls `issue.CloseIssue(ctx, ioStreams, cfg, slug, name)`; `Log` calls `logcmd.RunLog(ctx, c, cfg.Log, ref, term.IsTerminal(int(os.Stdout.Fd())))`. `GetRootCmd` builds `branch.New(appConfig, branchActions(appConfig))` and adds one `review.TrackCmd(appConfig)` to the `issue` group and another to the `branch` group. `cmd/issue/issue.go` drops its `review.TrackCmd` line and its import of `cmd/review`. The doc comment of `TrackCmd` says the root registers it under `issue` and `branch`.

- [ ] **Step 5: Run the tests of step 2 again.** Expected: PASS.

- [ ] **Step 6: Run the checks.** `make docs-check` proves the pages of `issue track` and `branch track` did not move.

Also run: `grep -rn "git-zf/cmd/\(branch\|commit\|issue\|log\|review\)\"" cmd/*/*.go | grep -v _test.go`
Expected: no output (only `cmd/root.go`, one directory up, imports them).

- [ ] **Step 7: Hand over.** Suggested subject: `refactor(cmd): lend the branch table its actions from the root`.

---

### Task 7: Lock it (spec step 6)

**Files:**
- Modify: `.golangci.yml` (`linters.settings.depguard.rules`, after `logger`)
- Modify: `CLAUDE.md`

- [ ] **Step 1: Add the three `depguard` rules**

```yaml
        command-packages:
          list-mode: lax
          files:
            - "**/cmd/*/*.go"
            - "!**/cmd/*flow/*.go"
            - "!**/cmd/cmdutil/*.go"
          allow:
            - github.com/piprim/git-zf/cmd/cmdutil
            - github.com/piprim/git-zf/cmd/issueflow
            - github.com/piprim/git-zf/cmd/mergeflow
            - github.com/piprim/git-zf/cmd/pushflow
          deny:
            - pkg: github.com/piprim/git-zf/cmd
              desc: a command package imports flow packages and cmd/cmdutil, never another command package
        flow-packages:
          list-mode: lax
          files:
            - "**/cmd/*flow/*.go"
          allow:
            - github.com/piprim/git-zf/cmd/issueflow
            - github.com/piprim/git-zf/cmd/mergeflow
            - github.com/piprim/git-zf/cmd/pushflow
          deny:
            - pkg: github.com/piprim/git-zf/cmd
              desc: a flow package imports no command package and not cmd/cmdutil
            - pkg: github.com/spf13/cobra
              desc: a flow package knows no Cobra
            - pkg: github.com/spf13/pflag
              desc: a flow package knows no flag set
        cmdutil-leaf:
          files:
            - "**/cmd/cmdutil/*.go"
          deny:
            - pkg: github.com/piprim/git-zf/cmd
              desc: cmd/cmdutil imports nothing under cmd/
```

Run: `make lint`
Expected: PASS. If the allowed imports are refused (the installed depguard does not let the longer `allow` entry win), fall back to the spec's second form: no `allow`, and one exact-match `deny` entry per command package (`github.com/piprim/git-zf/cmd/branch$`, `…/commit$`, `…/completion$`, `…/config$`, `…/init$`, `…/install$`, `…/issue$`, `…/log$`, `…/review$`, `…/uninstall$`, `…/version$`), plus `…/cmd/cmdutil$` in the flow rule.

- [ ] **Step 2: Prove each rule bites**

One at a time, add the import, run `make lint`, see it fail with `depguard` naming the rule, remove the import:

| Rule | Temporary line | In |
| --- | --- | --- |
| `command-packages` | `_ "github.com/piprim/git-zf/cmd/branch"` | `cmd/commit/commit.go` |
| `flow-packages` | `_ "github.com/spf13/cobra"` | `cmd/pushflow/pushflow.go` |
| `flow-packages` | `_ "github.com/piprim/git-zf/cmd/cmdutil"` | `cmd/issueflow/track.go` |
| `cmdutil-leaf` | `_ "github.com/piprim/git-zf/cmd/pushflow"` | `cmd/cmdutil/git.go` |

Then: `git diff --stat cmd/` shows none of those four files changed by this step, and `make lint` passes.

- [ ] **Step 3: Update `CLAUDE.md`**

- **Architecture**: replace the `cmd/` bullet by the four rules of the spec ("The rule this design installs"), one line each, plus: `cmd/cmdutil` is a leaf; `depguard` enforces the imports for production code; a new flow package is added to the `allow` lists of `.golangci.yml` (or, with the fallback form, a new command package to its `deny` lists); the rules' globs cover packages directly under `cmd/`, so a package nested deeper (`cmd/branch/x`) needs its own glob there.
- **Testing the menus**: the `RunMenu` paragraph says the picked subcommand runs as itself, after `SetContext`, with its flags at their defaults; delete "(cobra v1.1.3 has no `SetContext`), so it sees its flags as unset" and the last sentence about `cmdutil.StringFlag`. State instead: a command binds its flags to variables (`StringVar`, `BoolVar`, `cmdutil.AddPushFlags`).
- **Testing the pull requests**: `OpenPullRequest`, `PullRequestDraftFor` and the two forms live in `cmd/issueflow/pullrequest.go`; the test line for `cmd/branch` drops `^TestOpenPullRequest|^TestPullRequestDraftFor`, and one line is added: `mise exec -- go test ./cmd/issueflow/... -run "TestOpenPullRequest|TestPullRequestDraftFor" -v`. Fix the two other mentions of `PullRequestDraftFor` under `cmd/branch` ("Testing the review chains").
- **Testing the branch table**: the lent actions (`branch.Actions`, filled by `branchActions` in `cmd/root.go`; `tableDepsFor` in `cmd/branch/actions.go`); `t` calls `issueflow.Track`, which `review track` shares. `TestTableDepsFor` joins the `./cmd/branch/...` test line; two lines are added, since neither package is listed there: `mise exec -- go test ./cmd/ -run "^TestBranchActions|^TestTrackCmd_ThreeGroups" -v` and `mise exec -- go test ./cmd/issueflow/... -run "^TestTrack$" -v`.
- **Testing the start flow**: `BuildStartDeps` takes the client.

- [ ] **Step 4: Run the checks.**

- [ ] **Step 5: Hand over.** No hand-check list (the user's rule, 2026-12-11): give the user the table of the spec's "Verification" section, each line with the test that covers it, and the one smoke run it leaves for a real terminal. If a line has no test, write the test before handing over. Suggested subject: `chore(lint): enforce the cmd import rules with depguard`.
