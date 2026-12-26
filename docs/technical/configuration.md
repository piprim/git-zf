# Configuration
<!-- peerdoc:technical -->

git-zf is configured by TOML files named `.git-zf.toml`, laid over a built-in file, plus a few keys of git's own configuration, one global flag and one variable of the Makefile. This page says where the configuration comes from, which source wins, how secrets are handled, and the keys that belong to no section of their own. The four sections with many keys have their own pages:

- [Configuration: commit message](configuration-commit-message.md): `[commit-message]`, the commit form;
- [Configuration: branch](configuration-branch.md): `[branch]`, and `branch.<name>.zf-issue` in git's configuration;
- [Configuration: issue tracker](configuration-issue-tracker.md): `[issue-tracker]`, the tracker and its token;
- [Configuration: log](configuration-log.md): `[log]`, the commands of `git zf log`.

The packages named here are described in [Architecture](architecture.md).

## Where it comes from

The structure is `config.AppConfig` (`config/config.go:202-214`): one field per section, `commit-types`, `commit-message`, `branch`, `push`, `review`, `issue-tracker`, `log`, `ui`. `initConfig` (`cmd/root.go:174-195`) calls `config.Load` with these sources, in this order, the later winning:

| Order | Source | Path | Notes |
|---|---|---|---|
| 1 | the built-in file | `config/default.toml`, embedded in the binary (`config/config.go:24-25`) | Always read first (`config/config.go:222-225`). Every key that has a default has it here |
| 2 | the home file | `$HOME/.git-zf.toml`: `os.UserHomeDir` joined with the file name (`config.HomePath`, `config/config.go:265-273`) | Applies to every repository. No home directory: every command fails with `get home config path: …` (`cmd/root.go:178-181`) |
| 3 | the repository file | `.git-zf.toml` in the common git directory, `git rev-parse --git-common-dir` run in the current directory (`config.RepoPath`, `config/config.go:275-286`; `internal/gitdir/gitdir.go:16-38`) | Inside `.git/`, so never committed. Every linked worktree reads the main checkout's file (`config/config_test.go:313-352`). Outside a repository it is left out (`cmd/root.go:183-186`, `config/config_test.go:354-361`) |

How a file overrides the earlier sources (`config/config.go:216-243`, `config/config_test.go:116-188`):

- a file that does not exist is skipped; a file that cannot be read, or is not valid TOML, is an error naming its path (`read config <path>: …`, `parse config <path>: …`, `config/config_test.go:226-237`);
- every file is decoded into the same structure: a key a file sets replaces the earlier value, a key it leaves out keeps it;
- an array of tables a file sets (`[[commit-types]]`, `[[commit-message.items]]`, `[[log.cmds]]`, `[[issue-tracker.projects]]`) replaces the earlier list wholesale; there is no way to add one entry to a list (`config/config_test.go:71-92`);
- `config.AppConfig.ConfigFile` keeps the path of the last file actually read (`config/config.go:242`, `config/config_test.go:168-172`).

After the last file, `Load` checks three sections, and the first rule broken is an error prefixed with `config: ` (`config/config.go:247-255`): `issue-tracker` (see its page), `log` (see its page) and `ui` (below). Nothing else is checked at load.

The configuration is loaded once, by `cmd.GetRootCmd`, before the command tree exists and before any flag is parsed (`cmd/root.go:51-58`, `main.go:15-18`). A load error therefore stops every git-zf command, `git zf config show`, `git zf version` and `--help` included: `main` prints `failed to load app config: <error>` on stderr and exits with 1 (`cmd/root.go:188-191`, `main.go:26-33`).

git-zf reads no environment variable of its own (no `os.Getenv` outside `internal/docgen`): `HOME` only matters through `os.UserHomeDir`. The command-reference generator `internal/docgen` points `HOME` at an empty temporary directory and moves into it while it builds the command tree (`isolate`, `internal/docgen/main.go:123-151`), so neither a home file nor a repository file shapes the generated pages.

Command-line flags are not configuration keys, except `--debug` (below). Some override a key for one run: `--push` and `--no-push` override `push.propose` (below), `--base` of `issue close` overrides `branch.base` (see its page).

### The two commands of the configuration

