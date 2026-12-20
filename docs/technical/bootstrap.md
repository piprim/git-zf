# Bootstrap
<!-- peerdoc:technical -->

From a fresh clone to a binary that builds, runs and passes its tests. The steps below were read in the code and its tool files, not run.

The tasks named here are make tasks of the `Makefile`, described one by one in [Tasks: make](tasks-make.md); the npm scripts of the site are in [Tasks: npm](tasks-npm.md).

## Prerequisites

| Tool | Version | Stated in | Needed for |
|---|---|---|---|
| `go` | `1.25.0` | `go.mod:3` (`go 1.25.0`); the release workflow sets up Go `1.25` (`.github/workflows/release.yml:20-23`) | `build`, `install`, `test`, `docs-check`, `docs-gen` |
| `gotestsum` | `v1.13.0` | a tool of the module: `tool gotest.tools/gotestsum` (`go.mod:60`), its version at `go.mod:57`. Run as `go tool gotestsum`, so `go` fetches it like any dependency; nothing to install by hand | `test` |
| `golangci-lint` | not pinned. `.golangci.yml` is in the version 2 format of its configuration (`.golangci.yml:2`) and sets `run.go: "1.24"` (`.golangci.yml:4`) | `.golangci.yml`, `Makefile:40-41`. No file of the repository installs it: it must be on `PATH` | `lint` |
| `node` | `>=20.0` | `website/package.json:46-48` (`engines`); the `pages` workflow uses node `22` (`.github/workflows/pages.yml:26-28`) | the documentation site only (`docs`) |
| `npm` | not pinned | `website/package-lock.json`, which `npm ci` reads | the documentation site only (`docs`) |

`git` must be on `PATH`: git-zf runs the git command line (`git/git.go:63`, `git/git.go:74`), and so do its tests (`internal/gittest/gittest.go:51`).

Some tests skip themselves when a tool is missing, without failing: `ssh-keygen` for the tests that sign (`internal/gittest/gittest.go:21-22`), `bash` and bash-completion for the completion test (`cmd/completion/completion_test.go:72-77`), `sh` for the AI-fill tests (`commit/ai_run_test.go:27-28`), a pseudo-terminal for `TestDiscardInput` (`tui/discard_linux_test.go`).

## The steps, in order

1. **Clone** the repository. Nothing has to be generated before a build: the module has no `go:generate` directive, and the only file the build embeds, `config/default.toml` (`config/config.go:24`), is committed. The Go dependencies are those of `go.mod` and `go.sum`, both committed; there is no `vendor` directory, so `go` downloads them on the first build or test.
2. **Build**: `make build`, or `make` alone, whose default goal `all` depends on `build` (`Makefile:7`).
   - Needs: `go`.
   - Runs: `CGO_ENABLED=0 go build -o ./bin/git-zf` with `-ldflags "-X github.com/piprim/git-zf/cmd.Version=<VERSION>"`, `VERSION` being the tag on `HEAD` (`git describe --tags --exact-match`), else `dev` (`Makefile:1-5`, `Makefile:34-35`).
   - Produces: `./bin/git-zf`, a binary built without cgo. `bin` is ignored by git (`.gitignore:1`).
3. **Install**, to run it as `git zf` (see "The ways to run it" below). Either is enough. `make install` does not depend on step 2; `./bin/git-zf install` needs the binary step 2 produces:
   - `make install`: `CGO_ENABLED=0 go install` with the same `-ldflags` (`Makefile:11-12`). Produces `git-zf` in Go's bin directory (the path `go list -f '{{.Target}}' .` gives), then warns on stderr, without failing, when a `git-zf` in `$(git --exec-path)` or earlier on `PATH` would run instead, or when that directory is not on `PATH` (`Makefile:13-26`). The comment above it says why: no root is needed, and git finds the binary on `PATH` (`Makefile:9-10`).
   - `./bin/git-zf install`, after step 2: the `install` command copies the running binary into the directory `git --exec-path` prints, mode `0755` (`cmd/install/install.go:28-64`, `git/system.go:12-13`). It needs write access to that directory; its help says to run it with `sudo` when it is not writable (`cmd/install/install.go:20-22`).
4. **Check** it, as the next section says.

Optionally, the documentation site, which needs `node` and `npm`:

5. **Build the site**: `make docs`. It first runs `docs-gen` (`go run ./internal/docgen -out website/docs/reference/commands`), which rewrites the committed command pages `website/docs/reference/commands/git_zf*.md` from the commands' help (`Makefile:43-44`, `internal/docgen/main.go`), then, in `website/`, `npm ci` and `npm run build`, the npm script `build`, which is `docusaurus build` (`Makefile:49-50`, `website/package.json:8`). Produces `website/node_modules` and `website/build`, both ignored by git (`.gitignore:7-8`).

## The ways to run it

| Way | Command | From |
|---|---|---|
| The built binary, directly | `./bin/git-zf` | step 2 |
| As a git subcommand, from Go's bin directory | `git zf` | `make install`, when that directory is on `PATH` |
| As a git subcommand, from git's exec path | `git zf` | `./bin/git-zf install` |

Each way runs the same program (`main.go`): with no subcommand it opens the home screen when stdin is a terminal; without a terminal on stdin it prints the help, and with a terminal outside a git repository it prints `not a git repository` then the help (`cmd/home.go:68-83`). The `--debug` (`-d`) flag prints debug logs to stdout (`cmd/root.go:102-111`); see [Configuration](configuration.md).

The help of `install` says to run `git zf init` once per repository afterwards, so that `git fetch` brings what git-zf records under `refs/zf/` (`cmd/install/install.go:24-26`, `cmd/init/init.go:77-78`).

## How to check it works

| Check | Command | What it runs | Needs |
|---|---|---|---|
| Tests | `make test` | `go tool gotestsum --format testdox -- -v ./...`: every test of the module (`Makefile:37-38`) | `go`, `git`; `gotestsum` comes with the module |
| Lint | `make lint` | `golangci-lint run ./...` with the rules of `.golangci.yml`, which does not lint test files (`run.tests: false`, `.golangci.yml:6`) (`Makefile:40-41`) | `golangci-lint` on `PATH` |
| Command pages up to date | `make docs-check` | `go test ./internal/docgen/...` (`Makefile:46-47`): `TestGenerate_MatchesCommitted` fails when a committed command page is missing, differs or is stale, and says to run `make docs-gen` (`internal/docgen/main_test.go:144-180`) | `go` |

`make test` runs the `internal/docgen` tests too, so it covers `docs-check`. No CI workflow runs any of these checks: the workflows under `.github/workflows/` run GoReleaser, build the site, and run AI reviews.
