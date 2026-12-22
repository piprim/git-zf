---
title: "git zf branch prune"
sidebar_label: "branch prune"
---

## git zf branch prune

Record branches merged or deleted outside git zf

### Synopsis

Compare each in-progress branch against the local and remote branches:
a local branch already merged into the base is marked merged; a branch gone
locally and on the remote is closed, when you started it. A branch that still
exists on the remote, or that someone else started, is left alone.

A branch someone else started and that exists nowhere may be work they have
not pushed yet. When you know it is abandoned (its author left, or you changed
your git name or email and it is yours), --others closes those too.
'git zf branch track' on a closed branch reopens it.

A review still open on a branch marked merged or closed is closed with it,
unless the commit it covers is not in the base (a local branch left behind
while the work went on elsewhere). A
round in review is recorded as "changes_requested" with the comment "Branch
merged outside git-zf" or "Branch closed outside git-zf": a later git zf
review request then starts a new round.

A branch merged on the forge by squash or rebase is not detected as merged:
its commits are not in the base. Record it with git zf branch close, which
closes its review too.

Use --dry-run to preview, --yes to skip the confirm prompt.

```
git zf branch prune [flags]
```

### Options

```
      --base string   base branch for merge detection (default: branch.base, else auto-detected)
      --dry-run       show what would be pruned without executing
  -h, --help          help for prune
      --others        also close branches gone everywhere that someone else started
  -y, --yes           skip the confirmation prompt (CI-friendly)
```

### Options inherited from parent commands

```
  -d, --debug   debug mode, print debug info to stdout
```

### SEE ALSO

* [git zf branch](git_zf_branch.md)	 - Manage local branches

