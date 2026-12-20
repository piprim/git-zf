# Configuration: log
<!-- peerdoc:technical -->

The `[log]` section of `.git-zf.toml` lists the commands that `git zf log` can show and names the one it opens on. The structures are `config.LogConfig` and `config.LogCmd` (`config/log.go:10-42`), held in `AppConfig.Log` (`config/config.go:212`); the built-in file sets six commands and `default-cmd = "graph"` (`config/default.toml:88-129`). Where the files are and which one wins is the topic of the configuration overview; the packages named here are described in [Architecture](architecture.md).

Every key has one form: a TOML key in a configuration file. None has an environment variable or a flag. `git zf config show` prints them under `log`, with the JSON names `default-cmd`, `cmds`, `name`, `description`, `cmd`, `key` (`config/log.go:15-21`, `config/log.go:40-41`, `cmd/config/show.go:43-53`).

## How a file overrides this section

`config.Load` decodes the built-in file, then each configuration file in order, into the same structure (`config/config.go:221-243`). For this section that means (`config/log_test.go:111-123`, `config/log_test.go:206-215`):

- `default-cmd` set by a file replaces the earlier value; left out, it keeps it, `"graph"` from the built-in file;
- a `[[log.cmds]]` array in a file replaces the whole earlier list, the six built-in commands included; there is no way to add one command to the built-in ones, or to change one of them, without writing the whole list.

So a file that writes its own `[[log.cmds]]` and has no command named `graph` must also set `default-cmd`, else the load fails (see below).

## The checks at load

After the last file, `config.Load` calls `LogConfig.normalize` (`config/config.go:250-252`, `config/log.go:58-95`). The first rule broken is an error, in this order for each command of the list:

| Rule | Error (after `config: `) |
|---|---|
| the list has at least one command | `log.cmds: no command` |
| `name` is not empty | `log.cmds: a command has no name` |
| `cmd` is not empty | `log.cmds: command "<name>" has no cmd` |
| `cmd` splits into words (a quote left open does not) | `log.cmds: log command "<name>": <shlex error>` |
| the first word, after a leading `git` is dropped, is `log` | `log.cmds: command "<name>" must be a git log command` |
| `key` is between 0 and 9 | `log.cmds: command "<name>": key <n> is not between 0 and 9` |
| a `key` other than 0 is used by one command only | `log.cmds: key <n> is used twice` |
| a `name` is used by one command only | `log.cmds: name "<name>" is used twice` |

Then an empty `default-cmd` becomes the name of the first command, and a `default-cmd` that names no command is `log.default-cmd: "<name>" names no command of log.cmds` (`config/log.go:87-92`). The tests are `TestLoad_LogValidation` (`config/log_test.go:102-238`).

The configuration is loaded when the command tree is built (`cmd/root.go:56-58`, `cmd/root.go:177-193`), before any command runs: an error here stops every git-zf command, `git zf config show` included, with `failed to load app config: config: <error>` (`main.go:15-18`).

## The keys

| Key | Type | Default | Required | Read at | What it changes |
|---|---|---|---|---|---|
| `log.default-cmd` | string, the `name` of a command of `log.cmds` | `"graph"` (`config/default.toml:93`); an empty string: the first command | no | `LogConfig.DefaultIndex` (`config/log.go:44-54`), from `cmd/log/log.go:104` | The command `git zf log` runs first, and the only one it runs without a terminal on stdout |
| `log.cmds.name` | string | the built-in commands `graph`, `branch`, `linear`, `first-parent`, `recent`, `tags` (`config/default.toml:95-129`) | yes, unique | `normalize`, `DefaultIndex`; the view (`tui/log.go:529`, `tui/log.go:549-558`) | The command's identity: what `default-cmd` names, the title of the view (`Log: <name>`), the entry of the `c` picker |
| `log.cmds.description` | string | empty for a command a file adds; each built-in command has one | no | `describe` (`tui/log.go:579-586`) | A suffix ` — <description>` after the name, in the title and in the `c` picker; none when empty |
| `log.cmds.cmd` | string, a `git log` command line | the built-in lines (`config/default.toml:99-129`) | yes | `LogCmd.Args` (`config/log.go:24-35`), from `cmd/log/log.go:80-89` | The `git log` that the view runs and lists. See "The command line" |
| `log.cmds.key` | integer, 0 to 9 | `0` for a command a file adds; 1 to 6 for the built-in ones in their order | no; unique when not 0 | `cmdWithKey` (`tui/log.go:233-243`), from `tui/log.go:327-330` | The digit that switches the view to this command. `0`: no digit; the command is reached with `c` only. A digit no command holds does nothing |

### The command line

`LogCmd.Args` splits `cmd` into words with `shlex.Split` (single and double quotes group words, as in the built-in `--pretty=tformat:'…'`) and drops a leading `git` (`config/log.go:25-35`, `config/log_test.go:71-100`). The words are passed to `git -C <root>` as arguments, with no shell (`git/git.go:72-75`): a pipe, a redirection or a variable in `cmd` is not interpreted. The checks above refuse a line whose first word is not `log`, so an option before it (`git -c … log`) is refused too.

What `git zf log` adds to the words (`cmd/log/log.go:79-123`):

- the arguments typed after `--` on `git zf log`, at the end of every command (`cmd/log/log.go:89`);
- from the `l` action of the branch table (`RunLog`, lent by `cmd/root.go:150-152`), the row's branch at the end, after `--all`, `--branches`, `--remotes` and `--tags` (with or without `=<glob>`) are dropped from the words; `--exclude` stays (`cmd/log/log.go:57-77`, `cmd/log/log.go:85-87`);
- in the view, `--color=always` at the very end (`git/log.go:14-22`). Without a terminal on stdout, the default command is run as it is, its output going straight to stdout like `git log` (`cmd/log/log.go:105-115`, `git/log.go:9-12`).

The view finds a commit in a line by its hash: after removing the colors, the line must begin with characters that are neither letters nor digits (the graph), then 7 to 40 lowercase hexadecimal digits (`tui/log.go:28-38`). A line where it finds none is a line with no commit: enter (the commit's stat and patch), `y` (copy the line from its hash on) and `L` (linearize) do nothing on it (`tui/log.go:438-466`, `tui/log.go:295-296`, `tui/log.go:316-325`). So a `cmd` whose format does not start each commit line with its hash loads, but the view cannot open any of its commits; nothing checks the format at load (`config/log.go:10-13`).

When `git log` fails: the first command's error ends `git zf log` with `git log: <git's error>`; a command switched to with a digit or `c` shows `Error: <error>` in place of the list (`cmd/log/log.go:117-120`, `tui/log.go:222-231`, `tui/log.go:182-183`).
