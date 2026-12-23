# Offer a version tag when the base branch is pushed — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** When `git zf commit`, `issue close` or `branch merge` is about to push
the base branch, offer the next versions computed from the last version tag, and
push the picked tag with the branch, or neither.

**Architecture:** `git/version_tag.go` holds the version rules (pure), the
reading of the tags and the push of a tag. `pushflow.Opts` gets an optional
`Tag *TagOffer`, as it has `PullRequest`; `Propose` asks after the push is
confirmed, or alone when the forge merged and nothing is left to push. The
commands only wire the forms and say whether a tag may go alone.

**Tech Stack:** Go 1.25, huh v1.0.0, bubbletea v1.3.6, the system `git`. No new
dependency, no new package. Go is run with `mise exec -- go …`.

**Spec:** `docs/superpowers/specs/2026-12-23-push-version-tag-design.md`

## Global Constraints

- Never run `git commit`, `git push`, `git reset` or `git clean` in this
  repository: the changes stay in the working tree. No task has a commit step.
  (The tests do so in their own temporary repositories.)
- No new command, no new configuration key, no annotated or signed tag.
- `--push` and `-y` never ask and never tag. `--no-push` and `propose = false`
  turn the question off with the push one.
- The tag push is `git push --atomic --no-follow-tags`, full ref names, never
  forced, no fallback. A tag alone: the same without `--atomic`.
- No failed push leaves behind the tag it created. A tag that existed before is
  never deleted.
- `Pusher` does not grow. A nil `Opts.Tag` opens no form.
- Tests: every case in a named `t.Run`, standard `testing` as in the
  neighbouring files. A test that calls `t.Setenv`, `t.Chdir` or sends a signal
  is not parallel.
- A spinner is stopped before a form opens; `IO().Err` and `IO().Out` are read
  at each write.
- Before editing a function: `node .gitnexus/run.cjs impact "<symbol>"
  --direction upstream --repo .`; tell the user about HIGH or CRITICAL, confirm
  UNKNOWN with a text search. (Not run while planning: the command was not
  allowed.) Known callers of `Propose`: `proposeCommitPush`, `proposeClosePush`,
  `mergeFetched`, `runPr`, and the review commands in `cmd/review/deps.go`.

## Review Focus

What the spec implies and its test list does not exercise, most likely first.

1. **Ctrl+C during the push, in a plain command.** Outside the split screen
   nothing catches SIGINT: git-zf dies with git and the deletion never runs,
   `context.WithoutCancel` or not. Expected: the push fails, the tag is deleted,
   then the command ends. The push runs under `tui.InterruptContext`. Task 3,
   "an interrupt cancels the push, not the process".
2. **A fork whose upstream URL cannot be derived.** `issueflow.ForkUpstream` is
   then `""`, as for no fork. Expected: no tag alone. The test is
   `head == source branch` (`PullRequestHead`), never `Upstream == ""`. Task 5,
   the fork cases.
3. **A tag named as the base branch.** `CurrentBranch` then answers
   `heads/master`, and `git push origin master:master` is refused as ambiguous.
   Expected: the question comes, and the branch is pushed with or without a tag.
   The commands read the bare name with `HeadBranch`, and every push names full
   refs. Tasks 1, 2, 4 and 5.
4. **The picked tag appeared in the clone while the form was open.** Creating it
   fails. Expected: an error, nothing pushed, and that tag is kept. Task 2.
5. **A proposal that is a branch's name (`v1.0.0`) or has tags under it.**
   Expected: left out of the list, as "Other…" would refuse it. Task 1.

## Files

| File | Change |
|---|---|
| `git/version_tag.go`, `git/version_tag_test.go` | new: version rules, reading the tags, name check, tag push |
| `git/push.go`, `git/push_test.go` | `PushUnknown`; full ref names in the preview and the push |
| `tui/push.go`, `tui/push_test.go` | the two forms |
| `cmd/pushflow/tag.go`, `tag_test.go`, `tag_unix_test.go` | new: `TagOffer` and its question |
| `cmd/pushflow/pushflow.go`, `confirm.go` | the offer in `Propose`; the production forms |
| `cmd/commit/commit.go`, `cmd/branch/merge.go`, `cmd/branch/actions.go`, `cmd/issue/close.go`, `cmd/issue/list.go` | wiring; the current branch read with `HeadBranch` |
| `internal/gittest/gittest.go` | `SSHRemote`, for the fork tests |
| `CLAUDE.md`, `website/docs/…` | documentation |

