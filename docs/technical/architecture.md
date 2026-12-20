# Architecture
<!-- peerdoc:technical -->

git-zf is one Go module, `github.com/piprim/git-zf` (`go.mod:1`, `go 1.25.0`). It builds one binary, `git-zf`, that git runs as `git zf`. A second main, `internal/docgen`, writes the command pages of the documentation site.

## The units

The module has one build-system module, so the units are the top-level directories that hold code; `cmd` and `internal` are replaced by their subdirectories, and the files directly in `cmd/` are the unit `cmd`. "Depends on" lists the units of this module that the unit's non-test files import (as `go list -f '{{.Imports}}'` reports them); for the test helpers (`branch/branchtest`, `review/reviewtest`, `tracker/fake`, `internal/gittest`), the row also lists the units whose test files import them.

### The command layer (`cmd/`)

| Unit | Path | What it holds | Depends on |
|---|---|---|---|
| `cmd` | `cmd/root.go`, `cmd/home.go`, `cmd/home_data.go` | The composition root: `GetRootCmd` builds every command group and the root Cobra command; `branchActions` lends the issue and log groups' actions to the branch table; `runHome` and `gatherHome` are the home screen opened by `git zf` with no subcommand. Its tests hold `imports_test.go` (see "The rules the code enforces") | `branch`, `cmd/branch`, `cmd/cmdutil`, `cmd/commit`, `cmd/completion`, `cmd/config`, `cmd/init`, `cmd/install`, `cmd/issue`, `cmd/issueflow`, `cmd/log`, `cmd/review`, `cmd/uninstall`, `cmd/version`, `config`, `git`, `internal/pkg`, `issue`, `review`, `tracker/forgejo`, `tracker/github`, `tracker/redmine`, `tui` |
| `cmd/branch` | `cmd/branch/` | The `branch` command group: the branch table and its keys, `list`, `new`, `close`, `merge`, `pr`, `prune`, `prune-tracker`, the close of the reviews of the branches `prune`, `prune-tracker` and `close` end | `branch`, `cmd/cmdutil`, `cmd/issueflow`, `cmd/mergeflow`, `cmd/pushflow`, `commit`, `config`, `git`, `internal/pkg`, `issue`, `review`, `tracker`, `tty`, `tui` |
| `cmd/commit` | `cmd/commit/` | The `commit` command, its `--issue` flag, the pull-request offer after a push | `branch`, `cmd/cmdutil`, `cmd/issueflow`, `cmd/pushflow`, `commit`, `config`, `git`, `issue`, `tracker`, `tui` |
| `cmd/issue` | `cmd/issue/` | The `issue` command group: `new`, `show`, `edit`, `comment`, `label`, `sync`, `start`, `list` (the issue table), `close`, `abandon` | `branch`, `cmd/cmdutil`, `cmd/issueflow`, `cmd/mergeflow`, `cmd/pushflow`, `commit`, `config`, `git`, `internal/pkg`, `issue`, `review`, `tracker`, `tty`, `tui` |
| `cmd/review` | `cmd/review/` | The `review` command group and its menu: `request`, `start`, `approve`, `reject`, `cancel`, `list`, `status`, `fetch`, `sync`, `track`, and the hidden `guard` and `guard-commit` | `branch`, `cmd/cmdutil`, `cmd/issueflow`, `cmd/pushflow`, `config`, `git`, `review`, `tracker`, `tui` |
| `cmd/log` | `cmd/log/` | The `log` command and `RunLog`, the log view the branch table also opens | `cmd/cmdutil`, `config`, `git`, `tui` |
| `cmd/config` | `cmd/config/` | The `config` command group: `init` (writes a default file in the home or the repository) and `show` | `config`, `tui` |
| `cmd/init` | `cmd/init/` | The `init` command: adds the fetch refspecs of `refs/zf/` to every remote, and removes a hook an older version installed when the file still holds it unchanged | `git`, `internal/pkg` |
| `cmd/install` | `cmd/install/` | The `install` command: copies the binary into git's exec path (`git --exec-path`) | `config`, `git` |
| `cmd/uninstall` | `cmd/uninstall/` | The `uninstall` command: removes it from there | `config`, `git` |
| `cmd/completion` | `cmd/completion/` | The `completion` command (bash, zsh, fish, powershell) | `config` |
| `cmd/version` | `cmd/version/` | The `version` command | `config` |
| `cmd/cmdutil` | `cmd/cmdutil/` | What the command packages share: opening a `git.Client` on a command's streams (`IOForCmd`, `NewClientForCmd`, `NewMainClientForCmd`), `RunMenu` and `RunSub`, the push flags | `config`, `git`, `internal/pkg`, `tui` |
| `cmd/issueflow` | `cmd/issueflow/` | A flow package: behaviour several command groups use — starting an issue (`StartRow`, `StartID`), the rows of the issue table, the reconcile with the tracker, tracking a branch (`Track`, `TrackPlain`), the review checks at close, pull requests | `branch`, `config`, `git`, `issue`, `review`, `tracker`, `tui` |
| `cmd/mergeflow` | `cmd/mergeflow/` | A flow package: the merge engine of `issue close` and `branch merge` (strategy, confirm, classic, squash, rebase, forge merge, worktrees) | `commit`, `config`, `git`, `tracker`, `tui` |
| `cmd/pushflow` | `cmd/pushflow/` | A flow package: the offer to push a branch after an action | `git`, `internal/pkg`, `tui` |

