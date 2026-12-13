# Unify the chain glue — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The code that encodes an op, decodes a chain's commits, reads a slug-keyed chain and wraps the git sync calls exists once, in `internal/chain`, instead of once per family.

**Architecture:** `internal/chain` gains one file with two functions (`Encode`, `Decode`) and one struct of values (`Family`). `review` and `branch` each declare one `Family` and their `Load`, `Fetch`, `Push`, `Sync` become one-liners on it; `issue` takes `Encode` and `Decode` only and keeps its own sync. No behaviour a user can see changes.

**Tech Stack:** Go 1.27 through mise (`mise exec -- go ...`), golangci-lint (`make lint`), git CLI on real on-disk repositories in tests.

**Spec:** `docs/superpowers/specs/2026-12-13-chain-glue-design.md`

## Global Constraints

- Every error and warning keeps its exact text. The existing suites are the regression net and are **not edited**, the `review.Fetch(ctx, c, silent)` call sites aside. New test functions are added, never changed ones.
- `TestChainRef_FixedRoot` passes untouched; `importRootTemplate` and `WriteFixedChainRoot` are not touched.
- `issue.Fetch`, `issue.PushAll`, `issue.Sync`, every `List`, every `DecodeOp`, `branch.Reconcile` and the `OpVersion` / `OpMerge` constants are not touched.
- `wrapcheck` and `nolintlint` are on: every return of another package's error as is carries an explained directive, in the form the code uses today: `//nolint:wrapcheck // names the family already`.
- Tests: each assertion or scenario in a named `t.Run`.
- **No commit, no worktree.** The user commits themselves, in place on `wip`. Each task ends on a checkpoint, not a commit.
- GitNexus (`AGENTS.md`): before the first edit of a task, run upstream impact on each symbol the task names and report callers and risk; warn the user on HIGH or CRITICAL before editing; treat UNKNOWN as unresolved and confirm with a text search.

      node .gitnexus/run.cjs impact "<symbol>" --direction upstream --repo .

- `ROADMAP.md` is the user's: untouched.
- Do not type a JSON unicode escape (backslash, `u`, four hex digits) in any file: the test in Task 4 builds its escaped payload with `json.Marshal`.

## Review Focus

1. An author or title holding `<`, `>` or `&` in an issue: op.json holds it as typed and the record reads it back; an op an older binary wrote with the escapes still reads the same. → Task 4.
2. An issue ref that does not name its chain's root, on a chain that also holds a malformed op: `issue.List` gives the one "skipping issue ref" warning and no "malformed op" warning for that ref. → Task 4.
3. `review.FetchQuiet` on a remote that does not answer: an error, and nothing printed. → Task 2.
4. A slug holding `%` (a legal ref name): it is printed as is in `Family`'s messages, never read as a format verb. → Task 1.
5. A chain with no commit to decode: `Decode` returns no op and a nil warning list. → Task 1.

---

## File Structure

| File | Change | Holds |
| --- | --- | --- |
| `internal/chain/glue.go` | create | `Encode`, `Decode`, `Family` and its methods |
| `internal/chain/glue_test.go` | create | their tests |
| `internal/chain/chain.go` | modify | the package doc comment only |
| `review/repo.go` | modify | one `Family`; `Fetch` / `FetchQuiet` |
| `review/fetch_quiet_test.go` | create | `TestFetchQuiet` |
| `branch/repo.go` | modify | one `Family` |
| `issue/repo.go` | modify | `marshalOp`, `foldCommits` |
| `issue/repo_test.go` | modify | two new test functions, appended |
| `cmd/home_data.go`, `cmd/issue/close_remote.go` | modify | one call each |
| `review/repo_test.go`, `cmd/review/*_e2e_test.go` | modify | the `Fetch` calls |
| `CLAUDE.md` | modify | four places |

---

### Task 1: The shared helpers in `internal/chain`

**Files:**
- Create: `internal/chain/glue.go`, `internal/chain/glue_test.go`
- Modify: `internal/chain/chain.go:1-2` (package doc), `CLAUDE.md:285`, `CLAUDE.md:792`

