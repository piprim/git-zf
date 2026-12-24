# `git zf push`: the push proposal as a command

## Intent

The version tag question, the push preview and the pull request offer come
only at the end of `git zf commit`, `issue close` and `branch merge`. A commit
made with plain `git commit` never meets them: the user then pushes with `git
push` and looks up by hand which version comes next.

`git zf push` runs that same proposal on the current branch, on its own.

## Goals

- `git zf push` shows what a push of the current branch would send, asks to
  confirm, then pushes.
- On the base branch it offers the next versions, exactly as `commit` does:
  the picked tag goes with the branch, or neither goes.
- A base branch already pushed (a plain `git push` came first) still gets the
  tag question, and the tag is pushed alone.
- On another branch it gives what `commit`'s push gives there: the
  merge-into-parent line for an issue branch, then the pull request offer
  once the branch is pushed.
- The command is on the home screen, with the key `p`.

## Non-goals

- No branch argument: it pushes the current branch, and an argument is
  refused (`cobra.NoArgs`), never ignored.
- No `git zf tag` command, no new configuration key.
- No change to the tag rules (`git/version_tag.go`): still no question in a
  repository without a version tag, nor on a tip that has one.
- No force push.
- No pull request offer for a feature branch that is already pushed: the
  command says it is up to date, and `git zf branch pr` opens the pull
  request.
- No fork check before the tag question: as in `commit`, the tag goes to the
  clone's remote. (`issue close` and `branch merge` check a fork only after a
  merge by the forge.)
- `resolveCommitMergeParent` keeps reading a git-zf branch name alone: a
  plain-named branch tracked for an issue gets no merge-into-parent line, as
  in `commit` today.

## Anti-goals

- The command never ends without a word. `pushflow.Propose` is silent when
  there is no remote, when the dry run fails, when the branch is up to date
  and when the dry run cannot be read: right after another action, wrong for
  a command whose only job is the push.
- No failure is given a cause git did not give. A dry run fails for an
  unreachable remote, but also for a refused login, a hook or a ctrl+c: the
  error carries git's words and is never renamed "the remote did not answer".
- No second copy of `commit`'s push step: both commands call the same
  function.

## Approaches

1. **`git zf push`** (picked). Reuses `pushflow.Propose`, the tag forms and
   the "tag alone" path; one place still decides a tag.
2. `git zf tag`: only the version question. A command named `tag` that
   sometimes pushes the branch, and a second entry point for the question.
   The spec of the tag question already ruled it out.
3. Print the next versions (`version --next`): the `git tag` and `git push`
   stay by hand, which is what the user wants gone.

The user picked 1, with the pull request offer included.

## Design

### The shared step

`Commit.proposeCommitPush`, `resolveCommitMergeParent`, `pullRequestOffer` and
`forgeOf` (`cmd/commit`) build the options of the proposal. A command package
cannot import another one, so they move to `cmd/issueflow` (it already holds
`OpenPullRequest` and `PullRequestDraftFor`) as one function that both
commands call. It takes the client, the configuration and one options struct
(revive limits a function to 5 arguments):

- the branch, read by the caller with `HeadBranch`;
- skip, auto-confirm, non-interactive;
- `alone` for the tag offer (commit: false; push: true);
- explicit (push: true), passed on as `pushflow.Opts.Explicit`;
- the three questions: the push confirm, the tag forms and the pull request
  form. The last one is hardcoded to `HuhPullRequestConfirm()` today, which
  keeps a test from scripting the offer.

`commit` keeps reading its branch and returning nil for a detached HEAD: it
behaves as before. The tests of the moved functions move with them.

### `pushflow.Opts.Explicit`

One new field. The wording stays inside `Propose`, where the dry run is read.
With it set:

| Case | `Propose` |
|------|-----------|
| `Remote()` fails (several remotes, none chosen) | that error as it is: it names `branch.remote` |
| no remote | error: no remote to push to |
| the dry run fails | error holding git's words; when the context is done, `PushDryRun` wraps `ctx.Err()` (a git killed mid-flight is an `*exec.ExitError`, not `context.Canceled`), as `git/version_tag.go` does for `LsRemoteBranches` |
| the dry run cannot be read | error |
| up to date | prints `"<branch>" is up to date with <remote>.` first, then the tag question if there is one to ask |
| non-interactive without auto-confirm | error: nothing is pushed without a confirm |
| would be rejected | unchanged: the preview line, the confirm, no tag question; once confirmed, or under `--yes`, the push fails with git's words |
| confirm declined | unchanged: nothing more, the user said no |

The line of an up-to-date branch comes before the tag question, not after:
the list then opens with its reason on screen, and nothing is printed after a
"No tag" or an abort.

