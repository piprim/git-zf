# Configuration: commit message
<!-- peerdoc:technical -->

The `[commit-message]` section of `.git-zf.toml` shapes the commit form that `git zf commit` opens, and the one the merge engine opens for the merge commit of `issue close` and `branch merge` (`commit.FillOutForm`, `commit/form.go:185`; called from `cmd/commit/commit.go:157` and `cmd/mergeflow/huh_prompter.go:80`). The structure is `config.CommitMessageConfig` (`config/config.go:52`); its built-in values are in `config/default.toml:41-70`. Where the files are and which one wins is the topic of the configuration overview; the architecture of the packages named here is in [Architecture](architecture.md).

The keys have one form each: a TOML key in a configuration file. None has an environment variable or a flag, and none is required: a file that leaves a key out keeps the built-in value. Nothing in this section is checked when the configuration is loaded (`config.Load`, `config/config.go:221-258`, normalizes `issue-tracker`, `log` and `ui` only).

## How a file overrides this section

`config.Load` decodes the built-in file, then each configuration file in order, into the same structure (`config/config.go:216-220`):

- a scalar key a file sets replaces the earlier value; one it leaves out keeps it;
- a `[[commit-message.items]]` array in a file replaces the whole list of items, defaults included: a file that wants to add one field writes every field it keeps (`config/config_test.go:98-112`). The same holds for the `options` of an item.

## The message keys

| Key | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `commit-message.template` | string, a Go `text/template` | `{{.type}}{{with .scope}}({{.}}){{end}}: {{.subject}}{{with .body}}\n\n{{.}}{{end}}{{with .footer}}\n\n{{.}}{{end}}` (`config/default.toml:42`) | `commit/form.go:262`, `commit/form.go:244` | The commit message. On submit, `assembleMessage` (`commit/form.go:275-292`) parses it and executes it on a map holding `type` (the commit type picked) and one entry per item, keyed by the item's `name`; every string value is trimmed of surrounding blanks first. It also builds the labels of the history picker (ctrl+r): the first line of the message each past answer gives, cut at 60 bytes (`commit/form.go:80-97`); a label that fails is logged as a warning and shown as `entry #<n>` |
| `commit-message.ref-format` | string, a `fmt` format with one `%s` | `Refs #%s` (`config/default.toml:43`) | `commit/form.go:330-334` | The issue reference written into the form by `git zf commit` (`cmd/commit/commit.go:140`) when the commit has an issue: the branch is a git-zf issue branch or is tracked in progress under a free name (`cmd/commit/commit.go:320-350`), or it is a plain branch given `--issue <id>` or holding a sticky `branch.<name>.zf-issue` (`cmd/commit/commit.go:230-239`, `cmd/commit/commit.go:382-407`). `%s` is the issue ID: the tracker number of a mirrored issue when it is known, else the ID git-zf has. An empty value falls back to `Refs #%s` in the code |
| `commit-message.close-format` | string, a `fmt` format with one `%s` | `Closes #%s` (`config/default.toml:44`) | `commit/form.go:336-341` | The same for the merge commit of `issue close` (`cmd/issue/close.go:341-348`): `%s` is the tracker number of a mirrored issue, else the issue's slug. An empty value falls back to `Closes #%s` |

`ref-format` and `close-format` are passed to `fmt.Sprintf` as they are (`commit/form.go:343`): a value without a verb is not refused, and the reference written into the form then carries Go's `%!(EXTRA string=<id>)` marker after its text.

### Where the issue reference lands

The reference is put into the form before it opens, by `IssueHint.Prefill` (`commit/form.go:356-446`), according to the item names the list holds:

| Items present | Plain commit (`ref-format`) | Merge commit of `issue close` (`close-format`) |
|---|---|---|
| `footer` | `footer` = the reference | `footer` = `<reference> - <Strategy> <source> into <target>.`, the two hashes cut to 7 characters (`commit/form.go:311-318`) |
| no `footer`, `subject` | `subject` = `<reference> - ` | `subject` = `<reference> - <issue title>` |
| neither, `body` | appended to `body` | `body` = as for `footer` |
| `scope` | `scope` = the issue ID | `scope` = the issue ID |