---

### Task 1: Versions, proposals and names (`git`)

**Files:** Create `git/version_tag.go`, `git/version_tag_test.go`.

**Interfaces — Produces:**

```go
// NextVersion is one proposal: the tag's name and its level.
type NextVersion struct{ Name, Level string } // Level: "patch", "minor", "major"

// VersionTags is what the tag question needs to know of a branch.
type VersionTags struct {
	Last   string        // highest well-formed version in its history, "" for none
	Tagged bool          // its tip has a well-formed version tag
	Next   []NextVersion // in the order patch, minor, major
}

func (c *Client) VersionTags(ctx context.Context, branch string) (VersionTags, error)

// TagNameCheck reads the tags and branches once, the remote's included, and
// returns the check of a typed name: nil, or the reason it is refused.
func (c *Client) TagNameCheck(ctx context.Context) (func(name string) error, error)
```

Unexported and pure: `parseVersion(name string) (version, bool)`,
`lastVersion(tags []string) (version, bool)`,
`nextVersions(last version, refused func(string) bool) []NextVersion`,
`tagNameError(name string, tags, branches []string) error`.

- [ ] **Step 1: Write the failing pure tests**

`TestLastVersion`: tags → name, `""` for none.

| case | tags | want |
|---|---|---|
| strays ignored | `v0.21.4 v.0.21.5 v14.0 v0.22.0-rc.1 beta` | `v0.21.4` |
| numbers, not text | `v0.9.0 v0.10.0` | `v0.10.0` |
| a backport hides nothing | `v0.20.0 v0.19.1` | `v0.20.0` |
| no `v` | `1.2.3` | `1.2.3` |
| the known accident wins | `v0.21.4 v14.0.0` | `v14.0.0` |
| the same number twice: with the `v`, in either order | `1.2.3 v1.2.3` | `v1.2.3` |
| out of 64 bits, leading zero, capital | `v99999999999999999999999.0.0 v01.2.3 V0.21.5` | none |

`TestNextVersions`:
- `v0.21.4` → `{v0.21.5 patch} {v0.22.0 minor} {v1.0.0 major}`; `1.2.3` →
  `1.2.4`, `1.3.0`, `2.0.0`.
- one refused is left out; the three refused → empty.
- `v1.2.18446744073709551615` → no patch, `v1.3.0` and `v2.0.0` kept; the same
  for a minor and a major at that value.

`TestTagNameError`, with `tags = release, foo/bar, v0.21.4` and
`branches = master, feat/x`:
- pass: `v0.22.0-rc.1`, `v0.22.0`, `1.2.3`, `v1.2.3+build.5`, `beta`,
  `2026-12-23`, `foo/baz`.
- refused, the message containing the text given:
  `v.0.21.5 V0.21.5 v14.0 v1.2.3.4 v01.2.3 v1.2.3- 2026.12 v1.2.3-01
  v99999999999999999999999.0.0` → `not a version`; `HEAD`, `-x` →
  `not a valid tag name`; `v0.21.4` → `exists`; `master`, `feat/x` → `branch`;
  `release/1` → `"release"`; `foo` → `"foo/bar"`.

- [ ] **Step 2: Run them**

`mise exec -- go test ./git/... -run "TestLastVersion|TestNextVersions|TestTagNameError" -v`
Expected: does not compile, `undefined: lastVersion`.

- [ ] **Step 3: Implement the pure part**