Without the field `Propose` does what it does today, case for case.

### The command

A new command package `cmd/push`, registered by the root. It does its checks
in this order, and nothing is asked of the remote before the last one passes:

1. An argument is refused (`Args: cobra.NoArgs`).
2. Without a terminal on stdin and without `--yes`: an error that names
   `--yes`. The terminal test is a field of the command's struct, as
   `homeDeps.isTTY` is, so that a test with scripted forms runs.
3. `HeadBranch` gives no branch: error, detached HEAD.
4. The branch has no commit (`refs/heads/<branch>` does not resolve): error,
   `branch "<name>" has no commit to push`. `HeadBranch` names an unborn
   branch, and the dry run would fail on it with a refspec message.

Then the shared step, with skip false: `[push] propose = false` does not turn
the command off, the setting is about the question after another action.

`-y` / `--yes` passes both `AutoConfirm` and `NonInteractive`: no confirm, no
tag question, no pull request offer. (In `Propose` the first one skips the
tag, the second one the pull request; `commit --push` sets the first alone.)
On an up-to-date branch `--yes` prints the line and ends with success.

### Esc

`NewHuhConfirm` and `NewHuhTagForms` are built with `tui.NewForm`: ctrl+c
aborts, Esc does nothing. That stays so in `commit`, `issue close` and
`branch merge`, where the action is done already. In `git zf push` nothing is
done yet, and every other command of the home screen leaves on Esc: its three
forms are built with `tui.Form`, so Esc on the confirm or the tag question
leaves the command and nothing is pushed, no tag is created. The pull request
is asked once the branch is pushed: Esc there opens none, the push stays. `cmdutil.RunSub` already takes that abort back to
the home screen without a word. In the typed-name form an empty name still
goes back to the list; Esc there leaves the command.

`pushflow` gets the Esc-leaving variants of its two constructors (a
parameter or a second pair: the builder's call).

### Home screen

- `rootMenu` becomes `commit, push, issue, branch, review, log`, and
  `homeKeys` gets `"push": "p"`.
- The entry's hint is the number of commits to push when the branch is ahead
  of its upstream (`bs.HasAB && bs.Ahead > 0`, read by `gatherHome` already),
  nothing otherwise.
- `rootCmd.Long` lists the key, the `binaryName` pattern of
  `cmd/root_test.go` gets `push`, and the command has a `Long` written with
  `git zf`.

### Tests

`cmd/pushflow`, explicit mode, one case per row of the table, and:

- `Remote()` failing: the original error, not "no remote";
- up to date with `Alone`: a tag picked (pushed alone), "No tag" (the line,
  nothing pushed), an aborted form (the abort is returned, the line was
  printed before it and nothing after);
- the dry run cancelled through its context, before it starts and while git runs (`git.PushDryRun`): `errors.Is(err, context.Canceled)` holds in both;
- every case again without `Explicit`: as today.

`cmd/issueflow`: the moved tests, and the shared function for a base branch,
an issue branch (the merge-into-parent line) and a plain branch.

`cmd/push`, end to end on a real repository with a bare origin, scripted
forms and the fake tracker as forge:

- a feature branch, the pull request offer accepted, then declined;
- the base branch with a tag; the base branch already pushed (tag alone);
- up to date; a remote that is gone (git's words, nothing pushed);
- an unborn branch; a detached HEAD;
- `[push] propose = false`: the command still proposes and pushes;
- through the real command: an argument refused; no terminal without `--yes`
  (the error names `--yes`); `--yes` on a feature branch with a forge (pushed,
  no confirm, no tag form, no pull request form); `--yes` on an up-to-date
  base branch (the line, success, no form).

`cmd`: `TestGetRootCmd_menu` and `TestGetRootCmd_help` for the position, the
key and the `Long`; `gatherHome` for the hint. `TestImportRules` stays green;
`.golangci.yml` needs no new flow package.

`CLAUDE.md` gets a "Testing `git zf push`" section, and the website's command
reference the new command.

## Claude's calls, to check

- The confirm stays even though the command was typed: the preview is shown
  first, and `--yes` skips it.
- `--yes` asks no tag question: a tag is never picked without a person.
- No terminal without `--yes` is an error rather than a silent no-op.
- The key `p`, right after `commit` in the menu, with the commits to push as
  its hint.
- Esc leaves `git zf push` from any of its forms (after the push, on the pull
  request question, it only declines); the three other commands keep "Esc
  does nothing" on theirs.
- A failed dry run is reported with git's words and no sentinel of its own:
  the two `ErrRemoteUnreachable` of `cmd/issue` and `cmd/branch` follow a
  fetch, and here git does not say which failure it was.