**Interfaces:**
- Consumes: `git.ChainRefs`, `git.ChainCommit`, `git.ChainAbsent`, `git.ChainLegacy`, `(*git.Client).ChainRefKind`, `ReadChainCommits`, `FetchChains`, `PushChain`, `SyncChains`.
- Produces:

  ```go
  // Encode returns the op.json bytes of op: JSON without HTML escaping, no
  // trailing newline. A failure is "marshal <opType> op: <cause>".
  func Encode(opType string, op any) ([]byte, error)

  // Decode calls decode on each commit and returns every op, in the order of
  // commits, and one "WARN: <label>: skipping malformed op <id>" per commit
  // decode refused. warnings is nil when it refused none.
  func Decode[Op any](
      label string, commits []git.ChainCommit,
      decode func(id string, parents []string, payload []byte) (Op, bool),
  ) (ops []Op, warnings []string)

  // Family is a chain family keyed by issue slug: branches, reviews.
  type Family struct {
      Refs   git.ChainRefs
      Legacy error  // what Read returns for a ref in the old blob format
      Label  string // names one chain in a message, one %s for the slug: "review %s"
      Merge  func(ctx context.Context, c *git.Client) ([]byte, error) // the op.json that joins two diverged chains
  }

  func (f Family) Name(slug string) string // fmt.Sprintf(f.Label, slug)
  func (f Family) Read(ctx context.Context, c *git.Client, slug string) ([]git.ChainCommit, error)
  func (f Family) Fetch(ctx context.Context, c *git.Client, silent bool) error
  func (f Family) Push(ctx context.Context, c *git.Client, slug string) error
  func (f Family) Sync(ctx context.Context, c *git.Client) error
  ```

- [ ] **Step 1: Write the failing tests** in `internal/chain/glue_test.go` (`package chain`).

  Helpers: `runGit(t, dir, args...) string` and `newRepo(t) *git.Client` (`git init -q -b main`, `user.name`, `user.email`, `commit.gpgsign false`, then `git.NewClientAt(nil, dir)`), on the model of `review/repo_test.go:17-55`; `writeBlobRef(t, c, ref)` (`git hash-object -w --stdin` of `{}`, then `update-ref`), on the model of `review/repo_test.go:85-96`.

  ```go
  type toyOp struct {
      ID, Type string
      Parents  []string
  }

  func decodeToy(id string, parents []string, payload []byte) (toyOp, bool) {
      if string(payload) != "ok" {
          return toyOp{ID: id, Parents: parents}, false
      }
      return toyOp{ID: id, Parents: parents, Type: "ok"}, true
  }

  func TestEncode(t *testing.T) {
      t.Run("keeps <, > and & and ends without a newline", func(t *testing.T) {
          got, err := Encode("start", map[string]string{"author": "Ann <ann@test.com> & co"})
          // err == nil, string(got) == `{"author":"Ann <ann@test.com> & co"}`
      })
      t.Run("a failure names the op type", func(t *testing.T) {
          _, err := Encode("start", make(chan int))
          // err != nil, strings.HasPrefix(err.Error(), "marshal start op: ")
      })
  }

  func TestDecode(t *testing.T) {
      commits := []git.ChainCommit{
          {ID: "a", Payload: []byte("ok")},
          {ID: "b", Parents: []string{"a"}, Payload: []byte("junk")},
      }
      ops, warnings := Decode("review 42", commits, decodeToy)

      t.Run("a refused commit stays in the ops with its ID and parents", func(t *testing.T) {
          // len(ops) == 2, ops[0].Type == "ok",
          // ops[1].ID == "b", ops[1].Parents == []string{"a"}, ops[1].Type == ""
      })
      t.Run("and is named in one warning", func(t *testing.T) {
          // warnings == []string{"WARN: review 42: skipping malformed op b"}
      })
      t.Run("no commit: no op, nil warnings", func(t *testing.T) {
          ops, warnings := Decode("review 42", nil, decodeToy)
          // len(ops) == 0, warnings == nil
      })
  }

  func TestFamily_Read(t *testing.T) {
      errLegacy := errors.New("old blob format")
      f := Family{Refs: git.ReviewRefs, Legacy: errLegacy, Label: "review %s"}
      c, ctx := newRepo(t), t.Context()

      t.Run("no chain: nil commits, no error", func(t *testing.T) {
          commits, err := f.Read(ctx, c, "42")
          // commits == nil, err == nil
      })
      t.Run("a chain: its commits, the root first", func(t *testing.T) {
          root, _ := c.WriteChainRoot(ctx, []byte(`{"n":1}`), "request", false)
          _ = c.PublishChainRoot(ctx, git.ReviewRefs, "43", root)
          _, _ = c.AppendChainCommit(ctx, git.ReviewRefs, "43", []byte(`{"n":2}`), "approve", false)
          commits, err := f.Read(ctx, c, "43")
          // err == nil, len(commits) == 2, commits[0].ID == root,
          // string(commits[0].Payload) == `{"n":1}`
      })
      t.Run("a blob: the legacy error, the slug printed as is", func(t *testing.T) {
          writeBlobRef(t, c, "refs/zf/reviews/50%off")
          commits, err := f.Read(ctx, c, "50%off")
          // commits == nil, errors.Is(err, errLegacy),
          // err.Error() == "review 50%off: old blob format"
      })
  }
  ```

  The comments are the assertions to write; the setup calls check their errors with `t.Fatalf`.

