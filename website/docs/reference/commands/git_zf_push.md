---
title: "git zf push"
sidebar_label: "push"
---

## git zf push

Push the current branch: preview, confirm, version tag, pull request

### Synopsis

Push the current branch, with what git zf commit offers after a commit.

It shows what the push would send and asks to confirm. On the base branch it
then offers the next versions: the picked tag is pushed with the branch, or
neither is. A base branch that is pushed already still gets that question, and
the tag is pushed alone. On an issue branch it says how the branch would merge
into its parent, and on any branch but the base it offers a pull request once
the branch is pushed, when the tracker is also the forge.

A branch with nothing to push is said to be up to date; git zf branch pr opens
its pull request.

Esc on the confirm or on the version tag leaves with nothing pushed and no tag
created. The pull request is asked once the branch is pushed: Esc there opens
no pull request and the push stays.

--yes pushes without a question: no confirm, no version tag, no pull request.
It is required when stdin is not a terminal.

The propose setting of the [push] section does not apply here: it is about
the question asked after another command.

```
git zf push [flags]
```

### Options

```
  -h, --help   help for push
  -y, --yes    push without a question: no confirm, no version tag, no pull request
```

### Options inherited from parent commands

```
  -d, --debug   debug mode, print debug info to stdout
```

### SEE ALSO

* [git zf](git_zf.md)	 - Git Zen workFlow: issue → branch → commit → review → close

