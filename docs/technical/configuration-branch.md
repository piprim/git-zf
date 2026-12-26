# Configuration: branch
<!-- peerdoc:technical -->

The `[branch]` section of `.git-zf.toml` says which remote git-zf talks to, which branch new work starts from and is merged back into, and whether a started issue gets a linked worktree. The structure is `config.BranchConfig` (`config/config.go:84-92`); the built-in file sets `base` and `remote` only, both empty (`config/default.toml:72-74`). A fifth key, `branch.<name>.zf-issue`, lives in git's own configuration of the clone, not in `.git-zf.toml`. Where the files are and which one wins is the topic of the configuration overview; the packages named here are described in [Architecture](architecture.md).

The four keys of `[branch]` have one form each: a TOML key in a configuration file. None has an environment variable or a flag of its own, and none is required. Nothing in this section is checked when the configuration is loaded (`config.Load`, `config/config.go:221-258`, normalizes `issue-tracker`, `log` and `ui` only): a remote or a branch that does not exist is found out by the git command that uses it.

## How a file overrides this section

`config.Load` decodes the built-in file, then each configuration file in order, into the same structure (`config/config.go:216-243`): a key a file sets replaces the earlier value, one it leaves out keeps it (`config/config_test.go:154-160`, `config/config_test.go:185-186`). `use-worktree` is a pointer (`*bool`): left out of every file it stays unset, which means "ask" (`config/config_test.go:63-64`). Once a file sets it to `true` or `false`, a later file can change the value but cannot bring back "ask".

## The keys

| Key | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `branch.remote` | string, a git remote name | empty: detected (`config/default.toml:74`) | `cmd/cmdutil/git.go:25-27` | The remote git-zf fetches from and pushes to (the branches, the `refs/zf/*` chains, the pull requests, `git ls-remote`), with the exceptions listed below: `cmdutil.NewClient` pins it on the `git.Client` with `SetRemote` (`git/git.go:105-114`), and `Client.Remote` returns it without asking git (`git/git.go:130-133`). See below for the detection when it is empty |
| `branch.base` | string, a branch name | empty: detected (`config/default.toml:73`) | see "Where `branch.base` is read" | The branch new branches are cut from and the usual merge target. Empty: `Client.DefaultBaseBranch` (`git/git.go:485-519`) |
| `branch.use-worktree` | boolean, or unset | unset: ask (not in `config/default.toml`) | `cmd/issueflow/start.go:311-322` | Whether starting an issue creates a linked worktree (`true`) or a plain branch checked out in place (`false`). Unset: the form asks "Create a git worktree instead of a plain branch?", preset to no (`tui/issue.go:73-81`, `cmd/issueflow/start_prompter.go:134-141`) |
| `branch.worktree-dir` | string, a directory | empty: `.worktrees` (not in `config/default.toml`; `cmd/issueflow/start.go:572`) | `cmd/issueflow/start.go:430`, `worktreePath` (`cmd/issueflow/start.go:578-599`) | Where a worktree is created when `use-worktree` (or the answer to the form) is yes. See "Where a worktree goes" |

`git zf config init` writes the built-in file to the home path as it is (`cmd/config/init.go:136-137`): `use-worktree` and `worktree-dir` are not in it.

### The remote, when `branch.remote` is empty

`Client.Remote` lists the remotes once and keeps the answer (`git/git.go:122-163`):

- one remote: that one;
- none: no remote, and the callers work locally;
- several, one named `origin`: `origin`;
- several, none named `origin`: the error `multiple remotes found (<names>); set branch.remote in .git-zf.toml`.

A value in `branch.remote` skips this, and is not checked against `git remote`. The client opened on the main working tree (`Client.MainTree`, `git/worktree.go:283-288`) and the client of a source held by a linked worktree in the merge engine (`cmd/mergeflow/mergeflow.go:82-87`) get the same remote. The remote also feeds the detection of the base (below) and the name of the repository used in a worktree's path (`Client.RepoName`, `git/git.go:555-575`: the last segment of the remote's URL, else the name of the working tree's directory). `git zf init` does not read it: it adds its fetch refspecs to every remote (`cmd/init/init.go:133-139`).