- One regexp reads a well-formed name and its optional suffixes; `parseVersion`
  refuses a name with a suffix, `tagNameError` accepts it. Both need the three
  numbers to pass `strconv.ParseUint(s, 10, 64)`:

  ```go
  // versionRE is SemVer 2.0 with an optional lowercase v.
  var versionRE = regexp.MustCompile(`^(v?)(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
  	`(-(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*)?` +
  	`(\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?$`)

  // versionLikeRE is what a mistyped version starts with.
  var versionLikeRE = regexp.MustCompile(`^(?:[vV]\.?[0-9]|[0-9]+\.)`)
  ```

- `version` keeps the prefix and three `uint64`; the proposals reuse the prefix.
- Reasons, in this order of checks (`%q` is the name, or the other tag):
  - `%q is not a valid tag name`
  - `the tag %q exists already`
  - `%q is the name of a branch`
  - `the tag %q exists: git cannot store both`
  - `%q looks like a version but is not a version: 1.2.3 or v1.2.3, then an optional -suffix`

- [ ] **Step 4: Run them again.** Expected: PASS.

- [ ] **Step 5: Write the failing repository tests**

On `newDiskRepoWithOrigin` (its branch is `main`).
`TestVersionTags`:
- "stray tags around the last version": `v0.21.4` on an older commit, `v.0.21.5`
  and `v14.0` on the tip → `Last v0.21.4`, `Tagged` false.
- "an annotated version tag on the tip": → `Last` is that tag, `Tagged` true.
- "a pre-release on the tip is no version tag": → `Tagged` false.
- "a merged backport": `v0.20.0` on main, `v0.19.1` tagged later on a side
  branch, merged → `Last v0.20.0`.
- "a version on an unmerged branch": `v0.21.5` there, `v0.21.4` on main →
  `Last v0.21.4`, `Next` holds minor and major only.
- "a branch or tags under it take a proposal": branch `v1.0.0`, tag `v0.22.0/x`
  → `Next` is the patch alone.
- "a tag named main, on an older commit" (focus 3): a version tag on the tip of
  the branch still gives `Tagged` true.
- "no version tag" → `Last ""`, `Next` empty.

`TestTagNameCheck`:
- a local branch, and a branch pushed by a second clone and never fetched here,
  are refused with `is the name of a branch`;
- `a b`, `a..b`, `x.lock` are refused with `not a valid tag name`;
- "the remote is gone" (`remote set-url` to a missing path): no error, and a
  branch known from its tracking ref is still refused;
- "a cancelled context": `errors.Is(err, context.Canceled)`, no check returned.

- [ ] **Step 6: Implement the two methods**

- Tag names: `for-each-ref --format=%(refname) [--merged=<ref> | --points-at=<ref>] refs/tags`
  with `<ref>` = `refs/heads/<branch>`, the prefix `refs/tags/` cut.
- `VersionTags`: no last version → return at once. `refused` for the proposals
  is `tagNameError(...) != nil` with every tag, `LocalBranchNames` and
  `RemoteBranchNames`: local work only.
- `TagNameCheck`: the remote's branches come from `LsRemoteBranches`, or from
  `RemoteBranchNames` when it fails. When `ctx.Err()` is not nil it returns that
  error, wrapped with `%w`, instead of falling back: `RemoteBranchNames` takes no
  context and would succeed. The returned func runs
  `git check-ref-format refs/tags/<name>` (through `succeeds`; false or an error
  is `not a valid tag name`) before `tagNameError`. It never asks the remote:
  it runs inside a form.

- [ ] **Step 7: Run**

`mise exec -- go test ./git/... -run "TestLastVersion|TestNextVersions|TestTagNameError|TestVersionTags|TestTagNameCheck" -v`
Expected: PASS.

---

### Task 2: Push a tag, and `PushUnknown` (`git`)

**Files:** Modify `git/version_tag.go`, `git/push.go:12,30,46,101,114`, and their
tests.

**Interfaces — Produces:**

```go
// PushBranchAndTag creates tag on the tip of branch and pushes both, or neither.
func (c *Client) PushBranchAndTag(ctx context.Context, branch, tag string) error
// PushTagAlone creates tag on the tip of branch and pushes it alone.
func (c *Client) PushTagAlone(ctx context.Context, branch, tag string) error
// PushUnknown PushKind = iota: the preview could not be read. The zero value.
```

- [ ] **Step 1: Write the failing tests**

The client is opened with buffers in `pkg.IO`, to read Err. A hook is written to
`.git/hooks` with `core.hooksPath` set locally (see `rejectingHook` in
`cmd/commit/commit_issue_test.go`).

`TestPushDryRun`, new cases: "an unreachable remote is PushUnknown" (error,
ok false); "no remote is PushUnknown" (no error, ok false); "a tag named as the
branch" (focus 3): tag `main` on origin's commit, local `main` one commit ahead →
`PushFastForward`, ok true.

`TestPushBranch`, "a tag named as the branch" (focus 3), for `main` one commit
ahead and for a branch new on the remote: origin's `refs/heads/<branch>` is the
tip of the branch, and origin has no such tag.

`TestPushBranchAndTag`:
- "both arrive": the tag is on the tip of `main` while another branch is checked
  out; on origin both refs are that commit; `cat-file -t` says `commit`.
- "refused by a tag that exists on the remote" (pushed on another commit by a
  second clone): error; origin's `main` has not moved; no local tag; Err ends
  with ``hint: if the tag is already on origin, run `git fetch origin --tags` ``.
- "a cancelled context": a `pre-push` hook does
  `exec >/dev/null 2>&1; touch <mark>; sleep 5`; the test cancels once `<mark>`
  exists → error, no local tag, origin unchanged. (The redirection matters: a
  sleeping hook that holds the pipes would hold `Wait`.)
- "tag.gpgSign": with `tag.gpgSign=true` and `gpg.program=false` the tag is
  pushed and lightweight.
- "push.followTags": set to true with an unrelated annotated tag in the history
  → origin has the picked tag only.
- "a remote without atomic pushes" (`receive.advertiseAtomic=false` on origin):
  error, origin unchanged, no local tag.
- "the tag exists here already" (focus 4): error, that tag still on its commit,
  origin unchanged, no hint.
- "no remote", and "two remotes, none named origin": error, no local tag.
- "a name read as an option" (`-f`, `-d`) and "an empty name": error `not a valid
  tag name`, the local tags are what they were, origin unchanged.
- "the deletion fails": the hook creates `.git/refs/tags/v0.2.0.lock` and exits
  1 → the error is the push's, and Err holds `warning: ` and `v0.2.0`.

`TestPushTagAlone`: "arrives, the branch is not pushed" (local `main` one commit
ahead: origin's `main` stays), and "refused by the remote": the local tag is
gone, the hint is printed.

- [ ] **Step 2: Run them**

`mise exec -- go test ./git/... -run "TestPushDryRun|TestPushBranchAndTag|TestPushTagAlone" -v`
Expected: does not compile, `undefined: PushUnknown`.

- [ ] **Step 3: Implement**

- `PushUnknown` goes in front of `PushUpToDate`. `PushDryRun`'s
  `PushOutcome{}` returns are then right as they are; its comment says so.
- `PushDryRun` and `PushBranch` push `refs/heads/<b>:refs/heads/<b>`, no longer
  `<b>:<b>`; their comments follow.
- Both exported methods share one unexported func, in this order:
  `tag == "" || strings.HasPrefix(tag, "-")` returns `%q is not a valid tag
  name` before any git command; `c.Remote()`, whose error, or `no remote to push
  to` for `""`, returns before any ref is touched; resolve
  `refs/heads/<branch>`; `git tag --no-sign -- <tag> <hash>` (its failure returns
  before anything is pushed or deleted); push through `runInteractive`; on
  failure delete, print the hint, return the push's error.
- The deletion is `git update-ref -d refs/tags/<tag> <hash>` under
  `context.WithoutCancel(ctx)`: with the hash, only the tag just made goes. Its
  failure: `warning: tag %s was not deleted, run `git tag -d %s`: %v`.
- Err may be nil: use the fallback of `git/worktree.go:54`, extracted so both
  share it.
- Push arguments: `push --atomic --no-follow-tags <remote>
  refs/heads/<b>:refs/heads/<b> refs/tags/<t>:refs/tags/<t>`, and
  `push --no-follow-tags <remote> refs/tags/<t>:refs/tags/<t>`.

- [ ] **Step 4: Run them again,** then `mise exec -- go test ./git/...`.
Expected: PASS.

---

### Task 3: The question in the push step (`tui`, `cmd/pushflow`)

**Files:** Modify `tui/push.go`, `cmd/pushflow/pushflow.go`,
`cmd/pushflow/confirm.go`. Create `tui/push_test.go`, `cmd/pushflow/tag.go`,
`tag_test.go`, `tag_unix_test.go` (`//go:build unix`).

