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
