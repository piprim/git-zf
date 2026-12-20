# Tasks
<!-- peerdoc:technical -->

git-zf has two task runners. Every task belongs to one of them, and each runner has its own page:

| Runner | Task file | Run from | Tasks | Page |
|---|---|---|---|---|
| make | `Makefile` | the root of the repository | `all`, `install`, `uninstall`, `clean`, `build`, `test`, `lint`, `docs-gen`, `docs-check`, `docs`, `docs-serve` | [Tasks: make](tasks-make.md) |
| npm | `website/package.json` (`scripts`, `website/package.json:5-16`) | `website/`, the Docusaurus site | `docusaurus`, `start`, `build`, `swizzle`, `deploy`, `clear`, `serve`, `write-translations`, `write-heading-ids`, `typecheck` | [Tasks: npm](tasks-npm.md) |

The repository has no other task file: no `justfile`, no `Taskfile`, no mise configuration, no `package.json` at the root. No task belongs to neither runner, so none is on this page alone.

## How the two runners meet

Both have a task named `build`: `make build` builds the `./bin/git-zf` binary, `npm run build` in `website/` builds the site.

Two make tasks call npm in `website/`, each after `docs-gen` has written the command pages of the site (`Makefile:43-53`):

- `make docs` runs `npm ci`, then `npm run build`;
- `make docs-serve` runs `npm start`, the npm script `start`.

## What runs them

No git hook is tracked in the repository, and CI calls one task only:

- the `pages` workflow runs `npm ci` and `npm run build` in `website/`, on a push to `master` that touches `website/**` or the workflow, or by hand, and publishes `website/build` to GitHub Pages (`.github/workflows/pages.yml:3-7`, `.github/workflows/pages.yml:21-35`). It does not go through make, so it does not run `docs-gen`: the command pages are published as committed;
- the `goreleaser` workflow runs GoReleaser directly, `release --clean`, on a pull request or a pushed tag (`.github/workflows/release.yml:3-7`, `.github/workflows/release.yml:24-31`), with no make task;
- the `ai-code-review` workflow runs no task of either runner.

Any other caller of a task (another task, a file that tells a person to run it) is on its runner's page.

## Scripts that are not tasks

The shell scripts under `script/` and `scripts/` are not called by any git hook, CI job or task, so they are not tasks: `scripts/split-check.sh` is a manual check of the split screen (`scripts/split-check.sh:2-5`), `script/test/manual-test-parallel-review.sh` a manual test (`script/test/manual-test-parallel-review.sh:2`), and the two scripts of `script/demo/` are live demo scripts (`script/demo/demo-parallel-review.sh:3`, `script/demo/demo-parallel-review-redmine.sh:3`).