**Interfaces — Consumes:** Tasks 1 and 2. **Produces:**

```go
// package tui
const TagOther = "-" // value of "Other…": no tag can have that name
func TagSelect(last string, next []git.NextVersion, picked *string) *huh.Group
func TagName(name *string, check func(string) error) *huh.Group

// package pushflow
type Tagger interface { // *git.Client, with a compile-time check
	DefaultBaseBranch() (string, error)
	VersionTags(ctx context.Context, branch string) (git.VersionTags, error)
	TagNameCheck(ctx context.Context) (func(name string) error, error)
	PushBranchAndTag(ctx context.Context, branch, tag string) error
	PushTagAlone(ctx context.Context, branch, tag string) error
}

// TagForms are the two forms of the question. The zero value asks nothing.
type TagForms struct {
	// Pick returns the picked version, "" for no tag, or other for "Other…".
	Pick func(ctx context.Context, last string, next []git.NextVersion) (tag string, other bool, err error)
	// Name returns the typed name; check gives the reason one is refused.
	Name func(ctx context.Context, check func(string) error) (string, error)
}

func NewHuhTagForms() TagForms

type TagOffer struct {
	Client Tagger
	Forms  TagForms
	Alone  bool // nothing left to push: the tag may still go, alone
}
// NewTagOffer returns nil when forms is the zero value.
func NewTagOffer(c Tagger, forms TagForms, alone bool) *TagOffer
// Opts gets: Tag *TagOffer
```

