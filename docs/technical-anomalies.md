# Anomalies found while documenting

Code as of commit 39946fc.

## architecture

- The depguard rule `logger` denies `github.com/uber-go/zap`, which is not the import path of zap (`go.uber.org/zap`): the rule never matches zap — .golangci.yml:121
- The demo scripts' header says to download `demo-magic.sh` into `/usr/local/binz/`, but the script sources `/usr/local/bin/demo-magic.sh` — script/demo/demo-parallel-review.sh:7, script/demo/demo-parallel-review.sh:19, script/demo/demo-parallel-review-redmine.sh:7, script/demo/demo-parallel-review-redmine.sh:19
- The demo scripts' header says to run `docs/demo-parallel-review.sh`, a path that does not exist: the scripts are in `script/demo/` — script/demo/demo-parallel-review.sh:11, script/demo/demo-parallel-review-redmine.sh:11