Where git's own upstream of a branch (`branch.<name>.remote` and `.merge` in git's configuration) is used instead, `branch.remote` is not read:

- `L` in `git zf log` fetches from and pushes to the branch's upstream remote (`%(upstream:remotename)`, `git/linearize.go:63-76`, `git/linearize.go:134-138`);
- `D` on a local row of the branch table tells whether the branch is merged against its upstream, else `HEAD`, as `git branch -d` does (`mergedForDelete`, `cmd/branch/table.go:483-492`).

After a forge merge from a fork, the base is fetched from the URL of the tracker's project, derived from the remote's URL, not from a remote name (`issueflow.ForkUpstream`, `cmd/issueflow/pullrequest.go:155-163`).

### The base, when `branch.base` is empty

`Client.DefaultBaseBranch` (`git/git.go:485-519`) takes, in order: the branch `refs/remotes/<remote>/HEAD` points to, when there is a remote; else a local `main`; else a local `master`; else the error `could not detect default base branch`.

### Where `branch.base` is read

`cmdutil.NewClient` pins `branch.base` on the `git.Client` with `SetBaseBranch` (`cmd/cmdutil/git.go:28`, `git/git.go:116-120`), and `Client.DefaultBaseBranch` returns it before it detects anything; the client `Client.MainTree` opens gets it too. Each reader below therefore takes `branch.base` when it is set and the detected base otherwise:

