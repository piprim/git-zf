# Unify the chain glue — design

Date: 2026-12-13. Source: the roadmap's "Architecture cleanup" entry, second
half of the cleanup deferred by `2026-11-18-review-health-check-design.md`
(the first half is `2026-12-11-cmd-untangle-design.md`).

## Intent

Same as the first half: "a clean architecture and human understandable
code". Nothing is broken. `branch/repo.go`, `issue/repo.go` and
`review/repo.go` each hold their own copy of the code between the pure fold
(`record.go`) and the git plumbing (`git/chain_ref*.go`); a reader should
find that code once.

## What the code holds today

- The real sync logic is already shared: `git.FetchChains`, `PushChain`,
  `SyncChains`, `ReconcileChainRefs`. What is copied is thin: about 115
  lines in each of `branch` and `review`, about 35 in `issue`.
- `branch` and `review` copy `marshalOp`, `mergePayload`, `foldCommits`,
  `Load` and the `Fetch` / `Push` / `Sync` wrappers, which differ by the
  family and the wording of messages.
- `issue` shares the encoding and the decode loop only. Its ID is the hash
  of its root, its timestamps keep nanoseconds, and its sync has
  foreign-chain repair, a batch push and `SyncResult`.

So the gain is one place to read, not a large deletion: expect the three
files to lose more lines than `internal/chain` gains, by a few dozen.

## Goals

1. The code that encodes an op, decodes the commits of a chain, reads one
   slug-keyed chain and wraps the git sync calls exists once.
2. `branch/repo.go` and `review/repo.go` hold only what is theirs: `Start`,
   `SetStatus`, `Find`, `Reconcile`, `Append`, `ReplaceLegacyWith`, the
   legacy wording.
3. The three families expose the same names for the same thing.

## Non-goals

- Moving `issue` onto `FetchChains` / `PushChain` / `SyncChains`
  (approach 2). Its `Fetch`, `PushAll` and `Sync` are not touched.
- The fetch difference: a failed fetch still reconciles for `branch` and
  `review`, and returns before reconciling for `issue`. Not changed here.
- `List`. What its two slug-keyed copies share is a six-line loop under
  legacy warnings that differ; a helper would not be shorter. It stays.
- The `DecodeOp` header and the `OpVersion` / `OpMerge` constants. Each
  family owns its op schema and may move its version alone.

## Anti-goals

- A change a user can see. Every error and warning keeps its exact text.
- A generic type with hooks or options for the exceptions of `issue`.
- A change of the bytes that make an ID: `importRootTemplate` and
  `WriteFixedChainRoot` are out of reach of this work.

## Approaches

1. **Dedupe only (picked by the user).** Shared helpers used in full by
   `branch` and `review`; `issue` takes the encoding and the decode loop and
   keeps its sync. No behaviour change.
2. **One sync path for the three.** The git layer learns repair, batch push
   and merge counts, and an issue fetch starts reconciling after a failure:
   a visible change in the most tested area.
3. **One generic `Repo[Op, State]` type.** The most uniform, but the
   exceptions of `issue` become hooks, harder to read than three files.

## The design

The helpers go in `internal/chain`, in a new file beside `chain.go`. The
package already holds what the three folds share (`Order`, `ParseAt`); its
doc comment becomes "what the chain families share". It now imports `git`;
`git` imports nothing of it.

- **`Encode(opType string, op any) ([]byte, error)`** — the op.json bytes:
  JSON without HTML escaping, trimmed. It wraps a failure as `marshal
  <opType> op: ...`, the text the three `marshalOp` use today, so that each
  of them keeps its own first line (V, At, Author on its own `Op`; `issue`
  keeps `RFC3339Nano` and its comment) and ends with `return
  chain.Encode(op.Type, op)`.
- **`Decode`** — the loop of `foldCommits`: it calls a family's `DecodeOp`
  on each commit and returns the ops and one `WARN: <label>: skipping
  malformed op <id>` per commit that did not decode. Its doc comment states
  the contract of the callback: on failure it still returns an op holding
  the commit's ID and parents, which `Order` needs to keep the chain
  connected. `issue.foldCommits` looks for its root before it calls
  `Decode`: a chain whose ref does not name its root is not decoded and
  gives no warning, as today.
- **`Family`** — a plain struct of values for a slug-keyed family: its
  `git.ChainRefs`, its legacy error, how it names a chain in a message
  (`review %s`, `branches of %s`) and the func that builds its merge
  payload. Its methods are what `branch` and `review` copy today:
  - `Read`: `ChainRefKind` then `ReadChainCommits`; nil commits for an
    absent chain, the legacy error for a blob. `Load` becomes `Read` and a
    fold.
  - `Fetch(silent)`, `Push`, `Sync`: build the merge payload, call the git
    layer, whose errors name the family already.

  `branch.Reconcile` stays where it is: `review` has no such function, so
  nothing is copied, and its error (`reconcile branches: ...`) needs the
  family's name, which `git.ChainRefs` does not export.

  `branch` and `review` each declare one `Family` value and their exported
  functions become one line. `branch.Push` keeps its hint about a remote
  blob after the call. `issue` declares none.
- **`review.Fetch(ctx, c)` and `review.FetchQuiet(ctx, c)`** replace
  `review.Fetch(ctx, c, silent)`, as in the two other families. Two
  production callers (`cmd/home_data.go`, `cmd/issue/close_remote.go`) and
  about ten test calls change. `review/fetch_quiet_test.go` is added on the
  model of `branch/fetch_quiet_test.go`: nothing today fails when the two
  are swapped.

## Calls made by the author, not asked

- New issue ops stop escaping `<`, `>` and `&` in op.json: the author reads
  `Name <email>` there, where `issue` writes each bracket as a JSON unicode
  escape today. The two other families already do. Every binary reads both.
  No existing ID changes: an ID is computed once, when its root is written.
- `Family` is a struct and not four loose functions taking the same four
  arguments.
- `List` and the `DecodeOp` header stay, against what the approach first
  listed.

## Constraints

- The existing suites are the regression net and are not edited, the
  `review.Fetch` calls aside: `branch/`, `issue/`, `review/`, `git/`, and
  the `cmd/` E2E suites that read the wording of errors and warnings.
- `TestChainRef_FixedRoot` must pass untouched.
- `wrapcheck` and `nolintlint` are on: every return of another package's
  error as is carries an explained `//nolint:wrapcheck`, as `branch/repo.go`
  does today. That is each `marshalOp` (`chain.Encode`), each `Load`
  (`Family.Read`), the one-line `Fetch` / `Push` / `Sync`, and the `Family`
  methods that return the git layer's error.
- New tests in `internal/chain`, each case in a `t.Run`: `Encode` (no HTML
  escaping, no trailing newline, the wording of a failure), `Decode` (a
  malformed commit is kept in the ops and named in a warning), `Family.Read`
  on a real repo (absent, blob with the family's wording, chain).

## Left to the builder

- The names and exact signatures of the helpers, and the name of the file.
- Whether the label of a chain is a format string or a func.
- `CLAUDE.md`: one sentence under "Architecture" on `internal/chain`;
  `review.FetchQuiet` where `review.Fetch` silent is named; `./review/...`
  in the `FetchQuiet` test command; "the op ordering both folds use" names
  three families and the new helpers.
- `ROADMAP.md` is the user's: untouched. The builder's report names the two
  edits it leaves to them (the entry done, the fetch difference).

## Verification

    mise exec -- go build ./... && mise exec -- go test ./...
    make lint