### The domain and the plumbing

| Unit | Path | What it holds | Depends on |
|---|---|---|---|
| `branch` | `branch/` | The tracked branches, stored as chains under `refs/zf/branches/`: the fold (`record.go`), the git glue (`repo.go`), the rows of the branch table (`table.go`). `branch/branchtest` seeds branch chains for the tests of other packages | `git`, `internal/chain`, `internal/text`; `branchtest`: `branch`, `git`, imported by the tests of `cmd`, `cmd/branch`, `cmd/commit`, `cmd/issue`, `cmd/issueflow`, `cmd/review` |
| `issue` | `issue/` | The issues stored under `refs/zf/issues/`: the fold, the git glue, the rows of the issue table, the mirror with a tracker (`mirror.go`) | `branch`, `git`, `internal/chain`, `internal/text`, `tracker` |
| `review` | `review/` | The reviews stored under `refs/zf/reviews/`: the fold and the git glue. `review/reviewtest` seeds review chains for the tests of other packages | `branch`, `git`, `internal/chain`, `internal/text`; `reviewtest`: `git`, `review`, imported by the tests of `cmd`, `cmd/branch`, `cmd/issue`, `cmd/issueflow`, `cmd/review` |
| `internal/chain` | `internal/chain/` | What the three chain families share: the order of their ops (`Order`), `Encode`, `Decode`, and `Family` | `git` |
| `git` | `git/` | `Client`, which drives the system `git` binary against one working tree (`git/git.go:41`, `gitCmd` at `git/git.go:72`): status, commit, diff, log, merge, push, worktrees, and the chain plumbing (`chain_ref.go`, `chain_ref_sync.go`) | `internal/pkg` |
| `tracker` | `tracker/` | The `Tracker` interface, its optional capabilities (pull requests, a single label), and the registry of adapters (`Register`, `New`, `tracker/tracker.go:144`) | `config`, `internal/text` |
| `tracker/github`, `tracker/forgejo`, `tracker/redmine` | `tracker/<name>/` | The adapters. Each registers itself in an `init()` (`init.go`); `forgejo` registers `forgejo` and `gitea` | `config`, `tracker`; `forgejo` also `internal/text` |
| `tracker/fake` | `tracker/fake/` | An in-process `Tracker`, registered as `fake`, for tests | `config`, `tracker`. Imported by the tests of `cmd/branch`, `cmd/commit`, `cmd/issue`, `cmd/issueflow`, `cmd/mergeflow`, `cmd/review`, `issue` |
| `commit` | `commit/` | The commit form, its history, its AI fill (`ai.go`) | `config`, `git`, `internal/pkg`, `internal/text`, `tui` |
| `config` | `config/` | `AppConfig` and `Load`: the embedded `config/default.toml`, then each `.git-zf.toml` found (`config/config.go:221`); the `[log]` and `[ui]` sections | `internal/gitdir` |
| `tui` | `tui/` | The interactive screens: the home screen, the issue and branch tables, the log view, the forms, the split screen (`session.go`, `split.go`) | `branch`, `config`, `git`, `issue`, `tracker` |
| `tty` | `tty/` | The issue and branch tables printed as text when stdin is not a terminal | `branch`, `issue` |