- `git zf config show` prints `Config file: <path>`, the last file read, or `no config file found (built-in defaults apply)` when none was; then the effective configuration as indented JSON, defaults included, with `issue-tracker.token` replaced by `***` when it is set (`cmd/config/show.go:21-55`). Its help says it prints "the path of the configuration files in use"; it prints one path only.
- `git zf config init` writes a file to edit (`cmd/config/init.go:32-190`). Outside a repository with no home file, it writes to the home path without asking; otherwise a picker offers the home file or the repository file, and an existing file is overwritten only after a confirmation. To the home path it writes the built-in file as it is; to the repository path, the sections picked from the effective configuration. Both are written with mode `0600`.

## Secrets

The one secret key is `issue-tracker.token`; its handling is on [Configuration: issue tracker](configuration-issue-tracker.md#secrets). In short:

- it is stored in plain text in the home file or the repository file; no environment variable or credential store is read;
- the repository file lives inside `.git/`, so it is never committed (`config.RepoPath`, `config/config.go:275-286`); `git zf config init` writes both files with mode `0600` (`cmd/config/init.go:137`, `cmd/config/init.go:183`);
- `git zf config show` masks it (`cmd/config/show.go:41-55`);
- no committed file gives it a value: `config/default.toml:79` leaves it empty.

The release workflow passes GitHub's `GITHUB_TOKEN` secret to GoReleaser as an environment variable (`.github/workflows/release.yml:31-33`); git-zf itself does not read it.

## The keys of no section of their own

### In `.git-zf.toml`

| Key | Type | Default | Required | Read at | What it changes |
|---|---|---|---|---|---|
| `commit-types.name` | string | ten built-in types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `chore`, `revert`, `WIP` (`config/default.toml:1-39`) | no; a file that sets `[[commit-types]]` replaces the ten | `tui/commit.go:50-64`, `commit/form.go:467-503`, `commit/ai.go:244-256`, `cmd/issueflow/start.go:73-84`, `cmd/issueflow/track.go:124-131`, `cmd/issue/new.go:119-122`, `cmd/branch/branch.go:163-165` | The commit types and the branch types. See "Where the commit types are used" |
| `commit-types.desc` | string | one per built-in type (`config/default.toml:1-39`); empty for a type a file adds without it | no | `tui/commit.go:51-53`, `commit/ai.go:361-367` | The grey line under the type's name in the commit form's type select, and the description of the type given to `commit-message.ai-cmd`. Not shown by the branch and issue forms |
| `push.propose` | boolean | `true` (`config/default.toml:82-83`, `config/config_test.go:240-265`) | no | `pushflow.ResolveFlags` (`cmd/pushflow/pushflow.go:142-155`), from `cmd/commit/commit.go:257`, `cmd/issue/close.go:868`, `cmd/branch/merge.go:472`, `cmd/review/deps.go:338` | Whether a command asks to push after it succeeded. See "The push proposal" |
| `review.require-signed` | boolean | `false` (`config/default.toml:85-86`, `config/config_test.go:286-311`) | no | `cmd/review/request.go:124-129`, `cmd/review/deps.go:313-324`, `cmd/issue/close.go:591-595` | Whether review approvals must be signed. See "Signed approvals" |
| `ui.split` | boolean | `true` (`config/default.toml:133-134`) | no | `tui.Configure` (`tui/session.go:84-89`), from `cmd/root.go:192`; `layoutNow` (`tui/session.go:142-153`) | `true`: git-zf's screens stay in the top rows of the terminal and the rest is an ordinary terminal where commands, hooks and forms print. `false`: every screen takes the whole terminal (the alternate screen). See "The split screen" |
| `ui.size` | integer, a percentage | `50` (`config/default.toml:135`) | no; checked at load, between 20 and 80 | `config.UIConfig.normalize` (`config/ui.go:22-28`); `newLayout` (`tui/split.go:23-28`) | The share of the terminal's rows that git-zf's screens take when split. Out of range: `config: ui.size: <n> is out of 20–80`, whatever `ui.split` says (`config/ui_test.go:24-51`) |

#### Where the commit types are used

The names are listed in the file's order. Nothing checks the list at load: an empty `name`, a name used twice or one holding `@` loads. The comment of `unmarshalFile` says the decoder cannot turn an empty array into a list of tables (`config/config.go:177-179`); by deduction, `commit-types = []` in a file fails the load instead of emptying the list.

- **The commit form** (`git zf commit`, the merge commit of `issue close` and `branch merge`): the type select comes first, one option per type, the name title-cased with `desc` under it; with no type, `feat` alone (`tui/commit.go:50-64`). On an issue branch, the branch's type is preselected only when it is one of the configured names (`commit/form.go:467-472`, `commit/form.go:487-489`). The type is `{{.type}}` in `commit-message.template` (see [Configuration: commit message](configuration-commit-message.md)).
- **`commit-message.ai-cmd`**: the names are the values allowed for `type` in the JSON schema, `feat` alone when there is none, and the prompt lists each name with its `desc` (`commit/ai.go:244-256`, `commit/ai.go:361-367`).
- **The branch types**: the type select of the `branch new` form, of `s` in `issue list` and of `issue start <id>`, which names the branch `<id>@<type>@<slug>` (`cmd/issueflow/start.go:73-84`, `cmd/issueflow/start.go:96-115`, `cmd/issueflow/start.go:609-613`; `tui/issue.go:45-60`, `tui/issue.go:86-95`). With no type these stop with `config: no commit types found`. The form of `t` in the branch table and of `review track` offers the same list (`cmd/issueflow/track.go:124-131`), `feat` alone when it is empty (`tui/issue_record.go:21-24`).
- **`issue new`**: the type select of its form; with no type, `config: no commit types found`, with or without the form (`cmd/issue/new.go:119-122`, `cmd/issue/record.go:123-132`).
- **The branch table's `T` filter**: the configured names, then any other type a row's branch carries, then `none` (`cmd/branch/branch.go:163-165`, `tui/branch.go:155-163`). The types are this clone's configuration: another clone's branch may carry a type this one lacks.

#### The push proposal

`commit`, `issue close`, `branch merge`, `review request`, `review approve` and `review reject` end by offering to push a branch: the current branch after a commit, the merge target after a close or a merge, the feature branch after a review step. Each has the flags `--push` and `--no-push` (`cmdutil.AddPushFlags`, `cmd/cmdutil/pushflags.go:12-17`), which cobra refuses together before the command runs. `pushflow.ResolveFlags` combines them with `push.propose` (`cmd/pushflow/pushflow.go:142-155`):

| `--push` | `--no-push` | `push.propose` | Result |
|---|---|---|---|
| given | given | any | error `if any flags in the group [push no-push] are set none of the others can be`, nothing done |
| no | given | any | no proposal |
| no | no | `false` | no proposal |
| no | no | `true` | the proposal: a summary of what the push would send, then a yes/no question |
| given | no | any | the summary, then the push without a question |

The proposal itself is skipped silently when there is no remote, nothing to push or the remote does not answer; with `--yes` (non-interactive) and no `--push`, `commit` prints the summary and does not push (`pushflow.Propose`, `cmd/pushflow/pushflow.go:58-102`). `branch pr` has the two flags but does not read `push.propose`: it resolves them as if it were `true`, and refuses with `branch "<name>" is not on <remote> yet: push it first` when the branch is not pushed and the push is skipped; its comment gives the reason, "The pull request needs the branch on the forge" (`cmd/branch/pr.go:122-135`).

#### Signed approvals

With `review.require-signed = true` (`config/config.go:101-106`):

- `review request` records the setting on the round it opens (`Op.RequireSigned`), because "the reviewer's clone may not have the setting: it travels with the request" (`cmd/review/request.go:124-129`);
- `review approve` signs the approval op when the reviewer's own setting or the round asks for it, whatever `commit.gpgsign` says; when the round asks for it and the signature cannot be made, the command fails with `write the signed approval the review request asks for: …` (`cmd/review/deps.go:313-324`);
- `issue close`, on an approved review, requires one approval of the approved commit whose signature `git verify-commit` accepts; otherwise it stops with a message listing each approval's signature state and saying the reviewer must sign (`[review] require-signed = true` on the reviewer's clone, or `commit.gpgsign`) and that verifying an SSH signature needs `gpg.ssh.allowedSignersFile` on this clone (`checkSignedApproval`, `cmd/issue/close.go:591-595`, `cmd/issue/close.go:880-899`; `review/repo.go:196-205`, `git/commit_sig.go:12-18`). It reads its own clone's setting alone, not the round's.