- [ ] **Step 2: Run them, expect a build failure**

  Run: `mise exec -- go test ./internal/chain/...`
  Expected: FAIL, `undefined: Encode` (and `Decode`, `Family`).

- [ ] **Step 3: Implement `internal/chain/glue.go`** with the signatures above.

  - `Encode`: `json.NewEncoder` on a buffer, `SetEscapeHTML(false)`, `bytes.TrimSpace`; the body of `review/repo.go:27-35` moves here.
  - `Decode`: `ops` starts as `make([]Op, 0, len(commits))`; a refused op is appended like any other. Its doc comment states the callback's contract: on refusal it still returns an op holding the commit's ID and parents, which `Order` needs to keep the chain connected.
  - `Read`: `ChainRefKind`; absent → `nil, nil`; legacy → `fmt.Errorf("%s: %w", f.Name(slug), f.Legacy)`; then `ReadChainCommits`. Both git errors are wrapped as `fmt.Errorf("read %s: %w", f.Name(slug), err)`.
  - `Fetch`, `Push`, `Sync`: `f.Merge(ctx, c)`, return its error as is, then `c.FetchChains(ctx, f.Refs, payload, silent)`, `c.PushChain(ctx, f.Refs, slug, payload)`, `c.SyncChains(ctx, f.Refs, payload)`. These three have no test here: the `review` and `branch` suites drive them in Tasks 2 and 3.

- [ ] **Step 4: Run the tests, expect PASS**

  Run: `mise exec -- go test ./internal/chain/... -v`
  Expected: PASS, `TestOrder` included.

- [ ] **Step 5: Docs**

  - `internal/chain/chain.go:1-2`: the package comment says the package holds what the chain families (`refs/zf/branches/*`, `refs/zf/issues/*`, `refs/zf/reviews/*`) share: the order of their ops and the glue between a fold and the git plumbing.
  - `CLAUDE.md:285`: `internal/chain/chain_test.go` — the op ordering the three folds use; add a line for `internal/chain/glue_test.go` — `Encode`, `Decode`, `Family.Read`.
  - `CLAUDE.md:792`: after "the git glue (`repo.go`)", one sentence: what the three share lives in `internal/chain` (`Order`, `Encode`, `Decode`, and `Family` for the two families keyed by slug).

- [ ] **Step 6: Checkpoint**

  Run: `mise exec -- go build ./... && mise exec -- go test ./internal/chain/... && make lint`
  Expected: all green. No commit.

---

### Task 2: `review` on the helpers, `Fetch` / `FetchQuiet`

**Files:**
- Modify: `review/repo.go` (`marshalOp` :23, `Load` :41, `foldCommits` :66, `Fetch` :190, `Push` :201, `Sync` :213)
- Create: `review/fetch_quiet_test.go`
- Modify: `cmd/home_data.go:196`, `cmd/issue/close_remote.go:156`
- Modify (call sites only): `review/repo_test.go:512`, `cmd/review/review_e2e_test.go` (ten calls), `cmd/review/decision_e2e_test.go:367`, `cmd/review/start_e2e_test.go:78`
- Modify: `CLAUDE.md:448`, `CLAUDE.md:456`

