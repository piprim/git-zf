# Technical documentation
<!-- peerdoc:technical -->

git-zf (`github.com/piprim/git-zf`, `go.mod`) is a git subcommand written in Go 1.25. It builds its command tree on Cobra (`github.com/spf13/cobra`), its forms on huh (`github.com/charmbracelet/huh`) and its full-screen programs on Bubble Tea (`github.com/charmbracelet/bubbletea`), runs the system `git` binary for its git work, reads its configuration in TOML (`github.com/pelletier/go-toml`) and talks to GitHub through `github.com/google/go-github/v73`. The project's documentation site, `website/`, is a Docusaurus 3 project in TypeScript (`website/package.json`).

## Pages

1. [Architecture](architecture.md): the units of the code, the import rules enforced across them, the entry points, one call end to end, and what the project builds on.
2. [Bootstrap](bootstrap.md): from a fresh clone to a binary that builds, runs and passes its tests and its linter.
3. [Configuration](configuration.md): where the configuration comes from, which source overrides which, how secrets are handled, and the keys that have no page of their own (`[[commit-types]]`, `[push]`, `[review]`, `[ui]`, the git settings git-zf reads, `--debug` and `VERSION`).
   - [Configuration: commit message](configuration-commit-message.md): the `[commit-message]` keys.
   - [Configuration: branch](configuration-branch.md): the `[branch]` keys, and the per-branch `branch.<name>.zf-issue` git setting.
   - [Configuration: issue tracker](configuration-issue-tracker.md): the `[issue-tracker]` keys.
   - [Configuration: log](configuration-log.md): the `[log]` keys.
4. [Tasks](tasks.md): the task runners of the project.
   - [Tasks: make](tasks-make.md): the targets of the `Makefile`.
   - [Tasks: npm](tasks-npm.md): the package scripts of `website/`.

*Generated with [peerdoc](https://github.com/piprim/peerdoc). Each sheet is checked against the code by an independent reader; a sheet that was not approved says so at its top.*