### Support

| Unit | Path | What it holds | Depends on |
|---|---|---|---|
| `internal/pkg` | `internal/pkg/` | `IO`, the standard streams of a command; `Cmd` and `RunInteractive`, which run a subprocess on them; `Spin`, the spinner | none |
| `internal/text` | `internal/text/` | Cleaning of strings that come from outside the process (other clones' chains, a tracker) | none |
| `internal/gitdir` | `internal/gitdir/` | `Common`: the common `.git` directory, through `git rev-parse` | none |
| `internal/gittest` | `internal/gittest/` | Test helpers for packages that drive real repositories | none. Imported by the tests of `git`, `review`, `cmd/issue`, `cmd/review` |
| `internal/docgen` | `internal/docgen/` | A main: see "The entry points" | `cmd` |
| `website` | `website/` | The documentation site, a Docusaurus 3.10.2 project (`website/package.json`): hand-written pages under `website/docs/`, and the command pages `internal/docgen` writes into `website/docs/reference/commands/` | none (no Go code) |
| `script` | `script/` | Shell scripts that drive an installed `git zf`: two live demos of a parallel review (`script/demo/`) and a manual test of the same workflow (`script/test/manual-test-parallel-review.sh`) | the installed binary |
| `scripts` | `scripts/split-check.sh` | A manual check of the split screen: builds `./bin/git-zf`, seeds a throwaway repository whose pre-commit hook reads stdin, prints the steps to follow | the binary it builds |

## The rules the code enforces

| Rule | Where |
|---|---|
| A command package (a directory directly under `cmd/` that is neither a flow package nor `cmdutil`) imports, from `cmd/`, only `cmd/cmdutil`, `cmd/issueflow`, `cmd/mergeflow` and `cmd/pushflow`: never another command package, never `cmd` itself | depguard rule `command-packages`, `.golangci.yml:126`; `cmd/imports_test.go:33` |
| A flow package (`cmd/*flow`) imports, from `cmd/`, only flow packages; it imports neither Cobra (`github.com/spf13/cobra`, its subpackages included) nor `github.com/spf13/pflag` | depguard rule `flow-packages`, `.golangci.yml:140`; `cmd/imports_test.go:30` |
| `cmd/cmdutil` imports nothing under `cmd/` | depguard rule `cmdutil-leaf`, `.golangci.yml:155`; `cmd/imports_test.go:28` |
| No `github.com/sirupsen/logrus` and no `github.com/uber-go/zap`: "logging is allowed only by log/slog" | depguard rule `logger`, `.golangci.yml:117` |
| No import of `crypto/md5` or `crypto/sha1` | revive rule `imports-blocklist`, `.golangci.yml:349` (revive runs with `enable-all-rules: true`, `.golangci.yml:244`) |
| No dot import, except of `github.com/onsi/ginkgo/v2` and `github.com/onsi/gomega` | revive rule `dot-imports`, `.golangci.yml:288` |
| Packages under `internal/` are importable only from inside this module | the Go toolchain's `internal` rule, on the module path of `go.mod:1` |
| No import cycle between units (so `branch`, which `issue`, `review`, `tui` and `tty` import, cannot import them) | the Go compiler |

How the two checks of the `cmd/` rules differ:

- `TestImportRules` (`cmd/imports_test.go:79`) runs `go list ./...` from `cmd/` and checks the non-test imports of every package under `cmd/`, however deep, except `cmd` itself (`cmd/imports_test.go:94`). A package belongs to the directory directly under `cmd/` that holds it; a flow package is one whose directory name ends in `flow` (`importAllowed`, `cmd/imports_test.go:14`). `TestImportAllowed` (`cmd/imports_test.go:38`) pins the cases.
- depguard matches only the files directly in a directory under `cmd/` (`**/cmd/*/*.go`, `.golangci.yml:129`), and golangci-lint does not lint test files (`run.tests: false`, `.golangci.yml:6`). The comment above the rules (`.golangci.yml:123`) asks that a new flow package be added to the two `allow` lists.

Both checks run when someone runs them: `make test` (`Makefile:37`) runs the whole test suite, `make lint` (`Makefile:40`) runs golangci-lint. No workflow under `.github/workflows/` runs either.

## The rules it follows but nothing enforces

Each line is a deduction from the import lists above.

- `branch`, `issue` and `review` import no package of `cmd/`, nor `tui` or `tty`; `CLAUDE.md` ("Architecture") describes each as a pure fold (`record.go`) and its git glue (`repo.go`).
- Only `cmd` imports the tracker adapters, as blank imports (`cmd/root.go:23`); every other unit reaches a tracker through `tracker.New` and the registry.
- `git` imports no unit of the module but `internal/pkg`; `config` none but `internal/gitdir`.
- `tracker/fake`, `branch/branchtest`, `review/reviewtest` and `internal/gittest` are imported by test files only. `internal/gittest` imports nothing from the module, as its package comment says (`internal/gittest/gittest.go:1`).
- `CLAUDE.md` asks that a test seed a tracked branch with `branchtest.Seed` and a review with `reviewtest.Seed`, "never by writing refs by hand"; nothing checks it.

## The entry points

### `main.go`

The `git-zf` binary. `main` defers `tui.CloseScreen` (a screen may have split the terminal), builds the root command with `cmd.GetRootCmd` and executes it (`main.go:13`). On an error, `fatalError` closes the screen, logs the error on stderr through `log/slog` and exits with 1 (`main.go:26`). The build injects `cmd.Version` with `-ldflags` (`Makefile:5`, `.goreleaser.yml`).

`GetRootCmd` (`cmd/root.go:51`) wires:

- the default `slog` logger, at warn level on stderr; at debug level on stdout with `--debug` (`cmd/root.go:52`, `cmd/root.go:102`);
- the configuration (`initConfig`, `cmd/root.go:177`): `config.Load` on the file of the home directory, then the one of the repository's common git directory, then `tui.Configure` with the `[ui]` values;
- the command groups (`cmd/root.go:113`, `cmd/root.go:127`): `issue`, `branch` (with `branchActions`, which lends it `issue.CloseIssue` and `logcmd.RunLog`), `commit`, `config`, `review` and `log` are built with the configuration; `version` with `cmd.Version`; `init`, `completion`, `install` and `uninstall` with no argument; `review.TrackCmd` is added under `issue` and `branch` too (`cmd/root.go:124`);
- the tracker adapters, by blank import (`cmd/root.go:23`);
- the root command's `RunE`: `runHome` (`cmd/home.go:68`), which offers `commit`, `issue`, `branch`, `review`, `log` (`rootMenu`, `cmd/root.go:43`) and runs the picked one with `cmdutil.RunSub`.

### `internal/docgen/main.go`

Writes one Markdown page per visible command into a directory, `website/docs/reference/commands` by default (`-out`, `internal/docgen/main.go:21`). It builds the command tree with `cmd.GetRootCmd` under a temporary `HOME` and working directory, so that only the embedded defaults shape the help (`isolate`, `internal/docgen/main.go:125`), removes the `git_zf*.md` pages already there and writes the new ones with `github.com/spf13/cobra/doc`. `make docs-gen` runs it (`Makefile:43`); `TestGenerate_MatchesCommitted` (`internal/docgen/main_test.go:144`) fails when the committed pages differ from what it generates.

## One call, end to end

`git zf issue new --title "…"`, with the tracker mirror off (`[issue-tracker] mirror` not set). A flag is passed, so no form opens.

1. `main.go:15` calls `cmd.GetRootCmd`: `initConfig` loads the configuration (`config.RepoPath` finds the repository's file through `gitdir.Common`, `config/config.go:279`) and passes `[ui]` to `tui.Configure` (`cmd/root.go:192`); the `issue` group is built (`cmd/root.go:113`, `cmd/issue/issue.go:16`). `main.go:20` executes the root command; Cobra dispatches to `issue new`.
2. `RunE` of `new` (`cmd/issue/new.go:38`) sees `--title` and calls `newRunE` with `interactive` false (`cmd/issue/new.go:51`).
3. `cmdutil.NewClientForCmd` (`cmd/cmdutil/git.go:54`) opens a `git.Client` on the command's streams: `git.NewClient` runs `git rev-parse --show-toplevel` (`git/git.go:51`).
4. `openMirror` (`cmd/issue/record.go:149`) returns nil: the mirror is off.
5. `runNewWithStart` → `createIssue` (`cmd/issue/new.go:83`, `cmd/issue/new.go:116`) → `issue.Create` (`issue/repo.go:76`):
   - `issue.Prepare` (`issue/repo.go:48`) encodes the create op with `chain.Encode` (`internal/chain/glue.go:14`) and writes it with `git.Client.WriteChainRoot` (`git/chain_ref.go:135`): `git hash-object`, `git mktree` (one file, `op.json`), `git commit-tree`. The issue's ID is that commit;
   - `issue.Publish` (`issue/repo.go:65`) → `git.Client.PublishChainRoot` (`git/chain_ref.go:141`): `git update-ref refs/zf/issues/<id>`;
   - `issue.Load` (`issue/repo.go:135`) reads the chain back, decodes each op with `chain.Decode` and `issue.DecodeOp`, which cleans the op's strings with `internal/text` (`issue/record.go:88`), and folds them into a `Record`.
6. `pushIssue` (`cmd/issue/record.go:136`) shows a spinner (`internal/pkg/spin.go:28`) and calls `issue.Push` (`issue/repo.go:276`) → `git.Client.PushChainRefs` (`git/chain_ref_sync.go:421`): one `git push` of the issue's ref, nothing without a remote. A failure is a warning.
7. `issueflow.ReconcileIssues` (`cmd/issueflow/rows.go:51`) calls `Mirror.Reconcile`, which does nothing on a nil mirror (`issue/mirror.go:81`).
8. `createIssue` prints `Created issue <id>: <title>`. No form ran, so no start of a branch is proposed (`cmd/issue/new.go:91`).

Units crossed: `main.go`, `cmd`, `config`, `internal/gitdir`, `tui`, `cmd/issue`, `cmd/cmdutil`, `issue`, `internal/chain`, `internal/text`, `git`, `internal/pkg`, `cmd/issueflow`.

## What the project builds on

From `go.mod`:

| Library | Used for | Where |
|---|---|---|
| `github.com/spf13/cobra` | the command tree, flags, help; `cobra/doc` for the generated pages | `cmd` and every command package, `cmd/cmdutil`, `internal/docgen` |
| `github.com/charmbracelet/bubbletea`, `bubbles` | the full-screen programs: home screen, tables, log view | `tui` |
| `github.com/charmbracelet/huh` | the forms | `tui`, `commit`, `cmd/cmdutil`, `cmd/issueflow`, `cmd/branch`, `cmd/issue`, `cmd/review`, `cmd/config` |
| `github.com/charmbracelet/lipgloss` | styles, and the text tables of `tty` | `tui`, `tty` |
| `github.com/charmbracelet/x/ansi` | measuring, cutting and stripping text that holds ANSI sequences | `tui`, `commit` |
| `github.com/muesli/termenv` | copying to the clipboard through OSC 52 (`termenv.Copy`, `tui/log.go:64`) | `tui` |
| `golang.org/x/term`, `golang.org/x/sys` | whether a stream is a terminal; `unix` terminal handling | `cmd`, `cmd/cmdutil`, `cmd/branch`, `cmd/issue`, `cmd/log`, `cmd/review`, `internal/pkg`, `tui` (`x/sys/unix`: `tui`) |
| `github.com/pelletier/go-toml` | the `.git-zf.toml` files | `config`, `cmd/config` |
| `github.com/google/shlex` | splitting the configured command lines (`[log]`, `ai-cmd`) | `config` |
| `github.com/google/go-github/v73` | the GitHub API | `tracker/github` (Forgejo and Redmine use `net/http` directly) |
| `gotest.tools/gotestsum` | a `tool` of the module, run by `make test` as `go tool gotestsum` | `go.mod` (`tool` directive), `Makefile:38` |

Outside `go.mod`: the system `git` binary, which `git.Client` runs as a subprocess for everything it does (`git/git.go:72`), and Docusaurus for `website/` (`website/package.json`).