#### The split screen

`initConfig` hands `ui.split` and `ui.size` to `tui.Configure` (`cmd/root.go:192`, `tui/session.go:84-89`); every screen starts through `tui.RunScreen`. A screen is split only when `ui.split` is `true` and stdin, stdout and stderr are all terminals (`tui/session.go:54-65`, `tui/session.go:142-153`). The top band gets `rows × size / 100` rows, rounded down; when either band would have fewer than 10 rows the screen takes the whole terminal instead (`tui/split.go:11-32`, `tui/session.go:166-172`). When the split first opens, git-zf sets `GIT_PAGER=cat` for the rest of the process, since a pager would draw on the whole terminal from inside the band (`tui/session.go:72-76`). The root command's help describes the two parts and the `[ui]` section to the user (`cmd/root.go:84-89`).

### In git's configuration

git-zf reads three keys of git's configuration with `git config <key>`, so from every scope git reads (system, global, local); it never writes them. (`branch.<name>.zf-issue`, the fourth, is on [Configuration: branch](configuration-branch.md).)

| Key | Type | Default | Required | Read at | What it changes |
|---|---|---|---|---|---|
| `user.name` | string | none | no for git-zf; git itself needs an identity to write a commit | `Client.ConfigUser` (`git/git.go:724-737`), `Client.Authors` (`git/git.go:293-347`) | With `user.email`, the identity `Name <email>` (the name alone when the email is empty, an empty identity when the name is unset). It is the `author` of every op git-zf writes in the `refs/zf/` chains (`branch/repo.go:28-31`, `issue/repo.go:25-28`, `review/repo.go:25-28`); the assignee of `issue new --assign` (`issue/repo.go:92-96`), and the only one the mirror assigns on the tracker (`issue/mirror.go:345-349`); the reviewer recorded by `review start`, which records none when it is empty (`cmd/review/start.go:262-268`); and, among the branches gone locally and on the remote, the user whose branches `branch prune` closes without `--others` (`cmd/branch/branch.go:426`, `cmd/branch/branch.go:446`). `Authors` puts `Name <email>` first in the author picker of the commit form and of a merge commit, the preselected entry, passed to `git commit --author` (`tui/commit.go:147-160`, `git/git.go:455-457`) |
| `user.email` | string | none | no | the same | The email of that identity; read only when `user.name` is set |
| `commit.gpgsign` | boolean | unset: no signature | no | `git config --bool commit.gpgsign` in `writeChainCommit` (`git/chain_ref.go:99-124`) and `LinearizeMerge` (`git/linearize.go:113-116`) | `true`: the commits git-zf writes with `git commit-tree`, which ignores the key on its own, are signed with `-S`: every op of the issue, branch and review chains, the commit that joins two diverged chains, and the commit that `L` in `git zf log` puts in place of a merge. A review approval is signed whatever it says when `review.require-signed` asks for it (above). The fixed root of an issue imported from the tracker is never signed and has the fixed identity `git-zf <git-zf@localhost>`, so that every clone computes the same ID (`git/chain_ref.go:150-176`). The commits and merges git-zf runs through `git commit` and `git merge` read the key themselves |