Also: with `subject` and `footer` and no `scope`, a plain commit's `subject` starts with `(<id>): `; with `body`, a plain commit whose issue's title is known (the branch's record holds it, `cmd/commit/commit.go:343`, or the `--issue` or sticky ID resolves to a repository issue, `cmd/commit/commit.go:406`) gets `# <title>` in `body`, before the reference when it lands there; a merge commit with `subject` and `footer` gets `[close] <issue title>` in `subject`. The branch's type is offered as the commit type when it is one of `commit-types` (`commit/form.go:487`).

## The items: `[[commit-message.items]]`

Each item is one field of the form's first page, after the commit type select, in the order of the array (`tui.CommitMessageGroup`, `tui/commit.go:39-116`). The structure is `config.CommitItem` (`config/config.go:41-48`). The built-in list (`config/default.toml:51-70`) is `scope` (input), `subject` (input, required), `body` (multiline) and `footer` (multiline).

| Key | Type | Default | Read at | What it changes |
|---|---|---|---|---|
| `commit-message.items.name` | string | none | `commit/form.go:497`, `tui/commit.go:87`, `tui/commit.go:97`, `commit/ai.go:299` | The key of the answer in the template's data. For an `input` field the title is the name with its first letter upper-cased and a colon; for a `multiline` field the same without the colon. The names `scope`, `subject`, `body` and `footer` receive the issue reference (see above). With `ai-cmd`, it is the property name of the JSON schema |
| `commit-message.items.desc` | string | none | `tui/commit.go:78`, `tui/commit.go:88`, `tui/commit.go:98`, `commit/ai.go:378-386` | The placeholder of an `input` or `multiline` field; the title of a `select` field. With `ai-cmd`, it is quoted to the command as the writing rule of the field |
| `commit-message.items.form` | string: `input`, `multiline` or `select` | none | `tui/commit.go:68-106`, `commit/ai.go:261-270`, `commit/ai.go:296`, `commit/ai.go:377`, `commit/ai.go:550-558` | `input`: one line (`huh.Input`). `multiline`: a text area two lines high (`huh.Text`). `select`: a choice among the item's `options`. Any other value, empty included: the field is not shown and a warning `unknown form type, skipping` is logged (`tui/commit.go:104-105`). With `ai-cmd`: an item of another form, and a `select` item without `options`, is left out of the schema, the instruction and the overlay; a `select` item gets an `enum` of its option names; a `multiline` value keeps its newlines (`text.Clean`), an `input` or `select` value has them turned into spaces (`text.Line`) |
| `commit-message.items.required` | boolean | `false` | `tui/commit.go:81-83`, `tui/commit.go:90-92`, `tui/commit.go:100-102`, `commit/ai.go:301-303` | Adds a validator that refuses a value blank once trimmed, with the message `required` (`tui/commit.go:42-48`). With `ai-cmd`, the field is listed in the schema's `required` and marked `(required)` in the instruction |
| `commit-message.items.options.name` | string | none | `tui/commit.go:72-76`, `commit/ai.go:272-279` | For a `select` item: the value the template receives when the option is picked; shown with its first letter upper-cased. With `ai-cmd`, the `enum` of the field's schema: a value the command returns that is not one of them is ignored (`commit/ai.go:553`) |
| `commit-message.items.options.desc` | string | none | `tui/commit.go:75`, `commit/ai.go:388-390` | For a `select` item: the line shown under the option's name, in grey. With `ai-cmd`, quoted to the command next to the option |

The structure is `config.CommitItemOption` (`config/config.go:34-37`). `options` is read for `select` items only.

The template's data is built from the items (`commit/form.go:492-501`): `type` is written first, then each item's value under its name, so an item named `type` replaces the commit type in the data (a reading of the code). With `ai-cmd`, an item named `error` cannot be filled from a bare answer: a non-empty string under `error` makes the answer read as the command's own error (`commit/ai.go:456-462`, `commit/ai.go:484-488`). The code's comment says the same of `is_error` (`commit/ai.go:448-449`), but only a boolean `true` there is read as an error (`commit/ai.go:481`), and an item's value is a string.

## `commit-message.ai-cmd`

| | |
|---|---|
| Type | string, a command line |
| Default | empty (`config/default.toml:49`): the feature is off |
| Read at | `config/config.go:64` (`AIEnabled`), `config/config.go:69-82` (`AIArgs`), `commit/ai.go:85-91`, `commit/ai.go:128` |
| What it changes | With a value that is not blank, ctrl+g in the commit form runs the command and fills the form with what it prints, and the form's hint line shows `ctrl+g  write with AI` (`tui/commit.go:109-112`). The form is never submitted by it: it opens again on its first page |

How the value is used, when ctrl+g is pressed (`commit/ai.go:123-169`):

- It is split as a shell would split it, with `github.com/google/shlex`, and no shell runs it; `{schema}` is then replaced, in every argument, by the JSON schema of the expected answer (`config/config.go:69-82`). A value that cannot be split, or that holds no command (`ai-cmd: no command`), is reported then, not at load (`config/ai_test.go:75-80`, `config/ai_test.go:128-134`).
- The command runs in the root of the working tree that commits (`commit/ai.go:198`), with a timeout of 120 seconds (`commit/ai.go:47`). Its stdin holds an instruction, the description of the type and of every field (the `desc` of `commit-types` and of the items), the JSON schema, the form's current answers, then the diff the commit would record (`aiPrompt`, `commit/ai.go:345-405`). The diff is cut at 200 KB (`git/diff.go:24-25`).
- Of its stdout, the first MiB is kept (`commit/ai.go:51`). It must be one JSON object, bare, in a Markdown fence, or wrapped in an agent's envelope (`structured_output`, or the text of `result`) (`parseAIOutput`, `commit/ai.go:450-476`).
- Each value that is a string, not empty once cleaned, and, for the type and a `select` item, one of the allowed names, replaces the form's (`overlayAI`, `commit/ai.go:530-562`).
- Any failure (split, diff, nothing to describe, timeout, exit status, no JSON, no usable field, ctrl+c) is one line `warning: ai: <reason>` on stderr, and the form opens again with the answers it had (`commit/ai.go:96-109`).

The diff leaves git-zf for whatever the command does with it; the default file says so (`config/default.toml:45-48`). The key holds no secret of git-zf's.

## Not checked before use

- The template is not checked at load nor before the form opens. The history picker (ctrl+r) parses it for its labels and only logs a failure (`commit/form.go:121-125`); on submit, a template that does not parse or execute ends the command with `assemble message: …` once the form has been filled, before the answers are saved to the history (`commit/form.go:262-268`).
- `ref-format`, `close-format` and `form` are not validated either; see their rows.
