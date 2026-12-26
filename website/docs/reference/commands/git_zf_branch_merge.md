---
title: "git zf branch merge"
sidebar_label: "branch merge"
---

## git zf branch merge

Merge a branch into another

### Synopsis

Pick the branch to merge, then the branch to merge it into, and merge
(rebase, squash, or classic), then optionally delete the merged branch and
push. Any branch can be merged: one git zf created, or a plain git branch
that follows no naming convention. Issue branches are refused — use `git zf issue close` for those.

Both lists show the newest commit first. The branch to merge is picked among
the local branches, then the ones that exist only on the remote; the current
branch is in the list and preselected. The branch to merge into is a local
one: the current branch is preselected, or, when the current branch is the
one merged, the closest branch in its history (most often the branch it was
created from). Nothing is checked out before the merge is confirmed: a
refusal or a declined confirmation leaves you where you were, and a merge
leaves you on the branch merged into.

The remote is fetched first. When it does not answer nothing is merged,
whatever the strategy. A source whose remote branch holds commits the local
one lacks is refused too: take them, then run the merge again.

When the branch pushed is the base branch and its history holds a version tag
(v1.2.3 or 1.2.3), the push first offers the next versions, or a name you
type; the tag and the branch are pushed together or not at all. --push asks
nothing and tags nothing.

```
git zf branch merge [flags]
```

### Options

```
  -h, --help      help for merge
      --no-push   skip the post-action push proposal
      --push      push the resulting branch to the remote after the action (skips the prompt)
```

### Options inherited from parent commands

```
  -d, --debug   debug mode, print debug info to stdout
```

### SEE ALSO

* [git zf branch](git_zf_branch.md)	 - Manage local branches