| Command | What the base is used for | Where |
|---|---|---|
| `branch new`, `issue start <id>`, `s` and `n` in `issue list`, `issue new` with a start | The branch the new branch or worktree is cut from. With more than one branch in the clone (local and remote-tracking), it is the preselected entry of a picker, and the branch picked wins; with one, it is used as it is. With `--parent`, the parent issue's branch in progress is the base and `branch.base` is not read | `cmd/issueflow/start.go:134-147`, `cmd/issueflow/start.go:508-516`, `cmd/issueflow/start.go:535-565` |
| `issue close` | The preselected merge target, replaced by the parent issue's branch when the issue has a parent (`issueflow.ResolveParentBranch`). `--base` wins over both. A branch with an open pull request is merged against the pull request's base, with no picker, and a `--base` that differs from it is refused (`pull request #<n> targets "<base>", not "<branch>"`) | `cmd/issue/close.go:294-326`, `cmd/issueflow/parent.go:23-58`, `cmd/issue/close.go:423-444` |
| `issue close` | The branch checked out before a just-created local copy of the source is deleted, when the merge does not commit and that copy is the current branch. `branch merge` does not read the base there: it checks out the merge target (`rollbackMaterialized`, `cmd/branch/merge.go:414-419`) | `cmd/issue/close.go:265`, `git/git.go:712-728` |
| `commit` | On a git-zf issue branch, the branch the push proposal previews a merge into (redirected to the parent's branch as for `issue close`); and no pull request is offered after a push of the base itself | `cmd/commit/commit.go:267`, `cmd/commit/commit.go:286-303`, `cmd/commit/pullrequest.go:43-49` |
| `branch pr`, the pull request offered by `commit` | The base of the pull request draft, replaced by the parent's branch when the branch's record has one. `branch pr` refuses to open one for the draft's base itself | `cmd/issueflow/pullrequest.go:76-100`, `cmd/branch/pr.go:109-112` |
| `t` in the branch table, `review track` (also under `issue` and `branch`) | A free-named branch that is the base is refused: `branch "<name>" is the base branch: it is not tracked` | `cmd/issueflow/track.go:209-215` |
| `branch merge` when the current branch is the one merged, `m` on the current row of the branch table | Where the cursor of the target picker starts (`Client.ClosestBranch`): the base wins a tie between two equally close branches, and is the choice when no branch is closer. The list itself is newest commit first; a base that is not a local branch is ignored | `git/branch_order.go:64-111`, `cmd/branch/merge.go:248-275` (`targetFor`) |
| `branch prune` | The base its merge detection compares against. `--base` wins | `cmd/branch/branch.go:345-352` |
| `branch prune-tracker` | The branch it leaves out of its candidates. `--base` wins | `cmd/branch/prune_tracker.go:71-74`, `cmd/branch/prune_tracker.go:271-278` |
| `D` on a remote-only row of the branch table | Tells whether the remote branch was merged | `cmd/branch/table.go:390-393` |
| `issue close` with nothing to close, on a branch that is not an issue branch | The hint to `branch merge` is printed when the base does not hold the branch | `cmd/issue/close.go:684-692` |

### Where a worktree goes

`worktreePath` (`cmd/issueflow/start.go:574-599`, `cmd/issueflow/worktree_test.go:12-61`):

- empty: `.worktrees`;
- a leading `~` alone or `~/` is replaced by the home directory (`~user` is not expanded);
- a relative directory is taken from the root of the working tree the command runs in: `git rev-parse --show-toplevel` of the current directory (`git/git.go:63-69`), the start commands opening their client with `cmdutil.NewClientForCmd` (`cmd/branch/branch.go:245`, `cmd/issue/start.go:49`, `cmd/issue/list.go:108`, `cmd/issue/new.go:52`). Typed inside a linked worktree, that is the linked worktree's root;
- inside that root, the worktree is `<dir>/<branch>`; outside it, `<dir>/<repo>--<branch>`, `<repo>` being `Client.RepoName`, so that the worktrees of several repositories can share one directory.

`Client.CreateWorktree` then runs `git worktree add -b <branch> <path> <base>`, and, for a path inside the working tree, adds the first directory of the path as `/<dir>/` to `info/exclude` of the common git directory, once (`git/worktree.go:20-31`, `git/worktree.go:87-100`).

## `branch.<name>.zf-issue`

| | |
|---|---|
| Form | a key of git's configuration, in the clone's own file (`.git/config`): `git config --local` on every read and write (`git/branch_issue.go:46-87`). A value in the global or system configuration is never read |
| Type | string, an issue ID |
| Default | none |
| Required | no; no environment variable or `.git-zf.toml` form |
| Set by | `git zf commit --issue <id>` on the current branch; `--issue ""` removes it (`cmd/commit/commit.go:78-79`, `cmd/commit/commit.go:241-252`) |
| Read at | `stickyHint` (`cmd/commit/commit.go:380-391`), from `issueHintFromClient` (`cmd/commit/commit.go:319-349`) |
| What it changes | The issue that `git zf commit` refers its commits to on a plain branch: the reference of `commit-message.ref-format`, and the title of the issue when it is a repository issue (see [Configuration: commit message](configuration-commit-message.md)) |

How `--issue` writes it (`checkIssueFlag`, `cmd/commit/commit.go:184-225`):

- the branch is the one HEAD names (`Client.HeadBranch`, `git/branch_issue.go:22-44`); a detached HEAD is refused;
- one leading `#` is dropped; an ID holding `/`, `@` or a space, starting with `-` or with a second `#`, or left empty by the `#`, is refused;
- a branch that already belongs to an issue (a git-zf branch name, or a record in progress for the name) is refused;
- nothing is written before the commit form is submitted, and it is written before the commit runs (`cmd/commit/commit.go:163-171`): a form left with Esc changes nothing, and a commit a hook refuses keeps the key.

How it is read: only when the branch name is not a git-zf branch name and no record in progress tracks the name (`cmd/commit/commit.go:327-334`). The ID resolves to a repository issue when it can (its tracker number once mirrored, and its title); otherwise it is used as written (`resolvedHint`, `cmd/commit/commit.go:393-407`). A value written by hand with `git config` goes through none of the checks of `--issue`. A key that cannot be read gives no reference and never stops the commit.
