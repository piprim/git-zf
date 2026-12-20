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
