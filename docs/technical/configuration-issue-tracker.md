# Configuration: issue tracker
<!-- peerdoc:technical -->

The `[issue-tracker]` section of `.git-zf.toml` names the one tracker git-zf talks to (Redmine, GitHub, Forgejo or Gitea), how to reach it, which of its projects to use, and whether the issues stored in the repository are mirrored with it. The structure is `config.IssueTrackerConfig` with its list of `config.TrackerProject` (`config/config.go:108-125`); the built-in file sets `type`, `url` and `token` to empty strings and `mirror` to `false`, and has no project (`config/default.toml:76-80`). Where the files are and which one wins is the topic of the configuration overview; the packages named here (`tracker`, its adapters, `issue`, `cmd/issueflow`) are described in [Architecture](architecture.md).

Each key has one form: a TOML key in a configuration file. None has an environment variable or a flag, and none is required by the loader: an empty `type` means "no tracker". What a tracker type requires (a URL, a token) is checked only when a command builds the tracker (see "When the tracker is built").

## How a file overrides this section

`config.Load` decodes the built-in file, then each configuration file in order, into the same structure: a key a file sets replaces the earlier value, one it leaves out keeps it, and a `[[issue-tracker.projects]]` list a file sets replaces the earlier list wholesale (`config/config.go:216-243`). Before decoding a file, `unmarshalFile` (`config/config.go:177-198`):

- refuses the former form of `projects`, a non-empty array of strings, with a message that shows the table form (`config/config.go:169-175`, `config/config.go:186-189`, `config/config_test.go:405-412`);
- drops an empty array `projects = []` (`config/config.go:190-192`, `config/config_test.go:414-420`). A consequence of the code: a later file cannot clear a project list an earlier file set; it can only replace it.

After every file is read, `IssueTrackerConfig.normalize` checks the section once (`config/config.go:139-166`, called at `config/config.go:247`); a failure stops every command with `failed to load app config: config: <error>` (`cmd/root.go:188-191`).

## The keys

| Key | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `issue-tracker.type` | string | empty: no tracker (`config/default.toml:77`) | `tracker.New` (`tracker/tracker.go:148-155`), and every command listed in "When the tracker is built" | Which adapter serves the tracker. The values are the names the adapters register, matched exactly (no case folding): `redmine`, `github`, `forgejo`, `gitea` (`tracker/redmine/init.go:7`, `tracker/github/init.go:7`, `tracker/forgejo/init.go:11-12`); `forgejo` and `gitea` are one adapter, which keeps the configured name as its type (`tracker/forgejo/forgejo.go:128`). The adapters are registered by blank imports in `cmd/root.go:23-25`. Any other non-empty value loads, and fails when a command builds the tracker: `unknown tracker type "<type>": adapter not registered`. The type is also written into the records: the branch chain of a branch started from a tracker issue (`cmd/issueflow/start.go:366-375`), and the link of a mirrored issue (`issue/mirror.go:355`, `issue/mirror.go:365`) |
| `issue-tracker.url` | string, a URL | empty (`config/default.toml:78`) | each adapter's `New` | Where the tracker's API is. See "What each type needs". Its path is also stripped from the path of a `://` remote URL when git-zf tells whether that remote is a fork of the project, for a forge served under a path (`remoteOwnerRepo`, `cmd/issueflow/pullrequest.go:198-224`) |
| `issue-tracker.token` | string, a secret | empty (`config/default.toml:79`) | each adapter's `New`, then each request | The credential of every API call. Required by the three adapters: an empty token fails the build of the tracker. See "Secrets" |
| `issue-tracker.mirror` | boolean | `false` (`config/default.toml:80`) | `issueflow.MirrorOf` (`cmd/issueflow/rows.go:19-26`), `openMirror` (`cmd/issue/record.go:149-162`) | Whether the issues stored in the repository (`refs/zf/issues/*`) are mirrored with the tracker's project. See "The mirror". Checked at load: `true` needs a non-empty `type` and exactly one project, else `issue-tracker: mirror = true needs a tracker type and exactly one [[issue-tracker.projects]] entry` (`config/config.go:161-164`, `config/config_test.go:444-492`) |
| `issue-tracker.projects.name` | string | none: no project in the built-in file | `issueflow.MirrorOf` (`cmd/issueflow/rows.go:25`) | The local name of the project, read by the mirror alone. Lowercased at load; it must match `^[a-z0-9][a-z0-9-]*$` and be unique in the list (`config/config.go:137`, `config/config.go:143-158`, `config/config_test.go:373-392`, `config/config_test.go:422-476`). The mirror writes it into the records it links and into the root of every issue it imports (see "The mirror") |
| `issue-tracker.projects.id` | string | none | `IssueTrackerConfig.IDs` (`config/config.go:127-134`) and each adapter | What the tracker calls the project, passed as written. Must not be empty (`config/config.go:153-154`). GitHub, Forgejo, Gitea: `owner/repo`, checked only when used (`invalid project "<id>" (expected owner/repo)`, `tracker/github/github.go:286-293`, `tracker/forgejo/forgejo.go:471`); Redmine: a slug or a numeric ID, put in the URL path of the listing, escaped (`tracker/redmine/redmine.go:114-115`), and sent as `project_id` when an issue is created |

