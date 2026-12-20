# Open questions
<!-- peerdoc:technical -->

## architecture

- `branch`, `issue` and `review` import nothing from `cmd/`, `tui` or `tty`, but no linter rule or test checks it. Is that a rule to keep, and should it be enforced like the `cmd/` rules?
- Only `cmd` imports the tracker adapters (blank imports in `cmd/root.go`); everything else goes through `tracker.New`. Is that intended as a rule?
- `git` imports no unit of the module but `internal/pkg`, and `config` none but `internal/gitdir`. Are these deliberate constraints?
- `tracker/fake`, `branch/branchtest`, `review/reviewtest` and `internal/gittest` are imported by test files only. Should a check keep them out of production code?
- No workflow under `.github/workflows/` runs `make test` or `make lint`, so `TestImportRules` and the depguard rules hold only when someone runs them by hand. Is that intended?

## configuration-commit-message

- The page deduces that an item named `type` replaces the commit type in the template's data (`commit/form.go:492-501`). Is a `type` item meant to be refused?
- `ai-cmd` is left unchecked at load on purpose (`config/config.go:57-59`); nothing says why `template`, `ref-format` and `close-format` are not checked either. Should a bad template or a format without `%s` be refused when the configuration is loaded?

## configuration-branch

- `branch prune`, `branch prune-tracker`, `D` on a remote-only row of the branch table and the hint of `issue close` detect the base with `DefaultBaseBranch` and ignore `branch.base` (`cmd/branch/branch.go:344-351`, `cmd/branch/prune_tracker.go:270-277`, `cmd/branch/table.go:428-431`, `cmd/issue/close.go:684-692`). With `branch.base = "develop"`, `branch prune` compares against `main`. Is that intended?
- A relative `branch.worktree-dir` is taken from the root of the working tree the start command runs in, so a start typed inside a linked worktree creates the new worktree inside that one (`cmd/issueflow/start.go:423-430`, `git/git.go:62-68`). Should it be the main working tree's root, as `issue close` uses for its merges?
- Once a file sets `branch.use-worktree`, no later file can bring back the question (the key is a `*bool`, `config/config.go:90`). Is a way to reset it to "ask" wanted?
- `L` in `git zf log` and `D` on a local row of the branch table use git's upstream of the branch and not `branch.remote` (`git/linearize.go:63-76`, `cmd/branch/table.go:521-530`). Is that difference intended?

## configuration-issue-tracker

- The token can only be written in plain text in a configuration file; no environment variable or credential helper is read. Is another source wanted?
- `issue-tracker.type` is matched exactly (`GitHub` is unknown) and an unknown type or an `owner/repo` without a `/` loads without error, failing only when a command builds the tracker. Should the loader check them, as it checks `mirror` and the project names?
- The page deduces that changing `type` (`forgejo` to `gitea`) or a project's `name` with the mirror on makes the existing links foreign and imports the tracker's issues again under new IDs (`issue/mirror.go:66-69`, `issue/mirror.go:236-246`). Is that the intended way to rename, or should a migration exist?
- `issue start <id>` and `branch new` stop when the tracker cannot be built, while `issue list`, `issue close` and `branch merge` warn and go on. Is that difference intended?

## configuration-log

- A file that writes its own `[[log.cmds]]` without a command named `graph` and leaves out `default-cmd` fails to load, because `default-cmd = "graph"` of the built-in file is kept (`config/log.go:87-92`, `config/log_test.go:206-215`), and the error stops every git-zf command. Should `default-cmd` fall back to the first command of a user list instead?
- A `[[log.cmds]]` array replaces the six built-in commands wholesale: is a way to add one command to them wanted?
- Nothing checks at load that a `cmd` starts each commit line with its hash (`tui/log.go:28-38`); such a command loads, and the view cannot open its commits. Should the loader or the view warn about it?

## configuration

- Nothing checks `commit-types` at load: an empty name, a name used twice or one holding `@` (the separator of `<id>@<type>@<slug>`) loads. Should the loader refuse them, as it checks `log.cmds` and `issue-tracker.projects`?
- The page deduces that `commit-types = []` in a file fails the load (`config/config.go:177-179`), so the `feat` fallbacks of the forms are never reached from a file. Is an empty list meant to be allowed?
- `issue close` checks signed approvals with its own clone's `review.require-signed` only, not the one the round carries (`cmd/issue/close.go:591`). Is a close on a clone without the setting meant to pass a round that asked for signatures?
- `config.Load`'s log messages are never shown, since the configuration is loaded before `--debug` is parsed (`cmd/root.go:52-58`). Should the files read be visible in debug mode?
- `git zf config show` names only the last file read. Should it list every file that was read?

## tasks-make

- `uninstall`, `clean`, `test`, `lint`, `docs-check`, `docs` and `docs-serve` have no caller in the repository: no other task, git hook or CI job runs them. What is each meant for, and should CI run `test`, `lint` or `docs-check`?
- `docs-check` runs `go test ./internal/docgen/...`, a package `test` already covers. Why a task of its own?
- The page deduces that `docs-serve` needs `website/node_modules` installed by an earlier `docs` or `npm ci`, since it runs no `npm ci` itself. Is that intended?

## tasks-npm

- `docusaurus`, `swizzle`, `deploy`, `clear`, `serve`, `write-translations`, `write-heading-ids` and `typecheck` have no caller in the repository: no make task, git hook or CI job runs them. What is each meant for, and should CI run `typecheck`?
- `website/docusaurus.config.ts` sets no `organizationName`, `projectName` or `deploymentBranch`, and the site is published by the `pages` workflow. Is `deploy` meant to be used, or is it left over from the Docusaurus template?
- The page deduces what each Docusaurus command does, reads and writes from the Docusaurus command line, whose code (`@docusaurus/core`) is not in the repository.

## tasks

- No CI job runs a make task, and the `pages` workflow builds the site without `make docs`, so without `docs-gen`. Is publishing the command pages as committed the intent, with `docs-check` (run by no job) as the guard that they are current?
- `scripts/split-check.sh`, `script/test/manual-test-parallel-review.sh` and the two scripts of `script/demo/` are run by no task. Should any of them be a task?

## bootstrap

- `CLAUDE.md` says Go is managed by mise and that Go commands are run as `mise exec -- go …`, but the repository has no mise file (`mise.toml`, `.mise.toml`, `.tool-versions`) and no task calls mise. Is mise a prerequisite, and should its configuration be committed?
- No file of the repository pins or installs `golangci-lint`; `.golangci.yml` only says it is in the version 2 format. Which version is expected?
- `.golangci.yml` sets `run.go: "1.24"` while `go.mod` asks for Go `1.25.0`. Is the lint meant to target 1.24?
