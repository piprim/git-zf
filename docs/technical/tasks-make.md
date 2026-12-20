# Tasks: make
<!-- peerdoc:technical -->

The `Makefile` at the root of the repository holds eleven tasks, all declared `.PHONY` (`Makefile:55`): none of them is skipped because a file of its name exists. None has a description string; the only comment is the one above `install` (`Makefile:9-10`). The Go packages named here are described in [Architecture](architecture.md); the `VERSION` variable is also a key of the [configuration overview](configuration.md).

No git hook and no CI job calls a make task: the workflows under `.github/workflows/` run GoReleaser (`release.yml`), build the site with `npm ci` and `npm run build` (`pages.yml:31-32`), and run AI reviews (`ai-code-review.yml`). The callers given below are files that tell a person to run a task.

## The variables

Set at the top of the file and read by the tasks (`Makefile:1-5`). Each is a make variable: a value given on make's command line (`make build VERSION=1.2.3`) replaces it.

| Variable | Value | Read by |
|---|---|---|
| `VERSION` | the tag on `HEAD` (`git describe --tags --exact-match`), else `dev` | `LDFLAGS` |
| `TARGET` | `git-zf` | `BIN`, `install` (the names it looks for) |
| `BIN_DIR` | `./bin` | `BIN`, `clean` |
| `BIN` | `./bin/git-zf` | `build` |
| `LDFLAGS` | `-ldflags "-X github.com/piprim/git-zf/cmd.Version=<VERSION>"`: sets `cmd.Version`, which is `none` otherwise (`cmd/root.go:31-33`) | `build`, `install` |

## The tasks

| Task | What it does | What it needs | What it produces | When and why |
|---|---|---|---|---|
| `all` | Nothing of its own: depends on `build` (`Makefile:7`) | `build` | what `build` produces | The first target of the file, so make's default goal: `make` alone runs it |
| `install` | `CGO_ENABLED=0 go install` with `LDFLAGS` on the root package, then prints `Installed <path>`, the path given by `go list -f '{{.Target}}' .`. It then warns on stderr, without failing: for each of `git-zf` and `git-zf.exe` in `$(git --exec-path)` that is another file, `git runs <file> first; remove it with: sudo rm "<file>"`; when `git-zf` is not on `PATH`, `<dir> is not on PATH`; when another `git-zf` comes first on `PATH`, `<found> comes before <path> on PATH` (`Makefile:11-26`) | `go`, `git`; `LDFLAGS`, `TARGET`; the Go environment that decides Go's bin directory (`GOBIN`, else `GOPATH/bin`) | the `git-zf` binary in Go's bin directory, built without cgo | The comment says why: no root is needed, `go install` puts the binary in Go's bin directory, which git finds on `PATH`, and the checks name an older binary that would run instead (`Makefile:9-10`). `README.md:53` gives it as the way to install from source |
| `uninstall` | `rm -f` of the path `go list -f '{{.Target}}' .` gives (`Makefile:28-29`) | `go` | removes the binary `install` wrote; a copy in `$(git --exec-path)`, which `git zf install` writes (`cmd/install/install.go`), is not touched | No caller in the repository |
| `clean` | `rm -rf ./bin` (`Makefile:31-32`) | `BIN_DIR` | removes what `build` wrote; leaves `website/build` and the generated command pages | No caller in the repository |
| `build` | `CGO_ENABLED=0 go build -o ./bin/git-zf` with `LDFLAGS`, on the package of the current directory, the root one (`Makefile:34-35`) | `go`; `LDFLAGS`, `BIN` | `./bin/git-zf`, built without cgo; `bin` is ignored by git (`.gitignore:1`) | `all` depends on it |
| `test` | `go tool gotestsum --format testdox -- -v ./...`: every test of the module, through gotestsum, which prints each test as a sentence (`Makefile:37-38`) | `go`, at the version `go.mod` asks for, `1.25.0` (`go.mod:3`); gotestsum is a tool of the module (`go.mod:60`, `v1.13.0` at `go.mod:57`), fetched by `go`, not installed by hand | test output only | No caller in the repository |
| `lint` | `golangci-lint run ./...` (`Makefile:40-41`), with the rules of `.golangci.yml`, among them the import rules of `cmd/` (depguard) | `golangci-lint` on `PATH`: neither `go.mod` nor any other file of the repository installs it; `.golangci.yml` is in its version 2 format (`.golangci.yml:2`) | lint output only | No caller in the repository |
| `docs-gen` | `go run ./internal/docgen -out website/docs/reference/commands` (`Makefile:43-44`): removes the `git_zf*.md` of that directory, then writes one Markdown page per visible git-zf command, built with `HOME` pointing at an empty directory and the working directory outside any repository, so that only the built-in configuration shapes the help text (`internal/docgen/main.go:30-66`) | `go` | `website/docs/reference/commands/git_zf*.md`, which are committed; the site's sidebar is generated from the `website/docs` tree (`website/sidebars.ts:6`) | `docs` and `docs-serve` depend on it. The failure messages of `TestGenerate_MatchesCommitted` say to run it when a committed page is missing, differs or is stale (`internal/docgen/main_test.go:168-177`), and the package comment names it (`internal/docgen/main.go:1-3`) |
| `docs-check` | `go test ./internal/docgen/...` (`Makefile:46-47`): `TestGenerate` and `TestGenerate_MatchesCommitted`, the second failing when the committed command pages are not what `docs-gen` would write now (`internal/docgen/main_test.go:144-180`) | `go` | test output only | No caller in the repository. `test` runs the same package among all the others |
| `docs` | after `docs-gen`, in `website/`: `npm ci`, then `npm run build`, which is `docusaurus build` (`Makefile:49-50`, `website/package.json:8`) | `docs-gen`; `node` and `npm` (`website/package.json` asks for node 20 or later); `website/package-lock.json` for `npm ci` | `website/node_modules` and the built site in `website/build`, both ignored by git (`.gitignore:7-8`); the regenerated command pages | No caller in the repository. The `pages` workflow builds the site with the same two npm commands but without `docs-gen`: it publishes the command pages as committed (`pages.yml:31-32`) |
| `docs-serve` | after `docs-gen`, in `website/`: `npm start`, which is `docusaurus start`, the site's development server (`Makefile:52-53`, `website/package.json:7`) | `docs-gen`; `node` and `npm`; `website/node_modules` already installed: it runs no `npm ci` (deduction: from `docs` or an `npm ci` in `website/` run before) | a running server; the regenerated command pages | No caller in the repository |

The site's own npm scripts are another runner (tasks-npm, not written yet).