A project is one `[[issue-tracker.projects]]` table with both keys; `name` and `id` have no meaning outside such a table.

### What each type needs

| Type | `url` | `token` | Errors of `New` |
|---|---|---|---|
| `github` | optional. Empty, `https://github.com` or `https://api.github.com` (a trailing `/` ignored): github.com. Any other value: a GitHub Enterprise server, given to go-github's `WithEnterpriseURLs` as both the API and the upload URL | required: sent as the bearer token by go-github (`WithAuthToken`) | `github: token is required`, `github: enterprise URL "<url>": <error>` (`tracker/github/github.go:33-47`) |
| `forgejo`, `gitea` | required: the instance root; a trailing `/api/v1` is tolerated and `/api/v1` is appended (`tracker/forgejo/forgejo.go:25`, `tracker/forgejo/forgejo.go:96-133`). A URL with user information (`https://user:pass@host`) is for an instance behind an HTTP Basic auth gate: those credentials go in the `Authorization` header and the token moves to the `token` query parameter (`tracker/forgejo/forgejo.go:158-163`, `tracker/forgejo/forgejo.go:205-219`) | required: `Authorization: token <token>`, or the query parameter behind a gate | `forgejo: URL is required`, `forgejo: token is required`, `forgejo: invalid URL: <error>` |
| `redmine` | required: the instance root, every API path appended to it with its trailing `/` removed (`tracker/redmine/redmine.go:245`) | required: the `X-Redmine-API-Key` header (`tracker/redmine/redmine.go:252`, `tracker/redmine/redmine.go:479`) | `redmine: URL is required`, `redmine: Token is required` (`tracker/redmine/redmine.go:93-103`) |

### What the number of projects changes