**Interfaces:**
- Consumes: Task 1's `chain.Encode`, `chain.Decode`, `chain.Family`.
- Produces: `review.Fetch(ctx context.Context, c *git.Client) error` and `review.FetchQuiet(ctx context.Context, c *git.Client) error`, replacing `review.Fetch(ctx, c, silent bool)`. `Load`, `Push`, `Sync`, `Append`, `ReplaceLegacyWith`, `List` keep their signatures.

- [ ] **Step 1: Impact.** GitNexus upstream impact on `marshalOp`, `foldCommits`, `Load`, `Fetch`, `Push`, `Sync` of `review/repo.go`; report.

- [ ] **Step 2: Write the failing test** `review/fetch_quiet_test.go`, on the model of `branch/fetch_quiet_test.go`:

  ```go
  func TestFetchQuiet(t *testing.T) {
      t.Parallel()

      t.Run("fetches like Fetch", func(t *testing.T) {
          t.Parallel()
          origin := newOrigin(t)
          dev, other := newRepo(t, "dev", origin), newRepo(t, "other", origin)
          ctx := t.Context()

          mustAppend(t, dev, "42", Op{Type: OpRequest, FeatureSHA: "f1"})
          // Push(ctx, dev, "42") == nil, FetchQuiet(ctx, other) == nil
          // mustLoad(t, other, "42").Status == StatusInReview
      })

      t.Run("prints nothing when the remote is down", func(t *testing.T) {
          t.Parallel()
          dir := newRepo(t, "dev", "/nonexistent/origin.git").WorkingTreeRoot()
          var out, errOut bytes.Buffer
          c, _ := git.NewClientAt(&pkg.IO{Out: &out, Err: &errOut}, dir)
          err := FetchQuiet(t.Context(), c)
          // err != nil, out.Len()+errOut.Len() == 0
      })
  }
  ```

- [ ] **Step 3: Run it, expect a build failure**

  Run: `mise exec -- go test ./review/... -run TestFetchQuiet`
  Expected: FAIL, `undefined: FetchQuiet`.

- [ ] **Step 4: Rewrite the glue of `review/repo.go`**

  - Declare `var family = chain.Family{Refs: git.ReviewRefs, Legacy: ErrLegacyReview, Label: "review %s", Merge: mergePayload}`.
  - `marshalOp`: keep the two lines that read the author and stamp `V`, `At`, `Author`; end with `return chain.Encode(op.Type, op)`.
  - `foldCommits`: `chain.Decode(family.Name(slug), commits, DecodeOp)`, then `Fold` and `st.Warnings`.
  - `Load`: `family.Read`; nil commits → `nil, nil`; else fold.
  - `Fetch(ctx, c)` is `family.Fetch(ctx, c, false)` and keeps today's doc comment (a failed fetch still reconciles); `FetchQuiet(ctx, c)` is `family.Fetch(ctx, c, true)`, documented as in `branch`: "Fetch printing nothing, git's error block included: the caller words the failure."
  - `Push` is `family.Push`, `Sync` is `family.Sync`.
  - `Append` and `ReplaceLegacyWith` are not touched. Drop the imports that became unused.

- [ ] **Step 5: Update the call sites.** `Fetch(ctx, x, true)` → `FetchQuiet(ctx, x)` in `cmd/home_data.go:196`, `cmd/issue/close_remote.go:156` and `review/repo_test.go:512`; `Fetch(ctx, x, false)` → `Fetch(ctx, x)` in the three `cmd/review` test files. Nothing else in those tests changes.

- [ ] **Step 6: Run the suites, expect PASS**

  Run: `mise exec -- go test ./review/... ./cmd/review/... ./cmd/issue/... ./cmd/issueflow/... ./cmd/branch/... && mise exec -- go test ./cmd/`
  Expected: PASS.

- [ ] **Step 7: Docs.** `CLAUDE.md:448`: `review.Fetch` silent → `review.FetchQuiet`. `CLAUDE.md:456`: the command becomes `mise exec -- go test ./issue/... ./branch/... ./review/... -run "FetchQuiet" -v`.

