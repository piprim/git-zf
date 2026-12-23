---
title: "git zf commit"
sidebar_label: "commit"
---

## git zf commit

Record changes to the repository

### Synopsis

Compose a commit message in a form (type, scope, subject, body, footer)
followed by an options page (stage all, amend, sign-off, hooks, push), then
commit. Every option has a flag; if any of those is passed the options page
is skipped and the flags are used directly (--issue is not one of them: the
options page still opens).

On an issue branch the form is pre-filled from the branch name: the type,
the issue ID as the scope, and the footer from ref-format. Every field stays
editable.

On any other branch, --issue &lt;id&gt; sets the issue once: this commit and the
next ones on that branch are pre-filled with the issue ID as the scope, the
footer from ref-format and, for an issue of the repository, its title in the
body, until --issue "". The type is not pre-filled. The setting is local to
the clone and is kept only when the form is submitted.

With [commit-message] ai-cmd set, ctrl+g in the form asks that command for a
message and fills the form with it: it gets the diff the commit would record
and prints one JSON object. What the form already holds is kept, and nothing
is committed until the form is submitted.

A push is proposed afterwards (--push / --no-push answer it), and after a
push of a feature branch the forge may be offered a pull request.

When the branch pushed is the base branch and its history holds a version tag
(v1.2.3 or 1.2.3), the push first offers the next versions, or a name you
type; the tag and the branch are pushed together or not at all. --push asks
nothing and tags nothing.

```
git zf commit [flags]
```

### Options

```
  -a, --all                 stage all tracked modified/deleted files before committing
      --allow-empty         allow a commit with no changes
      --amend               replace the tip of the current branch
      --author string       override commit author as "Name <email>"
  -h, --help                help for commit
  -u, --include-untracked   stage untracked files before committing
      --issue string        refer this commit and the next ones on the current branch to an issue; "" forgets it
      --no-push             skip the post-action push proposal
  -n, --no-verify           bypass pre-commit and commit-msg hooks
      --push                push the resulting branch to the remote after the action (skips the prompt)
  -s, --signoff             add Signed-off-by trailer to the commit message
  -y, --yes                 skip the commit options form and assume defaults
```

### Options inherited from parent commands

```
  -d, --debug   debug mode, print debug info to stdout
```

### SEE ALSO

* [git zf](git_zf.md)	 - Git Zen workFlow: issue → branch → commit → review → close