- [ ] **Step 1: Write the failing form tests** (`tui/push_test.go`), driving the
form as `TestForm` does and running the returned commands:
- "Enter on the default is no tag": `*picked == ""`.
- "the list shows the last version, the names and their levels": the view holds
  `Tag this commit? (last version: v0.21.4)`, `v0.21.5   patch`, `No tag`,
  `Other…    type a name`, with the levels in one column.
- "no proposal left": only `No tag` and `Other…`.
- "Esc does nothing, Ctrl+C aborts", on both forms (built with `NewForm`).
- "a refused name keeps the field open with the reason".

- [ ] **Step 2: Implement the forms.** `TagSelect` is a `huh.NewSelect[string]`;
the values are `""`, each `Name`, `TagOther`. `TagName` is a `huh.NewInput`
titled `Tag name (empty: back to the list)` with `.Validate(check)`.
`NewHuhTagForms` runs both with `tui.NewForm(…).RunWithContext`, wrapping errors
with `%w`. Run `mise exec -- go test ./tui/... -run "TestTagSelect|TestTagName" -v`.
Expected: PASS.

- [ ] **Step 3: Write the failing `Propose` tests** (`tag_test.go`)

With the existing `fakePusher` and a `fakeTagger` that records its pushes (base
`main`, last `v0.21.4`, the three proposals). Forms fail the test when they are
called and should not be.

`TestPropose_TagNoQuestion`, a table; the branch is pushed by `PushBranch` as
today and no tag is, except where noted:
nil `Tag`; another branch than the base, one really named `heads/main` included;
`DefaultBaseBranch` fails; no version tag; tip already tagged; preview `PushRejected`; `AutoConfirm`; `VersionTags`
fails (one `warning: version tags: …` line on Err); push declined (nothing
pushed); `Skip`, no remote, `NonInteractive` (nothing pushed).

`TestPropose_Tag`:
- "no tag picked": `PushBranch` once, output `Pushed "main" to origin.`
- "a tag picked": `PushBranchAndTag("main", "v0.21.5")` once, `PushBranch` never,
  output `Pushed "main" and tag v0.21.5 to origin.`
- "asked after the push is confirmed": order of the two calls.
- "Ctrl+C on the list" and "Ctrl+C on the name": `errors.Is(err,
  huh.ErrUserAborted)`, nothing pushed.
- "an empty name, spaces included, goes back to the list": Pick twice, Name once.
- "spaces around a name are dropped": Name returns `" beta "` → `beta` is
  pushed; the check handed to the form accepts `""` and `"  "`, and hands `beta`
  to the tagger's check for `" beta "`.
- "the names cannot be read": `TagNameCheck` fails → error, nothing pushed.
- "a failed push is the error", and no `Pushed` line.

`TestPropose_TagAlone` (preview `PushUpToDate`, ok false, `Alone` true):
- "asked without the push question": confirm never called,
  `PushTagAlone("main", "v0.21.5")`, output `Pushed tag v0.21.5 to origin.`
- "no tag picked": nothing pushed, nothing printed.
- nothing asked when, one case each: `Alone` false; `PushUnknown`; a preview
  error; `PushRejected` with the push declined; `AutoConfirm`; `Skip`;
  `NonInteractive`; another branch than the base; tip already tagged.

`TestPropose_TagInterrupt` (`tag_unix_test.go`, focus 1, not parallel): "an
interrupt cancels the push, not the process". The fake's `PushBranchAndTag`
sends SIGINT to `os.Getpid()`, waits for `ctx.Done()` (5 s at most) and returns
`ctx.Err()` → `Propose` returns an error. The same for `PushTagAlone`.

