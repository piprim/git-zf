# Offer a version tag when the base branch is pushed

## Intent

Release tags are typed by hand after a push of `master`, and typos get in: the
repository holds `v.0.21.5` and `v14.0`. When git-zf is about to push the base
branch, it offers the next versions, computed from the last version tag, and
pushes the picked tag with the branch.

(The reason is Claude's reading; the behaviour is what was asked.)

## Goals

- The question comes in `git zf commit`, `git zf issue close` and `git zf
  branch merge`, when the branch concerned is the base branch (`branch.base`,
  or the one detected).
- The list holds the next versions and an entry to type another name.
- Enter on the default pushes without a tag, as today.

## Non-goals

- No `git zf tag` command, no new configuration key: `[push] propose = false`
  and `--no-push` turn this question off with the push one.
- No annotated or signed tag, no release notes.
- No question in a repository without a version tag: the first one is made by
  hand.
- Nothing for the pushes of `review` and `branch pr`: they push a feature
  branch.

## Anti-goals

- A tag left behind, locally or on the remote, by a push that failed.
- A tag nobody picked: `--push` and `--yes` never ask and never tag.

## Approaches

- **A. A question inside the push step, tag and branch in one push (picked).**
  The three commands already share that step. Cost: one more Enter at each push
  of the base branch.
- **B. Push the branch, then offer and push the tag.** Simpler to add, but a
  failure in between leaves the branch out without its tag.
- **C. A separate `git zf tag` command.** No extra question, but one more thing
  to remember, which is how tags are made today.

## Design

After "Push" is answered:

```
Push "master" to origin?  Push

Tag this commit? (last version: v0.21.4)
> No tag
  v0.21.5   patch
  v0.22.0   minor
  v1.0.0    major
  Other…    type a name

Tag name (empty: back to the list)
> v0.22.0-rc.1
```

- **Base branch:** what `DefaultBaseBranch` answers (it holds `branch.base`).
  When it cannot tell, no question: the push goes on as today.
- **Last version:** the highest well-formed version among the tags in the
  history of the branch, annotated or not. Well-formed is `1.2.3` with an
  optional lowercase `v`, no leading zero, each number fitting 64 bits; the
  proposals keep the `v` or its absence. `v.0.21.5`, `v14.0` and pre-releases
  are ignored here. Versions are compared as numbers in Go, never by date (a
  merged backport `v0.19.1` must not hide `v0.20.0`) nor with git's
  `v:refname` (it depends on `versionsort.*`). Known limit: a well-formed
  accident such as `v14.0.0` wins until it is deleted.
- **Proposals:** patch, minor, major. One whose tag exists already, on any
  commit, is left out, and so is one whose number would overflow 64 bits. With
  the three taken, the list is "No tag" and
  "Other…".
- **Other…:** asks the name in a second form. Surrounding spaces are dropped,
  and an empty name returns to the list. The field stays open with the reason
  when the name:
  - is refused by `git check-ref-format refs/tags/<name>`, starts with `-`, or is `HEAD`;
  - is the name of an existing tag, or of a branch, local or on the remote
    (`git push master` would become ambiguous);
  - is a path under an existing tag or above one (`release/1` with a tag
    `release`): git cannot store both;
  - looks like a version, `^[vV]\.?[0-9]` or `^[0-9]+\.`, and is not one: a
    well-formed version as above, plus an optional pre-release and build
    suffix as SemVer 2.0 writes them. `v0.22.0-rc.1`, `beta` and `2026-12-23`
    pass; `v.0.21.5`, `V0.21.5`, `v14.0`, `v1.2.3.4`, `v01.2.3`, `v1.2.3-` and
    `2026.12` do not.
- **Keys:** as in the push question, Ctrl+C leaves and pushes nothing, in both
  forms, and Esc does nothing.
- **No question** when the commit to push already has a well-formed version
  tag, or when the preview says the remote will reject the push.
- **Tag:** lightweight, like the existing ones, even when `tag.gpgSign` is set
  (`--no-sign`: git would otherwise open an editor for a message).
- **Push:** the tag is created on the tip of the branch, then branch and tag go
  in one `git push --atomic --no-follow-tags`, with full ref names, never
  forced. `--no-follow-tags`: with `push.followTags`, other annotated tags
  would go too. A remote without atomic pushes refuses, with git's own error:
  there is no fallback, which would allow one to go without the other.
- **A tag named as the base branch** changes nothing: the commands use the bare
  name of the branch, and the preview and the push without a tag give full ref
  names too (git refuses `master:master` as ambiguous).
- **Failed push:** the tag just created is deleted, with
  `context.WithoutCancel` so that a Ctrl+C during the push does not leave it
  there; a deletion that fails is a warning naming the tag. The error is the
  push's. git writes its reason straight to the terminal, so git-zf does not
  know it and the hint is conditional: ``hint: if the tag is already on
  <remote>, run `git fetch <remote> --tags` ``.
- **Messages:** `Pushed "master" and tag v0.21.5 to origin.`; for a tag alone,
  `Pushed tag v0.21.5 to origin.`
- **Merge through a pull request:** the forge merges and `master` has nothing
  left to push, so there is no push question. The tag question is then asked
  alone and only the tag is pushed (one ref, no `--atomic`), under these
  conditions:
  - the caller allows it: the merge went through the forge, and not from a
    fork, whose tag would not reach the upstream (a fork that missed the
    merge is offered the push of its base, without a tag);
  - the push preview reads "up to date" from the remote. It cannot when the
    local base was not fast-forwarded: it is then behind or diverged;
  - none of `--push`, `--no-push`, `propose = false` or a non-interactive run.

  Today an unreadable preview gives the same value as "up to date"
  (`PushUpToDate` is the zero of `git.PushKind`): a `PushUnknown` zero is added
  in front.
- **Merge or close into another branch** (a parent issue's branch): no question.

## Wiring

- The question is an optional offer on `pushflow.Opts`, as `PullRequestOffer`
  is: `Pusher` does not grow, `review` and `branch pr` set nothing, and a test
  that wires no tag question opens no form.
- Every production place that sets the push confirm for these commands sets
  the tag question too, so a table behaves as its command does: `closeRunE`,
  `CloseIssue` (branch table), `issue list` (`cmd/issue/list.go`) and
  `mergeDepsFor` (command and table).
- `git zf commit` builds its confirm in place: `Commit` gets fields for the two
  prompts, beside `fillForm`.

## Left to the builder

- Names. Reading the tags: `git for-each-ref refs/tags` with `--merged`, with
  `--points-at` (both follow annotated tags) and with neither. Both flags get
  `refs/heads/<branch>`: a tag may already have the branch's name.

## Tests

- Pure: last version, proposals (three taken included), and each name quoted
  above, plus `v99999999999999999999999.0.0`, `HEAD`, `foo` against `foo/bar`
  both ways, a leading `-`, surrounding spaces.
- `git`, on real repositories: stray tags around the last version; an annotated
  version tag on the tip; a merged backport; atomic push refused by a tag that
  exists on the remote (branch not moved, local tag gone); the same with a
  cancelled context; a failed push of a tag alone; `tag.gpgSign`;
  `push.followTags` with an unrelated annotated tag; an unreadable preview is
  `PushUnknown`; the preview and the push of a branch that has a tag's name; no
  remote (no tag left behind).
- `cmd/pushflow`: every "no question" case above, each condition of the
  tag-only path, no tag picked, tag picked, declined push, Ctrl+C on the tag
  question (nothing pushed, no tag), empty name back to the list.
- One command-level test each for `commit`, `issue close` and `branch merge`,
  and one for a merge through a pull request. For the three commands, the same
  with a tag named as the base branch.

## Documentation

`website/docs/workflows/commit.md`, `close-an-issue.md`, `pull-requests.md`
(tag alone, forks), the `Long` text of the three commands with their generated
reference pages, `CLAUDE.md`, and the `[push]` section
of `reference/configuration.md`.
