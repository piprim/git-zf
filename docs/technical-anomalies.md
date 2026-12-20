# Anomalies found while documenting

Code as of commit 39946fc.

## architecture

- The depguard rule `logger` denies `github.com/uber-go/zap`, which is not the import path of zap (`go.uber.org/zap`): the rule never matches zap — .golangci.yml:121
- The demo scripts' header says to download `demo-magic.sh` into `/usr/local/binz/`, but the script sources `/usr/local/bin/demo-magic.sh` — script/demo/demo-parallel-review.sh:7, script/demo/demo-parallel-review.sh:19, script/demo/demo-parallel-review-redmine.sh:7, script/demo/demo-parallel-review-redmine.sh:19
- The demo scripts' header says to run `docs/demo-parallel-review.sh`, a path that does not exist: the scripts are in `script/demo/` — script/demo/demo-parallel-review.sh:11, script/demo/demo-parallel-review-redmine.sh:11

## configuration-commit-message

- `commit-message.ref-format` and `close-format` are passed to `fmt.Sprintf` unchecked: a value without `%s` puts Go's `%!(EXTRA string=<id>)` marker into the commit message, with no warning — commit/form.go:343
- `commit-message.template` is checked neither at load nor before the form opens: on submit, a template that does not parse or execute ends the command after the user filled the form, and the answers are not saved to the history (the save comes after) — commit/form.go:262-268
- The comment of `parseAIOutput` says an item named `is_error` cannot be filled, but `aiEnvelopeError` reads `is_error` as a boolean only, and an item's value is a string — commit/ai.go:448-449, commit/ai.go:481

## configuration-issue-tracker

- `branch new` never uses the tracker, yet it builds it through `BuildStartDeps` and stops with `build start deps: init tracker "<type>": <error>` when the tracker cannot be built (an empty token, a missing URL) — cmd/branch/branch.go:249-253, cmd/issueflow/start.go:60-64
- `git zf config show` masks the token but prints `issue-tracker.url` as it is, so the HTTP Basic gate credentials of a Forgejo URL (`https://user:pass@host`) are shown in clear — cmd/config/show.go:43-47, tracker/forgejo/forgejo.go:118-119
- `branch prune-tracker` does not test for an empty `issue-tracker.type` (its entry in the branch table does): without a tracker it fails with `build tracker: unknown tracker type "": adapter not registered` instead of saying that no tracker is configured — cmd/branch/prune_tracker.go:240-243, cmd/branch/actions.go:57-58