- **Listing the open issues** (`ListIssues`, used by the issue list when the mirror is off and by the mirror's reconcile): with projects, every open issue of each project, whoever it is assigned to; with none, GitHub lists the open issues involving the authenticated user, Forgejo and Gitea every open issue the token can see on the instance, Redmine every open issue the user can see (`tracker/github/github.go:51-77`, `tracker/forgejo/forgejo.go:239-270`, `tracker/redmine/redmine.go:104-125`).
- **On GitHub, Forgejo and Gitea**, creating, reading, editing, commenting on, labelling, assigning or changing the state of an issue, listing the labels and the pull requests need exactly one project: otherwise `github: exactly one project must be configured (got <n>)`, or `forgejo: …` for both `forgejo` and `gitea` (`ownerRepo`, `tracker/github/github.go:275-283`, `tracker/forgejo/forgejo.go:460-468`). Listing the statuses needs none: it is the fixed pair `open`, `closed` (`tracker/github/github.go:270-273`, `tracker/forgejo/forgejo.go:456-458`).
- **On Redmine**, only creating an issue needs exactly one project (`project`, `tracker/redmine/redmine.go:351-363`), whose ID is sent as `project_id` (`tracker/redmine/redmine.go:367-376`). `GetIssue` reports the single project's ID as the issue's project when there is exactly one; otherwise the project Redmine gives on the issue (its identifier, else its name, else its numeric ID; empty when Redmine omits it) (`tracker/redmine/redmine.go:229`, `tracker/redmine/redmine.go:518-526`, `tracker/redmine/redmine.go:603-617`).
- **The pull request's head and the fork's upstream** are derived only with exactly one project: its owner is compared with the owner in the clone's remote URL, and a different owner makes the remote a fork (`issueflow.PullRequestHead`, `ForkUpstream`, `cmd/issueflow/pullrequest.go:142-196`). The remote is the one of `branch.remote` (see [Configuration: branch](configuration-branch.md)).
- **The mirror** needs exactly one, as the loader checks.

## When the tracker is built

Nothing builds the tracker at load. A command that needs it calls `tracker.New` when `type` is not empty, and reacts to a failure in one of three ways:

| On a failure | Commands | Where |
|---|---|---|
| The command stops | `issue start <id>`, `branch new` (as `init tracker "<type>": <error>`); `branch pr` and the pull request entry of the branch table; `branch prune-tracker` and its entry in the branch table | `cmd/issueflow/start.go:53-71` (from `cmd/issue/start.go:53`, `cmd/branch/branch.go:249-253`), `cmd/branch/pr.go:76-82`, `cmd/branch/actions.go:28-34`, `cmd/branch/prune_tracker.go:240-243`, `cmd/branch/actions.go:54-61` |
| A warning, and the command goes on without a tracker | `issue list` (and `issue start` without an ID, which is the list), `issue close`, `branch merge`, the review commands built on `buildReviewDeps` (`request`, `start`, `approve`, `reject`, `cancel`, `list`, `status`, `fetch`, `sync`; `review track` builds no tracker), the pull request offered after a push by `commit` | `cmd/issue/list.go:101-106`, `cmd/issue/close.go:94-102`, `cmd/branch/merge.go:74-81`, `cmd/review/deps.go:56-68`, `cmd/commit/pullrequest.go:18-30` |
| A warning, and the mirror is off for that run | `issue new`, `edit`, `comment`, `label`, `sync`, `abandon`: they build the tracker only when `mirror` is `true` | `cmd/issue/record.go:149-162` |

With an empty `type`: `branch pr` refuses (`no issue tracker is configured: a pull request needs a forge (github or forgejo)`, `cmd/branch/pr.go:90-91`), and so does the table's prune-tracker entry (`no issue tracker is configured`, `cmd/branch/actions.go:55-56`); `branch prune-tracker` typed on the command line does not test `type` and fails with `build tracker: unknown tracker type "": adapter not registered` (`cmd/branch/prune_tracker.go:240-243`); `commit` offers no pull request (`cmd/commit/pullrequest.go:40-42`); the other commands run without a tracker. A tracker of type `redmine` has no pull requests: `branch pr` refuses with `the issue tracker "redmine" has no pull requests` (`tracker.PullRequestsOf`, `tracker/tracker.go:207-216`, `cmd/branch/pr.go:92-93`).

## The mirror

`issueflow.MirrorOf` returns a mirror only when `mirror` is `true`, the tracker was built, and there is exactly one project; the mirror holds the tracker, `type` and the project's `name` (`cmd/issueflow/rows.go:19-26`, `issue/mirror.go:26-30`). With it:

- a reconcile with the tracker runs in `issue sync` and `r` in the issue table, `issue start <id>` for an ID the repository does not know, `issue new`, `abandon` and `issue close` (`cmd/issue/sync.go:56`, `cmd/issueflow/start.go:617-620`, `cmd/issue/new.go:160`, `cmd/issue/record.go:261`, `cmd/issue/record.go:327`, `cmd/issue/close.go:795`);
- `issue edit`, `comment` and `label` give the tracker the change of one issue (`syncOne`, `cmd/issue/record.go:167-172`, `cmd/issue/edit.go:131`, `cmd/issue/comment.go:68`, `cmd/issue/label.go:175`), and the label pickers of `issue label` and of the `issue new` form offer the tracker's labels (`cmd/issue/label.go:114-119`, `cmd/issue/new.go:124-127`);
- the issue list and the start picker no longer ask the tracker for its open issues: they show the repository's issues, the tracker's being imported by a reconcile (`cmd/issueflow/rows.go:88-93`).

A record belongs to the mirror when its tracker link has the same type and project name (`Mirror.owns`, `issue/mirror.go:66-69`). The root of an imported issue holds the type and the project name, and the issue's ID is the hash of that root (`importRootTemplate`, `issue/mirror.go:16-21`, `issue/mirror.go:236-246`); both must be made of letters, digits, `_` and `-`, or the import fails (`issue/mirror.go:23-24`, `issue/mirror.go:236-238`). A deduction from this code: changing `type` (`forgejo` to `gitea`) or the project's `name` makes the existing links foreign to the mirror and imports the tracker's issues again under new IDs, while changing `id` alone does not.

How the reconcile itself works is the matter of `issue/mirror.go` and is not configuration.

## Secrets

`issue-tracker.token` is the one secret of the section. It is stored in plain text in the configuration file that sets it (`$HOME/.git-zf.toml` or the repository's `.git/.git-zf.toml`); git-zf reads it from no environment variable and no other store. The code handles it so:

- `git zf config show` prints the configuration with the token replaced by `***` (`maskedJSON`, `cmd/config/show.go:41-55`). The `url` is printed as it is, the gate credentials of a Forgejo URL included;
- the type's comment says never to log it (`config/config.go:116-117`); behind a Forgejo gate, a transport error keeps only its cause, because the URL it quotes carries the token (`tracker/forgejo/forgejo.go:171-179`);
- `git zf config init` towards the home path writes the built-in file, with an empty token (`cmd/config/init.go:136-137`); towards the repository's file, it writes the sections picked from the effective configuration, so picking `issue-tracker` copies the token in force into `.git/.git-zf.toml`. Both files are written with mode `0600` (`cmd/config/init.go:146-186`).

No committed file gives the token a value: the built-in file leaves it empty.