- [ ] **Step 8: Checkpoint**

  Run: `mise exec -- go build ./... && make lint`
  Expected: green. No commit.

---

### Task 3: `branch` on the helpers

**Files:**
- Modify: `branch/repo.go` (`marshalOp` :25, `foldCommits` :54, `Load` :74, `Fetch` / `FetchQuiet` / `fetch` :288-301, `Push` :321, `Sync` :347)

**Interfaces:**
- Consumes: Task 1's `chain.Encode`, `chain.Decode`, `chain.Family`.
- Produces: nothing new. Every exported signature of `branch` stays.

- [ ] **Step 1: Impact.** GitNexus upstream impact on `marshalOp`, `foldCommits`, `Load`, `Fetch`, `FetchQuiet`, `Push`, `Sync` of `branch/repo.go`; report. `Load` and `Fetch` have many callers: a HIGH risk is expected and is reported, the signatures do not change.

- [ ] **Step 2: Rewrite the glue of `branch/repo.go`**

  - Declare `var family = chain.Family{Refs: git.BranchRefs, Legacy: ErrLegacyBranch, Label: "branches of %s", Merge: mergePayload}`.
  - `marshalOp`, `foldCommits`, `Load`: as in Task 2, with this family.
  - `Fetch` is `family.Fetch(ctx, c, false)`, `FetchQuiet` is `family.Fetch(ctx, c, true)`; the unexported `fetch` goes.
  - `Push`: `family.Push`, then on error the existing hint about a remote blob (`branch/repo.go:332-341`), unchanged.
  - `Sync` is `family.Sync`.
  - `Reconcile`, `Start`, `SetStatus`, `appendOp`, `Find`, `List`, `ListRows`, `mergePayload` are not touched. Drop the imports that became unused.

- [ ] **Step 3: Run the suites, expect PASS**

  Run: `mise exec -- go test ./branch/... ./cmd/branch/... ./cmd/issue/... ./cmd/issueflow/... ./cmd/mergeflow/... ./cmd/review/... ./cmd/commit/... && mise exec -- go test ./cmd/`
  Expected: PASS, no test file edited.

- [ ] **Step 4: Checkpoint**

  Run: `mise exec -- go build ./... && make lint`
  Expected: green. No commit.

---

### Task 4: `issue` takes `Encode` and `Decode`

**Files:**
- Modify: `issue/repo.go` (`marshalOp` :25, `foldCommits` :124)
- Modify: `issue/repo_test.go` (two new functions appended)

**Interfaces:**
- Consumes: Task 1's `chain.Encode`, `chain.Decode`.
- Produces: nothing new. `issue` declares no `Family`.

- [ ] **Step 1: Impact.** GitNexus upstream impact on `marshalOp` and `foldCommits` of `issue/repo.go`; report.