### On the command line

| Flag | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `--debug`, `-d` | boolean, a persistent flag of the root command: every subcommand has it | `false` | `cmd/root.go:110-111`; `PersistentPreRun` (`cmd/root.go:98-107`) | Replaces the default logger, text at level `warn` on stderr (`cmd/root.go:52-54`), with a text logger at level `debug` on the command's stdout, mixed with its output. No subcommand defines its own `PersistentPreRun`, so it applies to all. The configuration is loaded before the flag is parsed: the messages `config.Load` logs (`no config file`, `loaded config`, `config/config.go:230`, `config/config.go:241`) are never shown |

### At build time

| Variable | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `VERSION` (Makefile) | string | `git describe --tags --exact-match`, else `dev` (`Makefile:1`) | `LDFLAGS` (`Makefile:5`), used by `make build` and `make install` (`Makefile:12`, `Makefile:35`) | Injected into `cmd.Version` with `-ldflags -X`. A variable given on make's command line (`make build VERSION=…`) overrides it, as for any make variable. Without the Makefile (`go build`, `go install`), `cmd.Version` keeps `none` (`cmd/root.go:31-33`); a GoReleaser build injects its own `{{.Version}}` (`.goreleaser.yml:3-5`). `git zf version` prints it alone, or, when the binary's build information has a VCS revision, a block with the name, the version, the architecture, the OS, the revision (with `-dirty` for a modified tree) and the build time (`cmd/version/version.go:24-69`) |