- [ ] **Step 4: Run them**

`mise exec -- go test ./cmd/pushflow/... -run "TestPropose_Tag" -v`
Expected: does not compile, `undefined: TagOffer`.

- [ ] **Step 5: Implement `tag.go` and `Propose`**

- The question, in this order: nil offer → none; `DefaultBaseBranch` is not the
  branch, or fails → none; `VersionTags` fails → warning, none; `Last == ""` or
  `Tagged` → none; then the loop over Pick and Name. `opts.Branch` is compared
  and passed on as it is: its comment says it is a bare branch name, read with
  `HeadBranch` and not `CurrentBranch` (focus 3).
- `Propose`: when the preview gives no error, `ok` false and `PushUpToDate`,
  the tag-alone path runs if `Alone`, not `AutoConfirm`, not `NonInteractive`.
  Otherwise, after the confirm, the question runs unless `AutoConfirm` or
  `PushRejected`.
- Errors: `version tag: %w` for the question; `push %q and tag %s: %w` and
  `push tag %s: %w` for the pushes.
- `TagNameCheck` runs under a spinner, `Reading the branches of <remote>`,
  stopped before the form.
- Both tag pushes run under `tui.InterruptContext(ctx)`, taken after the last
  form and released once the method returned: the deletion is inside it.
- Keep `Propose` readable for `gocyclo`: the push itself moves to a helper.

- [ ] **Step 6: Run** `mise exec -- go test -race ./cmd/pushflow/... ./tui/...`.
Expected: PASS, the existing cases unchanged.

---

### Task 4: `git zf commit`

**Files:** Modify `cmd/commit/commit.go:24` (`Commit`), `:39` (`New`), `:256`
(`proposeCommitPush`). Test: create `cmd/commit/commit_tag_test.go`.

**Interfaces — Consumes:** `NewTagOffer`, `NewHuhTagForms`, `TagForms`.
**Produces:** fields `pushConfirm pushflow.ConfirmFunc` and
`tagForms pushflow.TagForms` on `Commit`, set by `New`.

- [ ] **Step 1: Write the failing test** `TestCommitCmd_VersionTag`, on the model
of `TestCommitCmd_PushFlags` (origin, `t.Chdir`, `Push.Propose = true`), with
`v0.1.0` on the first commit and the two fields scripted:
- "the picked tag is pushed with the commit": on origin `refs/tags/v0.1.1` and
  `master` are both the new commit.
- "--push pushes and tags nothing", "-y pushes and tags nothing",
  "--no-push asks nothing": the forms fail the test when called.
- "a feature branch is pushed without the question".
- "a tag named master" (focus 3), on the first commit: with a tag picked,
  origin's `refs/heads/master` and `refs/tags/v0.1.1` are the new commit; with no
  tag picked, `refs/heads/master` is.
- "New wires both prompts": `pushConfirm`, `tagForms.Pick`, `tagForms.Name` are
  not nil.

- [ ] **Step 2: Run it.** `mise exec -- go test ./cmd/commit/... -run "TestCommitCmd_VersionTag" -v`
Expected: does not compile, unknown field.

- [ ] **Step 3: Implement.** `proposeCommitPush` becomes a method of `Commit`,
uses `c.pushConfirm`, and sets `Tag: pushflow.NewTagOffer(client, c.tagForms, false)`.
It reads the branch with `client.HeadBranch(ctx)` instead of `CurrentBranch()`
(focus 3; an error or `""`, a detached HEAD, returns nil), so `pullRequestOffer`
recognises the base too.

- [ ] **Step 4: Run** `mise exec -- go test ./cmd/commit/...`. Expected: PASS.

---

### Task 5: `branch merge`, `issue close`, and the two tables

**Files:** Modify `cmd/branch/merge.go:53,70,83,320`, `cmd/branch/actions.go:41`,
`cmd/issue/close.go:50,67,81,186,418,862`,
`cmd/issue/list.go:91-129`, `internal/gittest/gittest.go`. Test: create
`cmd/branch/merge_tag_e2e_test.go`, `cmd/issue/close_tag_e2e_test.go`.

**Interfaces — Consumes:** as Task 4. **Produces:**

