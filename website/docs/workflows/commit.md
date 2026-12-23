---
sidebar_position: 2
title: Commit
---

After this page you know what the commit form pre-fills on an issue branch,
how to refer several commits of a plain branch to one issue, and what the
push proposal offers.

```
$ git zf commit
```

Opens a commitizen-style form: type, scope, subject, body, footer. Then an
options page: stage all, amend, sign-off, hooks, push. Every option has a
flag; if any of those is passed the options page is skipped and the flags
are used directly (`--issue` is not one of them). `Esc` or `Ctrl+C` leaves
the form without committing.

| Flag | Does |
|---|---|
| `-a`, `--all` | stage all tracked modified and deleted files first |
| `-u`, `--include-untracked` | stage untracked files too |
| `--amend` | replace the tip of the current branch |
| `-s`, `--signoff` | add a `Signed-off-by` trailer |
| `-n`, `--no-verify` | bypass the pre-commit and commit-msg hooks |
| `--push` / `--no-push` | push afterwards, or not, without asking |
| `-y`, `--yes` | skip the options page and assume defaults |
| `--issue <id>` | refer this commit and the next ones on the branch to an issue; the options page still opens |

The fields of the form and the message template are configured under
`[commit-message]`; the types under `[[commit-types]]`. See
[configuration](../reference/configuration.md#commit-message).

## Pre-fill on an issue branch

On an issue branch such as `ABC-42@feat@add-oauth`, the form is pre-filled
from the branch name. The pre-fill is a hint; every field stays editable.

| Field | Filled with |
|---|---|
| `type` | the branch type |
| `scope` | the issue ID, when the field exists |
| `footer` | `ref-format` applied to the issue ID (`Refs #ABC-42`), when the field exists; `issue close` uses `close-format` instead |
| `subject` | `(ABC-42)`, only when neither `scope` nor `footer` exist |

## An issue on a plain branch

On `master`, or any branch that is not an issue's branch, `--issue` sets the
issue once:

```
$ git zf commit --issue 12     # this commit and the next ones: Refs #12
$ git zf commit                # still Refs #12
$ git zf commit --issue ""     # forget it
```

The form is pre-filled with the issue ID as the `scope`, `ref-format` in the
`footer` (`Refs #12`) and, for an issue of the repository, its title in the
`body`. The `type` is not pre-filled. `#12` is read as `12`. To close the
issue from a commit, type `Closes #12` in the footer yourself.

The issue is kept only when the form is submitted: leaving it with `Esc`
changes nothing. It is local to your clone, it follows the branch when it is
renamed and goes when it is deleted. To forget it without committing:

```
$ git config --local --unset-all branch.<name>.zf-issue
```

`--issue` is refused on a detached HEAD and on a branch that already belongs
to an issue.

## Write the message with AI

With a command set in `ai-cmd` under `[commit-message]`, the form shows one
more hint line, `ctrl+g  write with AI`. The key works on both pages:

1. git-zf computes the diff the commit would record, following the options
   as they stand in the form (`--all`, `--amend`, `--include-untracked`);
2. it gives the command an instruction, the fields of your form and that
   diff, and waits for it;
3. the form opens again on its first page, filled with the answer.

The form is filled, never submitted: you read, correct and submit as usual.
What the form already holds is kept wherever the answer has nothing usable
for a field, the `Refs #12` footer of an issue branch included, and the
command is told to keep it when it adds to a field. The options you had set
on the second page are kept too.

`ctrl+c` during the wait gives the form back with what you had typed. So
does any failure (a command that fails or takes more than 120 seconds, an
answer that is not the JSON object expected, nothing to describe), with one
line saying why:

```
warning: ai: my-agent: exit status 1: not logged in
```

Without `ai-cmd` there is no hint line and `ctrl+g` does nothing. git-zf
ships no command: the diff is sent wherever the one you configure sends it.
See [`ai-cmd`](../reference/configuration.md#ai-cmd) for what the command
gets and what it must print.

## After the commit

A push is proposed. `--push` and `--no-push` answer it from the command
line, and `propose = false` under `[push]` turns the proposal off
everywhere: a command then pushes only with `--push`.

After a push of a feature branch, when the tracker is GitHub or Forgejo,
one more question offers to open a pull request. See
[pull requests](pull-requests.md).

### A version tag

When the branch pushed is the base branch and its history holds a version
tag, one more question comes after "Push":

```
Tag this commit? (last version: v0.21.4)
> No tag
  v0.21.5   patch
  v0.22.0   minor
  v1.0.0    major
  Other…    type a name
```

Enter on the default pushes without a tag. A picked tag is a lightweight one
on the tip of the branch, and goes with the branch in one push: both reach
the remote or neither does, and a tag whose push failed is deleted here too.
Ctrl+C pushes nothing.

The last version is the highest `1.2.3` or `v1.2.3` in the history of the
branch, and the proposals keep the `v` or its absence. Pre-releases and
misspelled tags such as `v.0.21.5` or `v14.0` are ignored. A version whose tag
exists already is not proposed.

"Other…" asks for a name, and an empty one goes back to the list. Refused
are a name git does not accept, the name of an existing tag or branch, and a
misspelled version: `v1.2.3-rc.1` and `beta` pass, `v1.2` does not.

Nothing is asked in a repository without a version tag (make the first one by
hand), when the commit has a version tag already, or with `--push`, which
tags nothing.

A tag that only the remote has is not seen here, and makes the push fail:
`git fetch <remote> --tags` brings it, then push again.

## Commands used

- [`git zf commit`](../reference/commands/git_zf_commit.md)
