# Roadmap

## Question

## Bug

## Enhancement

## New Feature

## Architecture cleanup

## To be discuss

- `branch close` / `branch prune` / `branch prune-tracker` exit 0 on a failed push (`cmd/branch/close.go:71-73`, `cmd/branch/branch.go:517-525`, `cmd/branch/prune_tracker.go:342-347`): print a warning and succeed when pushing branch refs fails, matching every other chain-push site (`issue start`, `track`, `issue close`, `issue new`/`abandon`, `review request`/`approve`/`reject`: the local chain commit succeeded and the next sync sends it). Keep the repo-wide convention, or fail on standalone record-mutating commands?