```go
// field tagForms pushflow.TagForms on mergeDeps and on closeDeps
func (d closeDeps) withPushForms() closeDeps // sets pushConfirm and tagForms: never one alone
func (ir Issue) listInfra(cmd *cobra.Command, flags issueListFlags) (issueListInfra, error)
func proposeClosePush(ctx context.Context, deps closeDeps, base string, tagAlone bool) error

// package gittest. SSHRemote makes git reach the bare repository dir through
// any ssh URL, so a test can give a clone a forge's URL.
func SSHRemote(t *testing.T, dir string)
```

`SSHRemote` writes a script that runs `git upload-pack <dir>` or
`git receive-pack <dir>` according to its last argument, then sets
`GIT_SSH_COMMAND` to it and `GIT_SSH_VARIANT=ssh` (otherwise git first probes the
script with `-G`) with `t.Setenv`.

- [ ] **Step 1: Write the failing tests**

`TestRunMerge_VersionTag` (`newMergeRig`, `addOrigin`, `v0.1.0` on master and
on origin; deps from `New(cfg, Actions{}).mergeDepsFor(client, cmdutil.PushFlags{})`,
its two form fields then replaced by scripted ones):
- "mergeDepsFor wires both prompts".
- "the picked tag goes with the merge": on origin `v0.1.1` and `master` are the
  merge commit.
- "merging into another branch asks nothing" (current branch `develop`).
- "a tag named master" (focus 3), on the first commit: asked, and origin's
  `refs/heads/master` and `refs/tags/v0.1.1` are the merge commit.
- "from the table, with a tag named master": the `merge` func of `tableDepsFor`,
  `mergePrompter` scripted and `Push.Propose = false` (its push forms are the
  real ones): no error, and the merge commit is on the local `master`.
- "through a pull request the tag goes alone" (as `TestRunMerge_PullRequest`):
  the push confirm is never called, `v0.1.1` on origin is its `master`.
- "from a fork nothing is asked": `gittest.SSHRemote`, remote
  `git@github.com:fork/sandbox.git`, tracker `https://github.com` with the
  project `up/sandbox`, pull request head `fork:feat-x`. Again with the remote
  `ssh://git@github.com/fo%72k/sandbox.git`: the case first checks that
  `ForkUpstream` is `""` and `PullRequestHead` is `fork:feat-x`.

`TestClose_VersionTag` (`newRemoteCloseRig` and `newPrCloseRig`, `v0.1.0` on
`main`): the same cases for `runClose`, with `--base develop` for "another
branch" and a tag named `main`, plus:
- "buildCloseDeps wires both prompts": covers `closeRunE` and `CloseIssue`.
- "the issue table wires both prompts": `listInfra(...).close`.

- [ ] **Step 2: Run them**

`mise exec -- go test ./cmd/branch/... ./cmd/issue/... -run "VersionTag" -v`
Expected: does not compile, unknown field `tagForms`.

- [ ] **Step 3: Implement**

- `mergeDepsFor` sets `tagForms: pushflow.NewHuhTagForms()` beside the confirm.
- `runMerge` and the `merge` func of `tableDepsFor` read the target with
  `HeadBranch(ctx)` (focus 3): with `heads/master` and a remote, the conflict
  check looks for `origin/heads/master`, which does not exist. A detached HEAD is
  then `""`, which both refuse already.
- `buildCloseDeps` ends with `withPushForms`; the two lines setting
  `pushConfirm` in `closeRunE` and `CloseIssue` go. `listInfra` is the head of
  `issueListRunE` down to the loop, moved as is, its `closeDeps` through
  `withPushForms`; the loop reads the main client from `infra.close.client`.
- Both callers pass `res.ViaForge && head == <source branch>` as `Alone`, `head`
  being the `PullRequestHead` they computed already. A comment says why
  `Upstream` is not the test (focus 2).

- [ ] **Step 4: Check no site was missed.** A search for `NewHuhConfirm(` under
`cmd/` finds: its definition, `commit.New`, `mergeDepsFor`, `withPushForms`, and
the two that stay without a tag, `cmd/branch/pr.go` and `cmd/review/deps.go`.

- [ ] **Step 5: Run** `mise exec -- go test ./cmd/...`. Expected: PASS, the close
and merge suites unchanged, `TestImportRules` included.

---

### Task 6: Documentation and final checks

**Files:** Modify the `Long` texts (`cmd/commit/commit.go`, `cmd/issue/close.go`,
`cmd/branch/merge.go`), `website/docs/workflows/commit.md`, `close-an-issue.md`,
`pull-requests.md`, `website/docs/reference/configuration.md`, `CLAUDE.md`.
Regenerate `website/docs/reference/commands/`.