- [ ] **Step 2: Write the tests**, appended to `issue/repo_test.go`:

  ```go
  func TestCreate_KeepsBracketsInOpJSON(t *testing.T) {
      t.Parallel()
      c, ctx := newRepo(t, "alice", ""), t.Context()

      rec, err := Create(ctx, c, NewIssue{Title: "A & B <c>", BranchType: "fix"})
      raw := runGit(t, c.WorkingTreeRoot(), "show", "refs/zf/issues/"+rec.ID+":op.json")

      t.Run("op.json holds them as typed", func(t *testing.T) {
          // strings.Contains(raw, `"author":"alice <alice@test.com>"`)
          // strings.Contains(raw, `"title":"A & B <c>"`)
      })
      t.Run("the record reads them back", func(t *testing.T) {
          // rec.Title == "A & B <c>", rec.Author == "alice <alice@test.com>"
      })
      t.Run("an op an older binary escaped reads the same", func(t *testing.T) {
          // json.Marshal escapes <, > and &, as marshalOp did before.
          old, _ := json.Marshal(Op{
              V: OpVersion, Type: OpSetTitle, At: "2026-01-01T00:00:00Z",
              Author: "bob <bob@test.com>", Value: "X & Y <z>",
          })
          // !bytes.ContainsAny(old, "<>&")
          _, _ = c.AppendChainCommit(ctx, git.IssueRefs, rec.ID, old, OpSetTitle, false)
          got, _ := Load(ctx, c, rec.ID)
          // got.Title == "X & Y <z>", len(got.Warnings) == 0
      })
  }

  func TestList_ARefThatIsNotARootIsNotDecoded(t *testing.T) {
      t.Parallel()
      c, ctx := newRepo(t, "alice", ""), t.Context()

      good, _ := Create(ctx, c, NewIssue{Title: "Good", BranchType: "fix"})
      junk, _ := c.AppendChainCommit(ctx, git.IssueRefs, good.ID, []byte(`{not json`), "junk", false)
      _ = Append(ctx, c, good.ID, &Op{Type: OpAddComment, Body: "after the junk"})
      tip, _ := c.ChainTip(ctx, git.IssueRefs, good.ID)
      // A ref named after a commit that is not its chain's root.
      _ = c.PublishChainRoot(ctx, git.IssueRefs, tip, tip)

      _, warnings, err := List(ctx, c)

      t.Run("two warnings: the malformed op of the good issue, the bad ref", func(t *testing.T) {
          // err == nil, len(warnings) == 2
          // one is "WARN: issue "+good.ID+": skipping malformed op "+junk
          // one starts with "WARN: skipping issue ref "+tip+":"
      })
      t.Run("the bad ref's chain is not decoded", func(t *testing.T) {
          // no warning starts with "WARN: issue "+tip+":"
      })
  }
  ```

  The setup calls check their errors with `t.Fatalf`.

- [ ] **Step 3: Run them**

  Run: `mise exec -- go test ./issue/... -run "TestCreate_KeepsBracketsInOpJSON|TestList_ARefThatIsNotARootIsNotDecoded" -v`
  Expected: `TestCreate_KeepsBracketsInOpJSON/op.json_holds_them_as_typed` FAILS (the brackets are escaped today). `TestList_ARefThatIsNotARootIsNotDecoded` PASSES already: it guards the rewrite of `foldCommits`.

- [ ] **Step 4: Rewrite `marshalOp` and `foldCommits` in `issue/repo.go`**

  - `marshalOp`: keep its doc comment and the stamp with `time.RFC3339Nano`; end with `return chain.Encode(op.Type, op)`.
  - `foldCommits`: first look for the root (`slices.ContainsFunc`: a commit whose ID is `id` and that has no parent) and return `Record{}, nil, false` without it; then `chain.Decode("issue "+id, commits, DecodeOp)`, `Fold`, `rec.Warnings`.
  - Nothing else in the file changes.

- [ ] **Step 5: Run the suites, expect PASS**

  Run: `mise exec -- go test ./issue/... ./git/... ./cmd/issue/... ./cmd/issueflow/... && mise exec -- go test ./cmd/`
  Expected: PASS, `TestChainRef_FixedRoot` and the mirror suites included, no existing test edited.

- [ ] **Step 6: Checkpoint**

  Run: `mise exec -- go build ./... && make lint`
  Expected: green. No commit.

---

### Task 5: The whole tree

- [ ] **Step 1: Full gate**

  Run: `mise exec -- go build ./... && mise exec -- go test ./... && make lint`
  Expected: green.

- [ ] **Step 2: Check what is left of the copies**

  Run: `grep -n "SetEscapeHTML\|skipping malformed op\|ChainRefKind" branch/repo.go review/repo.go issue/repo.go`
  Expected: `ChainRefKind` in `branch.Start` and `review.Append` only; no `SetEscapeHTML`, no `skipping malformed op`.

- [ ] **Step 3: Graph check before the user commits**

  Run: `node .gitnexus/run.cjs detect-changes --scope all --repo .`
  Expected: the changed symbols are the ones this plan names; re-run if it reports `partial` or `truncated`.

- [ ] **Step 4: Report to the user**

  The changed files, the line counts of the three `repo.go` before and after against `internal/chain/glue.go`, and the two `ROADMAP.md` edits left to them: the "Architecture cleanup" entry is done, and the open question that a failed issue fetch returns before reconciling while `branch` and `review` reconcile anyway. No commit.
