# Roadmap

## Question

## Bug

## Enhancement

## New Feature

## Architecture cleanup

## To be discuss

- `branch prune-tracker` stops on the first failed `force-delete` (`cmd/branch/prune_tracker.go:161-164,340-353`): aborts immediately and leaves later candidates untouched (while still pushing records and closing reviews for earlier candidates), unlike a refused `safe-delete` which warns and continues. Align with `safe-delete`, or keep aborting?
- `issue close` with the mirror on when a branch chain carries both `TrackerType` and a repo-born `IssueID` (`cmd/issue/close.go:763,773-814`, `cmd/issue/record.go:247-262`): normal `issue start` leaves `TrackerType` empty for repo-born issues (`cmd/issueflow/start.go:199-206,276-282`), so this only triggers on a chain carrying both. In that case the local repo issue closes *after* the tracker status picker (unlike non-mirror, where Ctrl-C leaves it closed), while `closeRepoIssue(..., mirror)` also calls `ReconcileIssues` (which would close the tracker issue prematurely if moved before the picker): separate local record closure from tracker reconcile, or skip the picker for repo-born issues?
- `branch close` / `branch prune` / `branch prune-tracker` exit 0 on a failed push (`cmd/branch/close.go:71-73`, `cmd/branch/branch.go:517-525`, `cmd/branch/prune_tracker.go:342-347`): print a warning and succeed when pushing branch refs fails, matching every other chain-push site (`issue start`, `track`, `issue close`, `issue new`/`abandon`, `review request`/`approve`/`reject`: the local chain commit succeeded and the next sync sends it). Keep the repo-wide convention, or fail on standalone record-mutating commands?