- [ ] **Step 1: `Long` texts.** Add to the three:

  > When the branch pushed is the base branch and its history holds a version tag
  > (v1.2.3 or 1.2.3), the push first offers the next versions, or a name you
  > type; the tag and the branch are pushed together or not at all. --push asks
  > nothing and tags nothing.

- [ ] **Step 2: Workflow pages.**
  - `commit.md`, "After the commit": the question with the list of the spec, the
    default (no tag), what "last version" ignores, the refused names in one
    sentence, no question without a version tag or when the commit has one, and
    the `git fetch <remote> --tags` way out of a refused push.
  - `close-an-issue.md`: one sentence in step 9 and in "A branch without an
    issue", each linking to that section.
  - `pull-requests.md`: in "Closing through the forge", the tag question comes
    alone and only the tag is pushed; in "From a fork", it is not asked, since
    the tag would go to the fork.
  - `configuration.md`, `[push]`: `propose = false` turns off the tag question
    too, and `--push` never tags.

- [ ] **Step 3: `CLAUDE.md`.** A section "Testing the version tag question" after
"Testing the pull requests": where the rules live (`git/version_tag.go`), that
`Opts.Tag` nil opens no form, `Alone` and its fork test, why the push runs under
`tui.InterruptContext`, that the check handed to the form never asks the remote,
and the test commands of Tasks 1 to 5.

- [ ] **Step 4: Regenerate and check the reference**

`mise exec -- go run ./internal/docgen -out website/docs/reference/commands`,
then `mise exec -- go test ./internal/docgen/...`. Expected: PASS, and only the
pages of the three commands changed.

- [ ] **Step 5: Whole suite.** `mise exec -- go test -race ./...`,
`mise exec -- go vet ./...`, `golangci-lint run ./...` when it is installed (no
new finding), and `node .gitnexus/run.cjs detect-changes --scope all --repo .`
(only the symbols named here; a partial result is run again). Report the output
of each, failures included.

## Decisions the spec left open

- The proposals follow the same rule as a typed name (focus 5): the spec only
  names an existing tag and an overflow.
- `1.2.3` and `v1.2.3` both present: the `v` one is the last version.
- The remote's branches are asked for when "Other…" is picked, not at every
  push: one more round trip there, none on the default path.
- An existing tag means one in this clone. One that is only on the remote makes
  the atomic push fail, with the hint, as the spec describes.

## Decision Log

Critic review, round 1. The three findings are accepted; one part of the fixes,
the trim of `heads/`, is not.

- **1, full ref names, and `HeadBranch` in `commit`:** as proposed. `HeadBranch`
  is also used by the two entries of `branch merge`, which the review did not
  name: with such a tag they fail before they reach the push.
- **1, trimming `heads/` at the entry of `Propose`: rejected,** and the trim this
  plan had in the tag question is removed. Once `commit` and `branch merge` read
  the bare name, no caller passes `heads/<branch>`: `issue close` and `review`
  use configured or recorded names, and `branch pr` stops earlier, on a branch
  that "does not exist". What is left to trim is a branch really named `heads/x`,
  and the trim would push `x` in its place.
- **2, `c.Remote()` before the tag:** as proposed, with an error for no remote
  and not a silent nil, after which `Propose` would print `Pushed`.
- **2, `strings.HasPrefix(tag, "-")`:** first replaced by `--` in the `git tag`
  call; restored in round 2, below.
- **3, a cancelled context in `TagNameCheck`:** as proposed.

Critic review, round 2. The one finding is accepted.

- **1, an explicit guard on the tag's name:** as proposed, with `--` kept. The
  Critic's premise, that `git tag -- -f <hash>` succeeds, could not be checked
  here, and neither could this plan's opposite one. The guard makes the question
  moot: the rule no longer depends on what git, or a version of it, does with
  such a name.

## Not verified while planning

No git command could be run in a scratch repository, so these come from git's
documentation and are pinned by a test: a refspec that matches a branch and a
tag, `--` before a tag name, `--no-sign` against `tag.gpgSign`,
`receive.advertiseAtomic=false`, `--merged` and `--points-at` on annotated tags,
the ssh stand-in. If one does not behave so, stop and report it rather than work
around it.
