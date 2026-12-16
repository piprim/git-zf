# Documentation audit
<!-- peerdoc:audit -->

Pages checked against the code by two independent readers; each finding below was then
checked in the code by a third. No finding on a page does not mean the page is free of
errors. Nothing was run: every finding rests on reading the code. This file may hold
security findings with exact code pointers: read it before you commit or publish it.

| Page | Code as of | Audited on | Security | User's work | Workflow logic | Coherence | Not settled |
|---|---|---|---|---|---|---|---|
| README.md | 943b973 | 2026-12-15 | 0 | 1 | 8 | 18 | 2 |
| website/docs/workflows/close-an-issue.md | 943b973 | 2026-12-15 | 0 | 5 | 6 | 38 | 0 |
| website/docs/workflows/pruning.md | 943b973 | 2026-12-15 | 0 | 1 | 10 | 14 | 0 |

## Security

None found.

## User's work

### README.md

#### Mirror: a text edited on both sides keeps the repository's

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** when the title or the description of a mirrored issue changed both in the repository and in the tracker since the last reconcile, the repository's text is kept and written to the tracker (`issue/mirror.go:804-819`, `issue/mirror.go:641-646`). The tracker's text is replaced there; one warning line quotes it: "title changed on both sides; kept …, the tracker had …" (`issue/mirror.go:632-639`).
- **Intent:** the code side is deliberate: the comment of `resolveField` says "Both sides moved apart is a conflict the record wins" (`issue/mirror.go:804-806`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the repository wins when both sides edited the same text, near "merged, never overwritten".
- **Found by:** the Critic
- **Checked:** read, not run

### website/docs/workflows/close-an-issue.md

#### Close: the remote branch of a branch held by a kept worktree is deleted

- **Kind:** disagreement
- **Page** (line 46): "A branch still held by a kept worktree is not deleted."
- **Code:** when the deletion is confirmed for a branch whose worktree was kept, only the local deletion is skipped, with a warning (`cmd/issue/close.go:854-857`); the branch is then deleted on the remote when it is there (`cmd/issue/close.go:865-869`). The question asked is "Delete branch … locally and on the remote?" (`tui/issue.go:1059-1066`).
- **They differ when:** the worktree was kept (the removal answered no, or refused), the deletion is answered yes, and the branch is on the remote.
- **Intent:** the comment of `doDeleteBranch` says the local delete "is skipped with a warning while the remote delete still runs" (`cmd/issue/close.go:832-836`). `TestClose_Worktree_RemovalDeclinedKeepsBranch` pins the local branch alone (`cmd/issue/close_e2e_test.go:2062-2090`).
- **Hint:** page side, say that the local branch is kept with a warning and the remote branch is deleted.
- **Found by:** both
- **Checked:** read, not run

#### Close with Rebase: a base checked out in another worktree does not refuse the close

- **Kind:** disagreement
- **Page** (line 139): "Git refuses the close when the *base* branch is checked out in another linked worktree."
- **Code:** Rebase checks the base out only for its last step. The merge is first committed on the feature branch (`cmd/mergeflow/strategies.go:119`, `cmd/mergeflow/strategies.go:149`), then the base is checked out for the fast-forward (`cmd/mergeflow/strategies.go:153`, `git/merge.go:155-158`). A checkout that fails there prints how to land the commit and is not an error (`cmd/mergeflow/strategies.go:153-161`, `cmd/mergeflow/mergeflow.go:171-176`): the close returns without an error, the branch is not recorded as merged, and an approved review is marked closed (`cmd/issue/close.go:365-371`, `cmd/issue/close.go:284-290`). Squash and Classic do stop at their checkout of the base, before any commit (`git/merge.go:61`, `cmd/mergeflow/strategies.go:176-185`).
- **They differ when:** Rebase is picked, taking as given that git refuses to check the base out.
- **Intent:** a fast-forward that fails after the commit is meant to keep the commit (`cmd/mergeflow/strategies.go:70-75`, `cmd/issue/close.go:205-207`). Nothing in the repository says what is meant for a base held by another worktree.
- **Hint:** page side, limit the sentence to Squash and Classic and say what Rebase leaves. Code side, check that the base can be checked out before the commit is made.
- **Found by:** both
- **Checked:** read, not run

#### Close with Rebase: a commit that cannot land on the base

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** when the commit is made on the feature branch and the base cannot be fast-forwarded to it, the close prints "Commit created on … but local … could not fast-forward to it" with the command that lands it (`cmd/mergeflow/strategies.go:153-161`) and ends without an error (`cmd/issue/close.go:365-371`). The branch is not recorded as merged; there is no tracker step, no worktree removal, no branch deletion and no push proposal. An approved review is marked closed (`cmd/issue/close.go:284-290`).
- **Intent:** the comments say the commit is kept, awaiting its manual fast-forward (`cmd/mergeflow/strategies.go:70-75`, `cmd/issue/close.go:205-207`, `cmd/issue/close.go:366-367`).
- **Hint:** page side, describe this ending and what is left to do by hand.
- **Found by:** the Claude reader
- **Checked:** read, not run

#### Close: leaving the commit form after the confirmation

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** the commit form opens once the merge is staged. Leaving it, or a commit that fails, undoes the merge for Rebase (the feature branch is reset to its tip, `cmd/mergeflow/strategies.go:123-137`) and for Classic (`git merge --abort`, `cmd/mergeflow/strategies.go:196-210`). For Squash the staged changes stay on the base, which is checked out (`git/merge.go:61-65`), unless the close created the branch from the remote (`cmd/mergeflow/strategies.go:49-63`).
- **Intent:** the comment of `squash` says the staged changes "are left in place for inspection" (`cmd/mergeflow/strategies.go:25-27`).
- **Hint:** page side, say what each strategy leaves when the form is left.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge with Rebase: a commit that cannot land on the current branch

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** when the Rebase commit is made on the source and the current branch cannot be fast-forwarded to it, the merge prints "Commit landed on …; fast-forward … into it manually." and ends without an error: no offer to remove the worktree or to delete the source, no push proposal (`cmd/branch/merge.go:280-286`).
- **Intent:** the comments say the source is kept because the commit lives only on it (`cmd/branch/merge.go:229-231`, `cmd/branch/merge.go:281`).
- **Hint:** page side, describe this ending.
- **Found by:** the Critic
- **Checked:** read, not run

### website/docs/workflows/pruning.md

#### prune-tracker: a record already `merged` is rewritten to `closed`

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** the candidates are matched against the records of every status, not only those in progress (`cmd/branch/prune_tracker.go:284-292`); a tracked candidate whose action succeeded or was skipped gets a `closed` status whatever status it had (`cmd/branch/prune_tracker.go:172-178`), and the fold applies a `set_status` op on top of any status, `merged` included (`branch/record.go:149-157`).
- **Intent:** nothing in the repository says whether a record already `merged` is meant to become `closed`.
- **Hint:** page side, say that the status recorded replaces the one the branch had, `merged` included. Code side, record `closed` only for a branch in progress.
- **Found by:** both
- **Checked:** read, not run

## Workflow logic

### README.md

#### Issue start: what is asked, and the record that is pushed

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** `git zf issue start <id>` fetches the issues first (`cmd/issueflow/start.go:615`). Without `--parent` it asks for the base branch when the clone knows more than one branch (`cmd/issueflow/start.go:134-146`). It asks whether to create a worktree instead of a branch unless `[branch] use-worktree` is set (`cmd/issueflow/start.go:311-321`). When the branch name exists already it asks whether to check it out, to make a variant or to stop (`cmd/issueflow/start.go:343-350`, `cmd/issueflow/start_prompter.go:164-211`). It asks for a confirmation before it creates the branch or the worktree (`cmd/issueflow/start.go:399-409`, `cmd/issueflow/start.go:432-441`). A worktree inside the repository has its directory added to `.git/info/exclude` and its submodules initialized (`git/worktree.go:15-36`). Then, with no question, the branch is recorded under `refs/zf/branches/` and the record is pushed (`cmd/issueflow/start.go:372-380`); for a tracker issue a status update is proposed (`cmd/issueflow/start.go:382-388`).
- **Intent:** the code side is described by the command's own help: the branch is recorded "and pushed, so every clone sees it" (`cmd/issue/start.go:20-22`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the start asks for the base, the worktree and a confirmation, and that it pushes a record of the branch.
- **Found by:** both
- **Checked:** read, not run

#### Review request: the branches offered, the refusal, the pushes

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** `git zf review request` fetches the branch records and syncs the reviews (`cmd/review/request.go:46`, `cmd/review/request.go:57-59`), then offers only the branches in progress that exist in this clone and whose issue has no review awaiting a decision (`cmd/review/request.go:48-73`, `cmd/issueflow/closecandidates.go:33-36`). With none it prints "No in-progress branches to submit for review." and ends (`cmd/review/request.go:75-80`). An issue already in review is refused (`cmd/review/request.go:113-116`). The request records the branch and its tip and is pushed with no question (`cmd/review/request.go:118-139`). A push of the branch itself is then proposed (`cmd/review/request.go:160`, `cmd/review/deps.go:334-347`), and for an issue that came from a tracker a status update (`cmd/review/request.go:94`, `cmd/review/tracker.go:19-23`).
- **Intent:** the code side is described by the command's own help: "The review record is pushed (--push / --no-push skip the proposal), and when the issue came from a tracker a status update is proposed" (`cmd/review/request.go:29-30`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say which branches can be submitted and what is pushed.
- **Found by:** both
- **Checked:** read, not run

#### Issue close: stops on the state of the remote

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the close fetches the remote before anything is asked and stops when the remote does not answer (`cmd/issue/close.go:211-219`). A branch in progress that exists on the remote only is created locally at the fetched tip, and removed again when the close ends before the merge (`cmd/issue/close.go:234-263`). When the remote branch holds commits the local one lacks, the close stops: after offering to take them when that can be done without a conflict, whatever the answer (`cmd/issue/close_remote.go:38-40`, `cmd/issue/close_remote.go:75-95`), and with no offer when the remote branch was rewritten or the merge of the two would conflict (`cmd/issue/close_remote.go:55-69`).
- **Intent:** the code side is deliberate: "When it cannot be reached the close stops, whatever the strategy: the remote branch may hold commits this clone never saw" (`cmd/issue/close.go:211-213`), and "What came in has to be looked at, and reviewed, before a close merges it" (`cmd/issue/close_remote.go:25-26`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the close needs the remote and stops when the remote branch moved.
- **Found by:** both
- **Checked:** read, not run

#### Issue close: gated by the review of the branch

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the reviews are synced first (`cmd/issue/close.go:540-544`). For the branch a review covers, the close is refused while the review awaits a decision (`cmd/issue/close.go:586-590`) or changes were requested (`cmd/issue/close.go:592-596`). After an approval it merges only when the tip of the branch is the approved commit (`cmd/issue/close.go:598-610`), and with `[review] require-signed` only when an approval of that commit carries a signature git trusts (`cmd/issue/close.go:603-607`, `cmd/issue/close.go:894-910`). Another variant of the issue is not gated (`cmd/issue/close.go:576-583`). The review is marked closed once the merge has landed (`cmd/issue/close.go:283-290`, `cmd/issue/close.go:612-620`).
- **Intent:** the code side is described by the help of `review request`: "git zf issue close merges it only when its tip is the commit approved" (`cmd/review/request.go:22-23`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that a branch under review is merged only once approved, at the approved commit.
- **Found by:** both
- **Checked:** read, not run

#### Issue close: refused while sub-tasks are open

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the close of an issue that has sub-tasks is refused while a branch of one of them is not merged: "issue … has open sub-tasks: … — close all sub-tasks before closing the parent" (`cmd/issue/close.go:332-339`, `cmd/issue/close.go:408-428`). The check runs after the merge target is chosen (`cmd/issue/close.go:326-334`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that a parent issue closes after its sub-tasks.
- **Found by:** both
- **Checked:** read, not run

#### Issue close: a conflict stops it before the strategy is asked

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** before the strategy is asked, the merge is tried without touching the working tree (`cmd/mergeflow/mergeflow.go:98-101`); with conflicts the close prints "Conflicts detected:" and the files, and ends on an error (`cmd/mergeflow/strategies.go:278-294`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that a branch that conflicts with the base is not merged.
- **Found by:** the Critic
- **Checked:** read, not run

#### Issue close: what is asked and done around the merge

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** without an ID the close asks which branch in progress to close (`cmd/issue/close.go:714`), and without `--base` which branch to merge into when there is more than one candidate (`cmd/issue/close.go:458-473`). After the strategy it asks for a confirmation (`cmd/mergeflow/mergeflow.go:107-113`), and a local merge opens the commit form (`cmd/mergeflow/strategies.go:67`, `cmd/mergeflow/strategies.go:149`, `cmd/mergeflow/strategies.go:216`). Once the merge has landed, with no question, the branch is recorded as merged and the record pushed (`cmd/issue/close.go:755-759`), and the repository issue of the branch is closed and pushed, or with the mirror on left to the reconcile when it was born in the tracker (`cmd/issue/close.go:773-814`, `cmd/issue/record.go:247-262`). Then it asks for the tracker status of a tracker issue (`cmd/issue/close.go:780-794`), whether to remove the worktree of the branch (`cmd/issue/close.go:386-392`), whether to delete the branch, locally and on the remote (`cmd/issue/close.go:842-870`), and whether to push the base (`cmd/issue/close.go:405`, `cmd/issue/close.go:876-889`).
- **Intent:** the code side is described by the command's own help: "record the branch as merged, update the remote tracker, then optionally delete the local branch" (`cmd/issue/close.go:154-156`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that a close also records the merge, closes the issue and offers to delete the branch and to push the base.
- **Found by:** the Critic
- **Checked:** read, not run

#### Issue close: a branch with an open pull request is merged by the forge

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** when the branch has an open pull request on the forge, the close does not merge locally: no target is asked, the base of the pull request is the target (`cmd/issue/close.go:292-316`). A `--base` that names another branch is refused (`cmd/issue/close.go:300-302`), and so is a branch whose tip is not the one on the remote (`cmd/issue/close.go:303-305`, `cmd/issueflow/forge.go:43-68`). After the strategy and the confirmation the forge merges, with no commit form (`cmd/mergeflow/mergeflow.go:147-158`, `cmd/mergeflow/forge.go:44-52`), then the local base is fetched and fast-forwarded (`cmd/mergeflow/forge.go:54-72`).
- **Intent:** the page says in its paragraph on the trackers that git-zf merges pull requests on GitHub and Forgejo, without naming `git zf issue close`; nothing in the repository says whether the page is meant to say more.
- **Hint:** page side, say that `git zf issue close` is the command that merges the pull request, and what it requires.
- **Found by:** the Critic
- **Checked:** read, not run

### website/docs/workflows/close-an-issue.md

#### Close: the confirmation comes before the commit form

- **Kind:** disagreement
- **Page** (line 34): "**Pick a merge strategy**, Rebase (the default), Squash or Classic, and compose the final commit in the commitizen form…", as step 3, before "**Confirm.**", step 4 (line 38).
- **Code:** the confirmation ("Merge … into …?") is asked right after the strategy picker (`cmd/mergeflow/mergeflow.go:103-113`). The commit form opens after it, once the strategy has staged the merge (`cmd/mergeflow/strategies.go:67`, `cmd/mergeflow/strategies.go:149`, `cmd/mergeflow/strategies.go:216`), and the commit follows the form with no other question (`cmd/mergeflow/strategies.go:302-309`). A pull request merged by the forge has no commit form (`cmd/mergeflow/mergeflow.go:147-158`).
- **They differ when:** any close. A no at the confirmation ends the close before a form is shown, and the form is the last thing asked before the commit.
- **Intent:** the package comment gives the order "dry-run → pick strategy → confirm → execute" (`cmd/mergeflow/mergeflow.go:1-6`), and `ComposeMessage` is documented as running after the strategy staged its changes (`cmd/issue/close_prompter.go:38-40`).
- **Hint:** page side, put the confirmation before the commit form.
- **Found by:** both
- **Checked:** read, not run

#### Close: the tracker status picker depends on the branch, not on the configuration

- **Kind:** disagreement
- **Page** (line 41): "5. **Tracker status** picker, if a tracker is configured, or skip."
- **Code:** the picker opens only when the chain of the branch records a tracker type (`cmd/issue/close.go:763`, `cmd/issue/close.go:780-794`). A start writes one for an issue listed by the tracker or imported from it (`cmd/issueflow/start.go:172-176`, `cmd/issueflow/start.go:199-201`, `cmd/issueflow/start.go:367-370`), and none for an issue born in the repository or a typed ID (`cmd/issueflow/start.go:276-282`).
- **They differ when:** a tracker is configured and the branch was started for an issue born in the repository, or with a typed ID: no picker is shown.
- **Intent:** `TestClose_ManualIssue_NoTrackerPrompt` guards against a prompt shown "purely because a tracker was configured" (`cmd/issue/close_e2e_test.go:440-444`). The comment of `PickTrackerStatus` still says "only when a tracker is configured" (`cmd/issue/close_prompter.go:45-47`).
- **Hint:** page side, give the condition: a branch started for an issue that came from the tracker.
- **Found by:** both
- **Checked:** read, not run

#### Close with the mirror on: an issue born in the tracker is not closed by the close

- **Kind:** disagreement
- **Page** (line 39): "An issue stored in the repository is closed there too, and…"
- **Code:** with the issue mirror on, the record of an issue imported from the tracker, or of a tracker-typed branch with no issue ID, is not closed by the close: a reconcile makes it follow the tracker issue (`cmd/issue/close.go:800-810`). Any other record is closed (`cmd/issue/close.go:812-814`).
- **They differ when:** the mirror is on, the issue was born in the tracker, and the status picked leaves the tracker issue open, or the picker is skipped: the issue stays open in the repository.
- **Intent:** the comment says such a record "is never closed directly, so that a status that leaves the issue open (Redmine's "Resolved") is not overridden" (`cmd/issue/close.go:800-805`), and `TestClose_Mirror_TrackerBornKeepsAnOpenStatus` pins it (`cmd/issue/close_mirror_e2e_test.go:145-147`).
- **Hint:** page side, say that with the mirror on an issue born in the tracker follows the status picked.
- **Found by:** both
- **Checked:** read, not run

#### Close with the mirror on: the issue is closed after the tracker status picker

- **Kind:** disagreement
- **Page** (line 39): "An issue stored in the repository is closed there too, and…", in step 4, before "**Tracker status** picker", step 5 (line 41).
- **Code:** without the mirror the record is closed before the picker (`cmd/issue/close.go:775-777`). With the mirror on it is closed after the picker (`cmd/issue/close.go:780-794`, `cmd/issue/close.go:814`).
- **They differ when:** the mirror is on and the chain of the branch holds both a tracker type and the ID of an issue born in the repository. A start alone does not write both (`cmd/issueflow/start.go:199-206`); the code handles the case as that of an exported issue (`cmd/issue/close.go:804-806`).
- **Intent:** the comment says the order without a mirror is kept on purpose: "a Ctrl-C in the picker leaves it closed" (`cmd/issue/close.go:773-774`). Nothing says more about the order with the mirror.
- **Hint:** page side, say that with the mirror on the issue is closed after the status is picked. Code side, close the record before the picker in both cases.
- **Found by:** the Claude reader
- **Checked:** read, not run

#### Close of a parent: an abandoned sub-task blocks it

- **Kind:** disagreement
- **Page** (line 28): "A parent issue with open [sub-tasks](sub-tasks.md) is refused."
- **Code:** a sub-task counts as open when one of its branches is not recorded as `merged` (`cmd/issue/close.go:408-427`). A branch abandoned with `git zf branch close` is recorded as `closed` (`cmd/branch/close.go:68`), and `git zf issue abandon` writes nothing on the branch chain (`cmd/issue/record.go:321-327`): the parent is refused with "has open sub-tasks".
- **They differ when:** a sub-task was abandoned (its branch with `git zf branch close`, its issue with `git zf issue abandon` or not): nothing of it is in progress, and the parent is still refused.
- **Intent:** `TestClose_ParentBlockedByAnOpenSubTask` seeds a sub-task branch recorded as `closed` and expects the refusal, under the comment "A parent is closed only once every branch of every sub-task is merged" (`cmd/issue/close_chain_e2e_test.go:72-86`).
- **Hint:** page side, say that a sub-task blocks its parent until every one of its branches is merged, an abandoned one included.
- **Found by:** the Claude reader
- **Checked:** read, not run

#### Close: what fails after the merge is a warning

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** once the merge commit has landed, a failure to record the branch as merged or to push its chain (`cmd/issue/close.go:755-759`), to close or push the issue (`cmd/issue/record.go:254-260`), to update the tracker (`cmd/issueflow/tracker.go:24-44`), to remove the worktree (`cmd/mergeflow/worktree.go:89-93`) or to delete the branch (`cmd/issue/close.go:860-868`) is a warning. The close goes on and ends with "merged into … and closed" (`cmd/issue/close.go:379-383`, `cmd/issue/close.go:402`).
- **Intent:** the comments say so: "Failures past this point are non-fatal: warn and continue" (`cmd/issue/close.go:379-380`, `cmd/issue/close.go:744-748`).
- **Hint:** page side, say that these steps warn and do not stop the close, so the warnings are to be read.
- **Found by:** both
- **Checked:** read, not run

### website/docs/workflows/pruning.md

#### prune-tracker: the action selected by default is safe-delete

- **Kind:** disagreement
- **Page** (line 53): "force-delete (the default)"
- **Code:** in the interactive form the choice of each branch starts on `safe` (`cmd/branch/prune_tracker_prompter.go:56`), the option "safe-delete (git branch -d)" (`cmd/branch/prune_tracker_prompter.go:62-66`).
- **They differ when:** `git zf branch prune-tracker` is run without `--safe-delete`, `--force-delete` or `--skip-delete` and the form is submitted without changing a choice: a branch git refuses to delete safely is kept, not deleted.
- **Intent:** the code side is meant: the comment of the form says `"safe" is pre-selected` (`cmd/branch/prune_tracker_prompter.go:44`), and commit 943b973 ("bench: two planted errors in pruning.md") changed the page from "safe-delete (the default), force-delete or skip" to the present wording.
- **Hint:** page side, name safe-delete as the default.
- **Found by:** both
- **Checked:** read, not run

#### track: a closed branch with a free name is not reopened without a terminal

- **Kind:** disagreement
- **Page** (line 28): "`git zf issue track` on a closed branch reopens it."
- **Code:** when stdin is not a terminal the command passes no prompter (`cmd/review/track.go:44-48`); for a name that is not `<ID>@<type>@<slug>`, `Track` then returns `ErrNotTrackable` before any record is read (`cmd/issueflow/track.go:58-63`) and the command fails with "does not match the git-zf naming convention" (`cmd/review/track.go:69-74`). With a terminal the same branch is reopened (`cmd/issueflow/track.go:221-227`, `cmd/issueflow/track.go:106-118`), and a branch named `<ID>@<type>@<slug>` is reopened in both cases (`cmd/issueflow/track.go:78-89`).
- **They differ when:** the closed branch is recorded under a free name and `git zf issue track` runs with no terminal on stdin. Line 40 ("To undo, check the branch out and run `git zf issue track`") is the same case.
- **Intent:** nothing in the repository says which side is meant for a name a record already binds: one comment says a free-named branch is refused without a terminal because it needs a form (`cmd/review/track.go:44`), another that a name already bound opens no form and is reopened when closed (`cmd/issueflow/track.go:200-202`).
- **Hint:** page side, limit the sentence to a branch named `<ID>@<type>@<slug>` or to a run in a terminal. Code side, look for the record of a free name before refusing it.
- **Found by:** the Critic
- **Checked:** read, not run

#### prune: "merged" is "the local tip is reachable from the base"

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** a local branch is marked `merged` when its tip is an ancestor of the base (`cmd/branch/branch.go:429-438`, `git/git.go:567-576`). A branch in progress with no commit of its own is therefore marked `merged` too (`cmd/branch/review_close.go:64-67`), and a branch merged on the forge by squash or rebase is not detected (`cmd/branch/branch.go:303-305`). A merge check that fails is logged and the branch is passed over (`cmd/branch/branch.go:431-435`).
- **Intent:** the code side is deliberate: the help of the command says that a squash or a rebase on the forge is not detected and sends to `git zf branch close` (`cmd/branch/branch.go:303-305`), and the summary reads "Will mark merged (tip reachable from base)" (`cmd/branch/branch.go:478`).
- **Hint:** page side, say what "merged" tests, and name the two cases: a branch with no commit yet, a squash or rebase merge.
- **Found by:** both
- **Checked:** read, not run

#### prune: a branch that exists only on the remote is never marked merged

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** the merge test runs only for a branch present locally (`cmd/branch/branch.go:429-441`); a branch gone locally and still on the remote is left in progress, merged into the base or not (`cmd/branch/branch.go:443-445`).
- **Intent:** the code side is deliberate: the comment of `classifyPrune` says that merge detection looks at local branches only and why (`cmd/branch/branch.go:410-412`).
- **Hint:** page side, say that only a branch present in the clone is tested for a merge.
- **Found by:** both
- **Checked:** read, not run

#### prune: a review still open on the branch is closed with it

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** after the statuses are recorded, the open review of each branch marked merged or closed is closed (`cmd/branch/branch.go:523`, `cmd/branch/review_close.go:27-62`); a round still in review first gets a reject with the comment "Branch merged outside git-zf" or "Branch closed outside git-zf" (`cmd/branch/review_close.go:14-17`, `cmd/issueflow/reviewed.go:253-257`). The review of a branch marked merged stays open when the commit it covers is not in the base (`cmd/branch/review_close.go:48-53`, `cmd/branch/review_close.go:68-76`).
- **Intent:** the code side is deliberate: the help of the command describes it (`cmd/branch/branch.go:296-301`).
- **Hint:** page side, say that the review of the branch is closed, and how a round in review is recorded.
- **Found by:** both
- **Checked:** read, not run

#### branch close: a review still open on the branch is closed with it

- **Kind:** omission
- **Page:** section "Abandoning one branch"
- **Code:** once the branch is recorded as closed, its open review is closed (`cmd/branch/close.go:75`, `cmd/branch/review_close.go:27-62`); a round still in review first gets a reject with the comment "Branch closed outside git-zf" (`cmd/issueflow/reviewed.go:253-257`).
- **Intent:** the code side is deliberate: the help of the command describes it (`cmd/branch/close.go:24-26`).
- **Hint:** page side, say that the review of the branch is closed with it.
- **Found by:** both
- **Checked:** read, not run

#### branch close: a failed push is only a warning

- **Kind:** omission
- **Page:** section "Abandoning one branch"
- **Code:** when the push of the record fails, the command prints `warning: push branch ref: …` on stderr (`cmd/branch/close.go:71-73`), then still prints "recorded as closed" and ends without an error (`cmd/branch/close.go:77-80`). The page says the command "pushes that record".
- **Intent:** nothing in the repository says whether a failed push is meant to fail the command.
- **Hint:** page side, say that the record is closed locally even when the push fails, and that the warning is the only sign. Code side, end with an error when the push fails.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: "skip" still records the branch as closed

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** the action `skip`, and `--skip-delete` for every candidate, leave the git branch in place and record a tracked branch as `closed` like the two deletions (`cmd/branch/prune_tracker.go:166-178`). The form words it "skip ref delete; only mark closed" (`cmd/branch/prune_tracker_prompter.go:65`).
- **Intent:** the code side is deliberate: the help of the flag reads "never touch refs; only record the status" (`cmd/branch/prune_tracker.go:213`).
- **Hint:** page side, say that skip keeps the git branch and still records it as closed.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: a force-delete git refuses stops the run

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** when the forced deletion of a branch fails, the command returns the error at once and the candidates after it are not handled (`cmd/branch/prune_tracker.go:161-164`); what was recorded for the candidates before it is still pushed, and their reviews closed (`cmd/branch/prune_tracker.go:337-350`).
- **Intent:** the code side is deliberate for the push: its comment says "Whatever was recorded before an error is pushed too" (`cmd/branch/prune_tracker.go:339`). Nothing says whether stopping at the first failure is meant.
- **Hint:** page side, say that a failed force-delete ends the run with the remaining branches untouched. Code side, go on with the next branch as a refused safe-delete does.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: a review still open on a branch recorded as closed is closed with it

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** each branch whose record becomes `closed` is listed with the reason "Branch closed outside git-zf" (`cmd/branch/prune_tracker.go:332`) and its open review is closed after the push (`cmd/branch/prune_tracker.go:346`, `cmd/branch/review_close.go:27-62`).
- **Intent:** the code side is deliberate: the help of the command says it (`cmd/branch/prune_tracker.go:204-205`).
- **Hint:** page side, say that the review of the branch is closed with it.
- **Found by:** both
- **Checked:** read, not run

## Coherence

### README.md

#### Commands: two end on an error instead of asking

- **Kind:** disagreement
- **Page** (line 14): "Every command is interactive by default"
- **Code:** `branch close` takes exactly one argument (`cmd/branch/close.go:15`, `cmd/branch/close.go:29`) and `completion` exactly one, among four shells (`cmd/completion/completion.go:34`, `cmd/completion/completion.go:43-44`): without it the command ends on an argument error and no form opens. `install` and `init` ask nothing (`cmd/install/install.go:27-41`, `cmd/init/init.go:96-143`).
- **They differ when:** `git zf branch close` or `git zf completion` is run without its argument.
- **Intent:** the root command's help words the sentence as "it asks what it needs in a form" (`cmd/root.go:66`). Nothing in the repository says whether these two commands are meant to ask.
- **Hint:** page side, limit the sentence to the commands that ask. Code side, ask for the missing argument in a form.
- **Found by:** both
- **Checked:** read, not run

#### Prompts: several have no flag

- **Kind:** disagreement
- **Page** (line 14): "every prompt has a flag"
- **Code:** `issue close` has `--base`, `--push` and `--no-push` only (`cmd/issue/close.go:175-178`) and always asks the merge strategy, then a confirmation (`cmd/mergeflow/mergeflow.go:103-107`). `issue start` has `--variant` and `--parent` only (`cmd/issue/start.go:26-30`) and always asks "Create branch … based on …?" or the same for a worktree (`cmd/issueflow/start.go:399-400`, `cmd/issueflow/start.go:432-433`). `commit` has no flag for the fields of its message form (`cmd/commit/commit.go:68-80`). `review request` takes no argument and has the push flags only (`cmd/review/request.go:31`, `cmd/review/request.go:38`), and asks which branch to submit (`cmd/review/request.go:82-83`). `branch pr` refuses `--yes` (`cmd/branch/pr.go:62`, `cmd/branch/pr.go:94-95`).
- **They differ when:** one of these commands is run with every flag it has: the strategy picker, the confirmations, the message form and the branch picker still open.
- **Intent:** the root command's help says "Passing a flag skips the matching prompt" (`cmd/root.go:67`), and the help of `commit` the narrower "Every option has a flag" (`cmd/commit/commit.go:41`). Nothing in the repository says whether the prompts above are meant to get a flag.
- **Hint:** page side, say which prompts a flag answers. Code side, give a flag to each prompt that has none.
- **Found by:** both
- **Checked:** read, not run

#### Fresh clone: the issues are not listed after git fetch alone

- **Kind:** disagreement
- **Page** (lines 24-25): "A fresh clone sees the whole backlog after `git fetch`"
- **Code:** a plain `git fetch` brings `refs/zf/*` only once `git zf init` has added the refspecs (`cmd/init/init.go:133`, `git/chain_ref_sync.go:494-502`), and it writes the tracking refs `refs/remotes/<remote>/zf/…`, never the local ones (`git/chain_ref.go:43-47`). The issue list and the home screen read the local `refs/zf/issues/*` alone (`issue/repo.go:168-169`, `git/chain_ref.go:354-357`, `cmd/home_data.go:65`), and the list neither fetches nor reconciles (`cmd/issueflow/rows.go:73-76`). A local ref is created by a reconcile (`git/chain_ref_sync.go:186-190`), which `issue sync`, `r` on the home screen and the commands that fetch the issues run (`issue/repo.go:272-288`, `cmd/home_data.go:192`). With no row the list prints "No issues found. `git zf issue sync` pulls them from the remote and the tracker," (`cmd/issue/list.go:228-232`).
- **They differ when:** a fresh clone runs `git fetch`, with or without `git zf init` before it, then `git zf issue list` or `git zf`, with no `git zf issue sync` and no `r` in between.
- **Intent:** the code side is deliberate: the comment of `ListRows` says a listing is local work and that `issue sync` fetches (`cmd/issueflow/rows.go:73-76`), and the comment of `FetchChains` says a chain that a plain `git fetch` brought stays in the tracking refs until a git-zf command loads it (`git/chain_ref_sync.go:513-515`).
- **Hint:** page side, say that the backlog shows after `git zf issue sync`, or after `r` on the home screen.
- **Found by:** both
- **Checked:** read, not run

#### Home screen: needs a terminal and a repository

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** without a terminal on stdin `git zf` prints the help and nothing else (`cmd/home.go:76-78`). With a terminal but outside a repository it prints `not a git repository` on stderr, then the help (`cmd/home.go:79-84`).
- **Intent:** the code side is described by the root command's own help (`cmd/root.go:91-92`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say when the home screen does not open.
- **Found by:** both
- **Checked:** read, not run

#### Home screen: shown again after each command

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the home screen is shown again after each command, until `q` (`cmd/home.go:86-108`). `r` fetches the remote, then the issue, branch and review records, with one warning line when the remote does not answer (`cmd/home_data.go:173-201`). When a command removed the repository of the directory, as a close that removes its worktree does, it prints `this directory is no longer a git repository` and ends (`cmd/home.go:110-116`).
- **Intent:** the code side is described by the root command's own help (`cmd/root.go:76-82`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the commands return to the home screen and what `r` does.
- **Found by:** the Critic
- **Checked:** read, not run

#### Issue start: without an ID, or with an unknown one

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** `git zf issue start` without an ID creates no branch: it opens the issue list, where `s` starts the issue under the cursor (`cmd/issue/start.go:43-47`), and the list is printed when stdin is not a terminal (`cmd/issue/list.go:94-96`). With an ID that neither the repository nor the tracker knows, the manual form opens with the ID filled in (`cmd/issueflow/start.go:622-629`).
- **Intent:** the code side is described by the command's own help: "Without <id> the issue list opens" (`cmd/issue/start.go:19-20`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the command takes the ID of the issue, and what it does without one.
- **Found by:** both
- **Checked:** read, not run

#### Commit: an options page follows the message form

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** after the message fields the form shows a page of commit options, among them stage all, stage untracked, amend, skip hooks, sign-off and allow empty (`commit/form.go:514-515`, `tui/commit.go:123-144`). The page is skipped with `-y`, or when one of those options is given as a flag (`cmd/commit/commit.go:92-102`, `commit/form.go:507-508`).
- **Intent:** the code side is described by the command's own help (`cmd/commit/commit.go:39-43`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, name the options page.
- **Found by:** the Critic
- **Checked:** read, not run

#### Commit: a push is proposed, then a pull request

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** after the commit a push of the current branch is proposed (`cmd/commit/commit.go:173`, `cmd/commit/commit.go:256-279`): one question, unless `--push`, `--no-push`, `-y` or `[push] propose` answers it (`cmd/pushflow/pushflow.go:89-102`, `cmd/pushflow/pushflow.go:146-155`), and nothing without a remote or with nothing to push (`cmd/pushflow/pushflow.go:67-79`). After a push of a branch that is not the base, with a tracker type configured, a pull request may be offered (`cmd/pushflow/pushflow.go:112-116`, `cmd/commit/pullrequest.go:37-59`).
- **Intent:** the code side is described by the command's own help (`cmd/commit/commit.go:60-61`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the commit ends on a push proposal.
- **Found by:** both
- **Checked:** read, not run

#### Commit: --issue and the recall of past messages

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** on a branch that belongs to no issue, `--issue <id>` makes this commit and the next ones on the branch refer to that issue: the ID is written to the clone's git config, key `branch.<name>.zf-issue`, once the form is submitted (`cmd/commit/commit.go:163-167`, `cmd/commit/commit.go:243-252`, `git/branch_issue.go:49-51`). It is refused on a detached HEAD, for an invalid ID and on a branch that already belongs to an issue (`cmd/commit/commit.go:199-222`). `ctrl+r` in the form opens the past messages (`tui/runner.go:74`, `commit/form.go:242-244`), kept in the file `git-zf-history.jsonl` of the git directory, the last 100 (`commit/history.go:18-22`, `commit/history.go:46-60`).
- **Intent:** the code side is described, for `--issue`, by the command's own help (`cmd/commit/commit.go:49-53`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that a plain branch can be tied to an issue with `--issue`, and that the form recalls past messages.
- **Found by:** the Critic
- **Checked:** read, not run

#### Commit: how ctrl+g runs the command and what a failure does

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the `ai-cmd` line is split into arguments and run without a shell (`config/config.go:66-82`, `commit/ai.go:187-198`), in the root of the working tree, with the instruction, the answers of the form and the diff on its stdin (`commit/ai.go:153`, `commit/ai.go:198-199`). An empty diff, a failure of the command or a ctrl+c during the wait costs one line `warning: ai: …`, and the form reopens with the answers it had (`commit/ai.go:96-109`, `commit/ai.go:145-151`). A value of the answer replaces the form's only when the field takes it (`commit/ai.go:530-562`). Nothing is committed until the form is submitted (`commit/form.go:229-234`).
- **Intent:** the code side is described in part by the command's own help: "What the form already holds is kept, and nothing is committed until the form is submitted" (`cmd/commit/commit.go:55-58`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that the command is run without a shell and that a failure leaves the form as it was.
- **Found by:** the Critic
- **Checked:** read, not run

#### Split: when the terminal is not split

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** each screen takes the whole terminal when one of the two parts would have fewer than 10 rows, or when stdin, stdout or stderr is not a terminal (`tui/split.go:11-13`, `tui/split.go:25-32`, `tui/session.go:57-65`, `tui/session.go:143-153`, `tui/session.go:166-171`). When git-zf ends, its part is removed and the output moves to the top of the terminal (`tui/split.go:63-68`, `tui/session.go:97-99`).
- **Intent:** the root command's help says "On quit that output is left at the top" (`cmd/root.go:86-87`). Nothing says whether the page is meant to cover the rest.
- **Hint:** page side, say that a small terminal is not split.
- **Found by:** both
- **Checked:** read, not run

#### [ui] size: accepted from 20 to 80 only

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** `size` is the percentage of the rows git-zf takes, 50 by default (`config/default.toml:133-135`). A value under 20 or over 80 is a configuration error, whatever `split` holds (`config/ui.go:7-10`, `config/ui.go:22-28`, `config/config.go:252-254`), and the root command is then not built: no command runs (`cmd/root.go:56-58`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, give the range of `size`.
- **Found by:** both
- **Checked:** read, not run

#### Split: git's pager is turned off

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** when the split first opens, `GIT_PAGER` is set to `cat` for the rest of the process (`tui/session.go:72-76`, `tui/session.go:174-179`): the git commands git-zf runs afterwards page nothing.
- **Intent:** the code side is deliberate: "A pager would draw on the whole terminal from inside the band" (`tui/session.go:73`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that git's output is not paged in the split terminal.
- **Found by:** both
- **Checked:** read, not run

#### Trackers: conditions the page does not give

- **Kind:** omission
- **Page:** section "Git-ZF - Git Zen workFlow"
- **Code:** the listing holds the open issues only, pull requests left out (`tracker/redmine/redmine.go:104-115`, `tracker/github/github.go:83`, `tracker/github/github.go:96`, `tracker/forgejo/forgejo.go:353-354`). The mirror needs `mirror = true`, a tracker type and exactly one project (`config/config.go:161-164`). On GitHub and Forgejo/Gitea the statuses are `open` and `closed` (`tracker/github/github.go:270-273`, `tracker/forgejo/forgejo.go:455-458`), and a status update needs exactly one configured project (`tracker/github/github.go:275-283`, `tracker/github/github.go:298-302`, `tracker/forgejo/forgejo.go:460-468`, `tracker/forgejo/forgejo.go:482-486`). The type `gitea` uses the Forgejo adapter, pull requests included (`tracker/forgejo/init.go:5-13`, `tracker/forgejo/pullrequest.go:14-15`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that only open issues are listed and that the mirror takes one project.
- **Found by:** the Critic
- **Checked:** read, not run

#### Install: a git-zf already there is replaced

- **Kind:** omission
- **Page:** section "Install"
- **Code:** `install` writes the binary as `git-zf` in git's exec path, mode 0755, and replaces a file of that name with no question (`cmd/install/install.go:45-64`). The name is the same on every system, with no `.exe` suffix (`config/config.go:19-20`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that the command replaces an installed `git-zf`.
- **Found by:** the Critic
- **Checked:** read, not run

#### make install: one more warning, and the version built in

- **Kind:** omission
- **Page:** section "Install"
- **Code:** beside the warnings about another `git-zf` that would run first, in git's exec path or on `PATH` (`Makefile:15-20`, `Makefile:24-25`), `make install` warns when no `git-zf` is found on `PATH` (`Makefile:21-23`). The version built in is the exact git tag of the checkout, `dev` when there is none (`Makefile:1`, `Makefile:5`, `Makefile:12`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that a build from an untagged commit carries the version `dev`.
- **Found by:** the Critic
- **Checked:** read, not run

#### git zf init: only the remotes that exist are configured

- **Kind:** omission
- **Page:** section "Install"
- **Code:** `init` adds the fetch refspecs to each remote the repository has when it runs, and prints one line per remote (`git/chain_ref_sync.go:482-503`, `cmd/init/init.go:133-140`). With no remote it adds nothing and prints nothing, and a remote added later has no refspec: a plain `git fetch` from it does not bring the records. Outside a repository it fails (`cmd/init/init.go:97-104`).
- **Intent:** nothing in the repository says whether the page is meant to cover it.
- **Hint:** page side, say that `git zf init` is run again after a remote is added. Code side, say so when the repository has no remote.
- **Found by:** both
- **Checked:** read, not run

#### git zf init: what it deletes and reports

- **Kind:** omission
- **Page:** section "Install"
- **Code:** `init` deletes a `pre-push`, `pre-commit` or `pre-rebase` hook file that still holds, unchanged, the script an older `git zf init` installed, and says so (`cmd/init/init.go:62-65`, `cmd/init/init.go:116-120`, `cmd/init/init.go:148-172`). A hook of the user's that calls `git zf review guard` is left alone, with a note (`cmd/init/init.go:156-163`). It deletes the tracking refs of an older layout, `refs/zf/remote/*` (`git/chain_ref_sync.go:477-480`), and says that a `git-zf.db` file left in the git directory is no longer used (`cmd/init/init.go:122-131`). Its help asks for one run per submodule too (`cmd/init/init.go:90-91`).
- **Intent:** the code side is described, for the hooks, by the command's own help (`cmd/init/init.go:83-88`). Nothing says whether the page is meant to cover it.
- **Hint:** page side, say that `git zf init` removes the hooks of an older version, and that a submodule needs its own run.
- **Found by:** both
- **Checked:** read, not run

### website/docs/workflows/close-an-issue.md

#### Review list does not show a request for changes

- **Kind:** disagreement
- **Page** (line 112): "(wait for the decision, `git zf review list` shows it)"
- **Code:** `git zf review list` prints the open reviews whose status is `in_review` or `approved` and skips the others (`cmd/review/list.go:38-44`); with none left it prints "No issues currently in review." (`cmd/review/list.go:46-48`).
- **They differ when:** the reviewer requested changes: the issue is no longer listed, and the decision is not shown.
- **Intent:** the help of the command says it prints every open review, "in_review" or "approved" (`cmd/review/list.go:14-17`): the list is meant to hold those two.
- **Hint:** page side, say that a review with changes requested leaves the list, or name another way to read the decision.
- **Found by:** the Critic
- **Checked:** read, not run

#### The branch is materialized from the configured remote, not from `origin`

- **Kind:** disagreement
- **Page** (line 135): "the branch is materialized from `origin/<branch>`."
- **Code:** the local branch is created from `refs/remotes/<remote>/<branch>` (`cmd/issueflow/closecandidates.go:56-73`, `git/git.go:263-279`), where the remote is the configured one, else the only remote of the clone, else `origin` among several (`git/git.go:115-156`).
- **They differ when:** the remote the clone uses is not named `origin`.
- **Intent:** the page writes `<remote>/<branch>` for the same ref in "When the remote branch moved" (line 57). Code comments say "origin" for the remote in general (`cmd/issueflow/closecandidates.go:53-54`).
- **Hint:** page side, write `<remote>/<branch>` here too.
- **Found by:** both
- **Checked:** read, not run

#### Close: a picker asks for the merge target

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** without `--base`, when more than one branch can be the target, a picker asks for it, the default pre-selected; every local branch but the one being closed is offered (`cmd/issue/close.go:458-473`, `cmd/issue/close.go:481-498`). The picker comes after the review check and before the check of the open sub-tasks (`cmd/issue/close.go:278`, `cmd/issue/close.go:326`, `cmd/issue/close.go:334-339`). A branch with an open pull request gets no picker (`cmd/issue/close.go:310-316`).
- **Intent:** the help of `--base` names it: "default: parent integration branch or base, with an interactive picker" (`cmd/issue/close.go:175-176`).
- **Hint:** page side, mention the picker in step 2 and where it comes.
- **Found by:** both
- **Checked:** read, not run

#### Close: the base when none is configured

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** with no base configured, which is the default (`config/default.toml:72-73`), the base is the default branch of the remote, else `main`, else `master` (`cmd/issueflow/parent.go:24-31`, `git/git.go:478-507`).
- **Intent:** the comment of `ResolveParentBranch` says "the configured base (cfgBase, or DefaultBaseBranch when empty)" (`cmd/issueflow/parent.go:12-14`).
- **Hint:** page side, say what the target is when no base is configured.
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: `--base` is refused in two cases

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** `--base` is refused when it names the branch being closed, and when it is neither a local branch nor a branch of the remote (`cmd/issue/close.go:441-453`, `cmd/issue/close.go:502-522`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, name the two refusals.
- **Found by:** both
- **Checked:** read, not run

#### Close: what an ID may be

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** the ID is a full issue ID, a unique prefix of it of at least 4 characters, the number of the tracker issue it is mirrored with, or the first segment of a branch name (`issue/repo.go:204-261`, `cmd/issue/close.go:732-742`). A prefix that matches several issues is an error that lists them (`issue/repo.go:249-259`).
- **Intent:** the help of the command gives these forms (`cmd/issue/close.go:160-162`).
- **Hint:** page side, give the forms of the ID and the error of an ambiguous prefix.
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: no branch to close

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** without an ID and with no branch in progress, the close prints "No branches available to close.", or, on a branch that is not an issue branch and holds commits its base lacks, points to `git zf branch merge`. It ends without an error (`cmd/issue/close.go:685-712`).
- **Intent:** the comment calls it a "best-effort nudge" for a user who "almost certainly wants `branch merge`" (`cmd/issue/close.go:686-688`).
- **Hint:** page side, say what is printed when nothing can be closed.
- **Found by:** both
- **Checked:** read, not run

#### Close: no remote, or a branch that is not on it

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** without a remote nothing is fetched and the fetch does not fail (`git/merge.go:201-209`). The remote branch check lets the close go on when the clone has no remote or the branch is not on it (`cmd/issue/close_remote.go:34-40`, `cmd/issueflow/reviewed.go:62-76`).
- **Intent:** the comments say a clone without a remote is local-only and no error (`git/merge.go:192-194`, `cmd/issue/close_remote.go:21-23`).
- **Hint:** page side, add these two cases to the fetch and to the table of "When the remote branch moved".
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: a branch held by a stale worktree entry is refused

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** `git zf issue close` refuses a branch held by a worktree entry whose directory is gone, with a `git worktree prune` hint, before the remote check (`cmd/issue/close.go:268-271`, `cmd/mergeflow/worktree.go:34-38`). The page says it of `git zf branch merge` alone (line 181).
- **Intent:** the comment of `SourceTree` names both commands and says the refusal comes "before anything is touched" (`cmd/mergeflow/worktree.go:16-25`).
- **Hint:** page side, say it of the close too.
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: Rebase and Classic refuse uncommitted modifications

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** after the confirmation, Rebase and Classic refuse a working tree with modified or staged tracked files (`cmd/mergeflow/strategies.go:225-233`, `git/git.go:207-214`): the tree of the branch for Rebase, the main checkout for Classic (`cmd/mergeflow/strategies.go:83`, `cmd/mergeflow/strategies.go:171`). For a Rebase whose branch is in a linked worktree the main checkout must be clean too (`cmd/mergeflow/strategies.go:88-99`). Squash has no such check (`cmd/mergeflow/strategies.go:28-47`).
- **Intent:** the comment of `rebasePreflight` lists the check (`cmd/mergeflow/strategies.go:219-223`).
- **Hint:** page side, name the refusal and the strategies it applies to.
- **Found by:** both
- **Checked:** read, not run

#### Close: Rebase and Classic fetch again and refuse a branch with nothing to merge

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** after the confirmation, Rebase and Classic fetch the remote again, and a fetch that fails stops them (`cmd/mergeflow/strategies.go:245-250`). They refuse a branch that has no commit ahead of the remote base, with "has no commits ahead of …" (`cmd/mergeflow/strategies.go:252-265`), then run the conflict dry-run against the remote base (`cmd/mergeflow/strategies.go:267-269`).
- **Intent:** the comment of `rebasePreflight` lists these checks (`cmd/mergeflow/strategies.go:219-223`).
- **Hint:** page side, name the refusal.
- **Found by:** both
- **Checked:** read, not run

#### Close: the local base against its remote branch

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** Rebase refuses when the local base holds commits its remote branch lacks, with the push to run first (`cmd/mergeflow/strategies.go:101-115`). Classic refuses when the local base cannot be fast-forwarded to its remote branch (`cmd/mergeflow/strategies.go:176-180`). Squash fast-forwards the local base when it can and goes on when it cannot (`cmd/mergeflow/strategies.go:34-38`).
- **Intent:** the comment says the rebased commit "could never fast-forward" onto such a base: "refuse before anything is committed" (`cmd/mergeflow/strategies.go:101-103`).
- **Hint:** page side, say what each strategy does with a local base that is not at its remote branch.
- **Found by:** both
- **Checked:** read, not run

#### Close: a no at the confirmation

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** a no at the confirmation prints "Aborted." and ends the close without an error; nothing was merged (`cmd/mergeflow/mergeflow.go:107-113`, `cmd/issue/close.go:373-377`).
- **Intent:** the comment of `ConfirmMerge` says so (`cmd/issue/close_prompter.go:34-36`).
- **Hint:** page side, say what a no does.
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: the main checkout is left on the base branch

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** Squash and Classic check the base out in the main checkout (`git/merge.go:61`, `git/merge.go:125`), and Rebase does for its fast-forward (`cmd/mergeflow/strategies.go:153`, `git/merge.go:155-158`). Nothing switches back after the merge (`cmd/issue/close.go:379-405`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, say on which branch the main checkout ends.
- **Found by:** the Claude reader
- **Checked:** read, not run

#### Close: the submodules that moved are updated

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** after the merge, the submodules whose recorded commit moved are updated, in the main checkout and in the worktree of the branch (`cmd/mergeflow/mergeflow.go:115-145`, `cmd/mergeflow/mergeflow.go:180`, `git/worktree.go:62-85`).
- **Intent:** the comment says a merge otherwise leaves the checkout of a submodule behind, shown by `git status` "as a modification nobody made" (`git/worktree.go:62-66`).
- **Hint:** page side, mention the update.
- **Found by:** both
- **Checked:** read, not run

#### Close: the worktree removal is a question

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** the removal is asked, yes by default (`cmd/mergeflow/huh_prompter.go:106-113`, `tui/issue.go:1070-1071`). A no prints "Worktree … kept." and keeps it (`cmd/mergeflow/worktree.go:75-83`).
- **Intent:** the comment gives the reason for the default: "the branch is merged, the directory is disposable" (`tui/issue.go:1067-1069`).
- **Hint:** page side, say that the removal is asked and what its default is.
- **Found by:** both
- **Checked:** read, not run

#### Close: a worktree that holds submodules

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** git refuses to remove a worktree that holds submodules. The close then checks it itself: with a modified or untracked file, or a submodule commit that is on no remote, the worktree is left in place (`git/worktree.go:232-252`) and the hint does not name `--force` (`cmd/mergeflow/worktree.go:109-116`). Otherwise it is removed with `git worktree remove --force` (`git/worktree.go:202-210`).
- **Intent:** the comments say `--force` would delete the only copy of the submodules' work (`git/worktree.go:193-201`, `cmd/mergeflow/worktree.go:106-108`).
- **Hint:** page side, add the submodule commits to what keeps a worktree, and say that `--force` is used for a worktree with submodules that holds no work.
- **Found by:** both
- **Checked:** read, not run

#### Close: the branch deletion is a question, no by default

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** "Delete branch … locally and on the remote?" is asked, no by default (`cmd/mergeflow/huh_prompter.go:116-123`, `tui/issue.go:1059-1066`). A no keeps the branch on both sides (`cmd/issue/close.go:842-850`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, say that the deletion is asked and what its default is.
- **Found by:** both
- **Checked:** read, not run

#### Close: the push proposal and its two options

- **Kind:** omission
- **Page:** section "Merge and close"
- **Code:** the proposal is for the merge target (`cmd/issue/close.go:876-889`), with yes as the default answer (`cmd/pushflow/confirm.go:12-19`). `--no-push` or `[push] propose = false` skips it; `--push` pushes without a question, even with the setting off (`cmd/pushflow/pushflow.go:146-155`, `cmd/cmdutil/pushflags.go:10-14`). The two options together are an error, returned when the proposal is reached, after the merge (`cmd/pushflow/pushflow.go:147-149`, `cmd/issue/close.go:880-883`). The proposal is skipped without a word when there is no remote, nothing to push, or a remote that does not answer (`cmd/pushflow/pushflow.go:62-79`).
- **Intent:** the help of the command names the options: "--base, --push and --no-push apply with or without <id>" (`cmd/issue/close.go:169-170`).
- **Hint:** page side, name the branch pushed, the two options and the silent skips.
- **Found by:** both
- **Checked:** read, not run

#### Remote branch moved: the fast-forward is yes by default

- **Kind:** omission
- **Page:** section "When the remote branch moved"
- **Code:** the offer to fast-forward a branch that is behind has yes as its default answer; only the merge of a diverged branch defaults to no (`cmd/issue/close_prompter.go:116-118`).
- **Intent:** the comment says the default is no for a merge because git cannot tell a rewrite from work done in two places (`cmd/issue/close_prompter.go:116-117`).
- **Hint:** page side, give the default of the fast-forward beside the one of the merge.
- **Found by:** the Critic
- **Checked:** read, not run

#### Remote branch moved: a yes may switch the main checkout to the branch

- **Kind:** omission
- **Page:** section "When the remote branch moved"
- **Code:** when no working tree has the branch checked out, the fast-forward or the merge runs in the main checkout (`cmd/issue/close.go:274`), which is switched to the branch and left on it (`cmd/issue/close_remote.go:134-141`, `git/merge.go:155-158`, `git/merge.go:281-284`).
- **Intent:** the comment says the tree is "the main one when no worktree does" (`cmd/issue/close_remote.go:28-29`).
- **Hint:** page side, say where the fast-forward or the merge runs when the branch is checked out nowhere, and what it leaves checked out.
- **Found by:** both
- **Checked:** read, not run

#### Remote branch moved: a merge that fails is aborted

- **Kind:** omission
- **Page:** section "When the remote branch moved"
- **Code:** on yes, a merge of the remote branch that fails is undone with `git merge --abort` and the close stops with git's error (`cmd/issue/close_remote.go:141-145`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, mention it.
- **Found by:** both
- **Checked:** read, not run

#### Remote branch moved: a rewrite is looked for in 50 reflog entries

- **Kind:** omission
- **Page:** section "When the remote branch moved"
- **Code:** the close reads at most the 50 latest entries of the reflog of the remote-tracking branch (`cmd/issueflow/reviewed.go:103-104`, `cmd/issueflow/reviewed.go:117-118`). A rewrite further back is not seen, and the branch is handled as a diverged one.
- **Intent:** the bound is a stated simplification: "batch with rev-list if a tracking ref's reflog ever gets long enough to matter" (`cmd/issueflow/reviewed.go:115-116`).
- **Hint:** page side, add the bound to the conditions under which a rewrite is seen.
- **Found by:** the Critic
- **Checked:** read, not run

#### Close: a review or a parent written in the old format is refused

- **Kind:** omission
- **Page:** section "The review at close"
- **Code:** a review written by an older git-zf refuses the close, with the command that restarts it and the one that drops it (`cmd/issue/close.go:547-559`). A parent issue tracked in the old format refuses it too, with a pointer to `git zf issue track` (`cmd/issueflow/parent.go:41-46`).
- **Intent:** the comments say neither is read as absent: the old review "may be a review in progress" (`cmd/issue/close.go:549`), and falling back to the base "would silently change the merge target" (`cmd/issueflow/parent.go:21-22`).
- **Hint:** page side, mention the two refusals and their way out.
- **Found by:** both
- **Checked:** read, not run

#### Close: a branch materialized from the remote is removed when the close does not merge

- **Kind:** omission
- **Page:** section "The review at close"
- **Code:** a local branch the close created from the remote is deleted again when the close ends before the merge commit lands, and "Rolled back: materialized branch … removed" is printed (`cmd/issue/close.go:243-263`).
- **Intent:** the comment says an aborted close "leaves the clone exactly as it found it" (`cmd/issue/close.go:243-246`).
- **Hint:** page side, say it where the materialized branch is described.
- **Found by:** both
- **Checked:** read, not run

#### Close through a pull request: what differs from a local close

- **Kind:** omission
- **Page:** section "The review at close"
- **Code:** for a branch with an open pull request, a `--base` that is not the pull request's base is refused (`cmd/issue/close.go:299-302`), the target is the pull request's base with no picker (`cmd/issue/close.go:308-316`), and there is no commit form (`cmd/mergeflow/mergeflow.go:147-158`). The branch must be at the tip of its remote branch: a clone with no remote, a branch that is not pushed, ahead or behind is refused (`cmd/issue/close.go:303-305`, `cmd/issueflow/forge.go:43-72`).
- **Intent:** the page sends the reader to `pull-requests.md` for this path (line 142), which gives the strategy picker, the confirmation and "The branch must be at the remote's tip" (`website/docs/workflows/pull-requests.md:29-32`).
- **Hint:** page side, say in step 2 that `--base` does not override the base of a pull request, here or on the linked page.
- **Found by:** the Critic
- **Checked:** read, not run

#### Abandon: an issue already closed, a repository with no issue

- **Kind:** omission
- **Page:** section "Abandon an issue"
- **Code:** an issue that is already closed gets "Issue … is already closed." and nothing is written (`cmd/issue/record.go:281-285`). Without an ID, a repository with no issue is an error that points to `git zf issue new` (`cmd/issue/record.go:201-203`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, mention the two cases.
- **Found by:** both
- **Checked:** read, not run

#### Abandon: the fetch, the ID and the picker

- **Kind:** omission
- **Page:** section "Abandon an issue"
- **Code:** the issues, then the branch chains, are fetched first; a fetch of the branch chains that fails is a warning (`cmd/issue/record.go:270`, `cmd/issue/record.go:287-293`). The ID is a full ID, a unique prefix of at least 4 characters or the number of the mirrored tracker issue, and an ID that names no issue of the repository is an error (`cmd/issue/record.go:185-189`, `issue/repo.go:204-261`). A picker left with Esc ends without an error (`cmd/issue/record.go:273-276`). A branch chain of the issue that cannot be read stops the abandon (`cmd/issue/record.go:297-304`).
- **Intent:** the comments give the reasons: another clone may have started a branch, and an unreadable chain may hold one in progress (`cmd/issue/record.go:287`, `cmd/issue/record.go:297-298`).
- **Hint:** page side, mention the fetch and the forms of the ID.
- **Found by:** the Critic
- **Checked:** read, not run

#### Issue table: `c` is refused on a row with nothing to merge

- **Kind:** omission
- **Page:** section "Abandon an issue"
- **Code:** `c` on a row whose issue is closed or has no branch in progress shows "… has no branch in progress: nothing to merge (s starts one)" and stays in the table (`tui/issue.go:694-699`, `tui/issue.go:190-202`).
- **Intent:** the comment says "The c key follows the menu's rule: close merges a branch in progress" (`tui/issue.go:694`).
- **Hint:** page side, say when `c` does nothing.
- **Found by:** both
- **Checked:** read, not run

#### Issue table: what disarms `a`, and the table after an action

- **Kind:** omission
- **Page:** section "Abandon an issue"
- **Code:** any key other than `a` disarms a first `a` (`tui/issue.go:505-507`). After `a` or `c` the table opens again; an error is printed first and waits for a key (`cmd/issue/list.go:130-144`, `cmd/issue/list.go:177-200`).
- **Intent:** the comment of the field says "a second a abandons it, any other key disarms" (`tui/issue.go:462-464`).
- **Hint:** page side, mention it.
- **Found by:** the Critic
- **Checked:** read, not run

#### Branch merge: the remote is fetched first

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** the remote and the branch chains are fetched before anything is asked, and the merge stops with "the remote did not answer, nothing was merged" when the fetch fails (`cmd/branch/merge.go:92-94`, `cmd/branch/merge.go:114-135`).
- **Intent:** the help of the command says it: "The remote is fetched first. When it does not answer nothing is merged, whatever the strategy" (`cmd/branch/merge.go:30-32`).
- **Hint:** page side, say it as the page does for the close.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: a source behind its remote branch is refused

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** a local source whose remote branch holds commits it lacks is refused with "the remote branch moved, nothing was merged". The command that takes the commits is printed, and nothing is offered (`cmd/branch/merge.go:137-173`). A remote-only source is not checked (`cmd/branch/merge.go:145-147`).
- **Intent:** the help of the command says such a source "is refused too: take them, then run the merge again" (`cmd/branch/merge.go:31-32`).
- **Hint:** page side, name the refusal, and that there is no offer, unlike the close.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: a detached HEAD, or no other branch

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** on a detached HEAD the merge is refused with "checkout a branch before merging into it" (`cmd/branch/merge.go:87-90`). With no other branch, local or on the remote, it prints "No other branches to merge." and ends without an error (`cmd/branch/merge.go:96-104`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, mention the two cases.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: a branch tracked under a free name is refused while in progress

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** a source whose name is not a git-zf branch name is refused when the branch records hold it as in progress for an issue, with a pointer to `git zf issue close`; once recorded as merged or closed it can be merged (`cmd/branch/merge.go:200-210`). Records that cannot be read stop the merge (`cmd/branch/merge.go:200-202`).
- **Intent:** the comment says the refusal also reads "the chains, for a branch tracked in progress under a free name" (`cmd/branch/merge.go:187-191`).
- **Hint:** page side, say that "issue branches" covers a branch tracked for an issue under any name.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: a source with an open pull request

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** a source with an open pull request is merged by the forge. It is refused when the pull request does not target the current branch, and when the source is not at the tip of its remote branch (`cmd/branch/merge.go:242-259`, `cmd/issueflow/forge.go:43-72`).
- **Intent:** the comment says "the pull request must target the current branch and the source must be the one the forge shows" (`cmd/branch/merge.go:242-244`). The page gives the forge path for the close alone (line 142).
- **Hint:** page side, mention the forge path and its two refusals in this section.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: a source still held by a kept worktree

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** when the deletion is confirmed for a source whose worktree was kept, the local branch is kept with a warning and the remote branch is deleted (`cmd/branch/merge.go:306-324`).
- **Intent:** `TestRunMerge_SourceInWorktree_DeclinedRemovalKeepsLocalBranch` pins the local source "kept with a warning" (`cmd/branch/merge_e2e_test.go:783-815`); nothing pins the remote side.
- **Hint:** page side, say what is deleted when the worktree is kept.
- **Found by:** both
- **Checked:** read, not run

#### Branch merge: `--push` and `--no-push`

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** `git zf branch merge` takes `--push` and `--no-push` (`cmd/branch/merge.go:35`), read as for the close, with `[push] propose` (`cmd/branch/merge.go:328-336`, `cmd/pushflow/pushflow.go:146-155`).
- **Intent:** nothing in the repository says which side is meant.
- **Hint:** page side, name the two options.
- **Found by:** the Critic
- **Checked:** read, not run

#### Branch merge: a remote-only source is removed when the merge does not commit

- **Kind:** omission
- **Page:** section "A branch without an issue"
- **Code:** the local branch created for a remote-only source is deleted again when the merge ends without a commit: a no at the confirmation, a refusal, a failure (`cmd/branch/merge.go:222-240`).
- **Intent:** the comment says "an aborted/failed merge leaves no orphaned local branch" (`cmd/branch/merge.go:229-231`).
- **Hint:** page side, mention it.
- **Found by:** the Critic
- **Checked:** read, not run

### website/docs/workflows/pruning.md

#### prune: the flag is `--others`, there is no `--all`

- **Kind:** disagreement
- **Page** (line 23): "`--all` closes them too"
- **Code:** `branch prune` defines `--dry-run`, `--base`, `--yes`/`-y` and `--others`, and no `--all` (`cmd/branch/branch.go:310-314`); `--others` is the flag that also closes the vanished branches someone else started (`cmd/branch/branch.go:446-449`), and the hint the command prints names `git zf branch prune --others` (`cmd/branch/branch.go:466`).
- **They differ when:** `git zf branch prune --all` is typed as the page says. The flag list of line 27 ("Flags: `--base <branch>`, `--dry-run`, `--all`, `--yes`") names the same flag.
- **Intent:** the code side is meant: the help of the command and its reference page name `--others` (`cmd/branch/branch.go:293`, `website/docs/reference/commands/git_zf_branch_prune.md:45`), a test is named after it (`cmd/branch/prune_e2e_test.go:474`), and commit 943b973 ("bench: two planted errors in pruning.md") changed `--others` to `--all` in the two lines of the page.
- **Hint:** page side, name `--others` in both lines.
- **Found by:** both
- **Checked:** read, not run

#### branch close: abandoning is offered in what `git zf branch` opens

- **Kind:** disagreement
- **Page** (line 42): "It is not in the `git zf branch` menu, since it needs a name."
- **Code:** `git zf branch` opens the branch table (`cmd/branch/branch.go:97-99`). The menu Enter opens on a row offers "abandon (record closed, no merge)" (`cmd/branch/table.go:27`, `cmd/branch/table.go:39-57`) and the key `a`, pressed twice, does the same (`cmd/branch/table.go:132`, `tui/branch.go:477-488`); both run the function of `branch close` on the branch of the row (`cmd/branch/table.go:298-299`, `cmd/branch/close.go:43-45`). The command itself is kept out of the list of subcommands (`cmd/branch/branch.go:101-103`), a list no menu is built from.
- **They differ when:** `git zf branch` is opened in a terminal and Enter, or `a` twice, is pressed on a branch in progress.
- **Intent:** nothing in the repository says which side is meant: a code comment repeats the page ("Not in the menu: it needs a branch name", `cmd/branch/branch.go:102`), while the help of `git zf branch` lists abandon among the actions of a row and its key (`cmd/branch/branch.go:73-77`, `cmd/branch/branch.go:83`).
- **Hint:** page side, say that the table of `git zf branch` abandons the branch under the cursor, with the menu of the row or `a` twice. Code side, nothing to change but the comment if the table is what is meant.
- **Found by:** both
- **Checked:** read, not run

#### prune: the statuses recorded are pushed

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** after the statuses are recorded, the chain of each issue touched is pushed to the remote; a push that fails is a `warning: push branch ref: …` line on stderr and the command goes on to "Pruned: …" (`cmd/branch/branch.go:517-525`).
- **Intent:** nothing in the repository says whether a failed push is meant to fail the command.
- **Hint:** page side, say that the records are pushed and that a failed push is only a warning.
- **Found by:** both
- **Checked:** read, not run

#### prune: the branch records are fetched first, with `--dry-run` too

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** before it classifies anything, the command fetches the remote's branch chains and reconciles the local ones with them, merging diverged chains (`cmd/branch/branch.go:353-356`, `branch/repo.go:285-301`, `git/chain_ref_sync.go:508-527`); a failure is a warning on stderr and the command goes on. `--dry-run` returns only after that (`cmd/branch/branch.go:383-385`).
- **Intent:** the code side is deliberate: its comment says "What other clones started, merged or closed is on the remote's chains" (`cmd/branch/branch.go:353`).
- **Hint:** page side, say that the command contacts the remote and updates the local records first, in a dry run too.
- **Found by:** both
- **Checked:** read, not run

#### prune: the base is auto-detected, the `[branch] base` key is not read

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** without `--base`, the base is the remote's HEAD, else a local `main`, else a local `master`, and the command fails with "detect base branch: could not detect default base branch" when none is found (`cmd/branch/branch.go:344-351`, `git/git.go:482-507`). The `base` key of `[branch]` (`config/config.go:88`) is not read here.
- **Intent:** the help of the flag says "default: auto-detected" (`cmd/branch/branch.go:311`). Nothing says whether leaving the configuration key out is meant.
- **Hint:** page side, say how the base is chosen without `--base`. Code side, read the configured base before detecting one.
- **Found by:** both
- **Checked:** read, not run

#### prune: with the remote unreachable, merged branches are still recorded

- **Kind:** omission
- **Page:** section "What happened outside git-zf"
- **Code:** when the remote's branches cannot be listed, the command prints "warning: cannot list the remote's branches, no branch will be closed" on stderr (`cmd/branch/branch.go:369-372`) and closes nothing (`cmd/branch/branch.go:443-445`), but a local branch whose tip is in the base is still proposed and marked `merged` (`cmd/branch/branch.go:429-441`). The page says only that "nothing is closed".
- **Intent:** the code side is deliberate: the comment of the result says "When set, nothing is closed" (`cmd/branch/branch.go:274-276`), and a test is named for it (`cmd/branch/prune_e2e_test.go:536`).
- **Hint:** page side, say that the warning is printed and that the merged branches are still recorded.
- **Found by:** the Critic
- **Checked:** read, not run

#### branch close: the branch records are fetched first

- **Kind:** omission
- **Page:** section "Abandoning one branch"
- **Code:** before it reads the record, the command fetches the remote's branch chains and reconciles the local ones; a failure is a `warning: fetch branch refs: …` line on stderr and the command goes on (`cmd/branch/close.go:49-52`).
- **Intent:** the code side is deliberate: its comment says "Another clone may have merged or closed the branch already" (`cmd/branch/close.go:49`).
- **Hint:** page side, say that the command contacts the remote first.
- **Found by:** the Critic
- **Checked:** read, not run

#### branch close: a branch already merged or closed, a name that is not tracked

- **Kind:** omission
- **Page:** section "Abandoning one branch"
- **Code:** for a branch whose record is already `merged` or `closed`, the command prints `Branch "<name>" is already <status>.` and ends without an error (`cmd/branch/close.go:62-66`); a name no record binds is refused with `branch "<name>" is not tracked by git-zf (see 'git zf branch list')` (`cmd/branch/close.go:58-60`). The page says only that "Only a branch in progress can be closed".
- **Intent:** the code side is deliberate: the comment of the function says "A branch that is already merged or closed is left as it is" (`cmd/branch/close.go:41-42`).
- **Hint:** page side, say what the command answers in the two cases.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: a safe-delete git refuses keeps the branch and its record

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** when git refuses the safe deletion, the command prints a `WARN: kept <branch> — …` line, records nothing for that branch and goes on with the next one (`cmd/branch/prune_tracker.go:145-160`, `cmd/branch/prune_tracker.go:172-174`); the last line counts it as "kept (refused)" (`cmd/branch/prune_tracker.go:181-182`).
- **Intent:** the code side is deliberate: a test names the case "--safe-delete with unmerged branch: kept + warned + store NOT flipped" (`cmd/branch/prune_tracker_e2e_test.go:215`).
- **Hint:** page side, say that a branch git refuses to delete is kept, with its record unchanged and a `WARN:` line.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: a branch git-zf does not track is a candidate too

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** every local branch whose name parses is looked up in the tracker, tracked by git-zf or not (`cmd/branch/prune_tracker.go:71-105`); one that is not tracked is deleted or skipped as asked, and nothing is recorded for it (`cmd/branch/prune_tracker.go:172-174`). The page says "Successful reaps record the branch as `closed`".
- **Intent:** the code side is deliberate: the comment of the candidate says "nil → branch unknown to git-zf; no status recorded after delete" (`cmd/branch/prune_tracker.go:24`).
- **Hint:** page side, say that a branch with no record is reaped all the same and that nothing is recorded for it.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: the records are pushed

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** after the actions, the chain of each issue whose branch was recorded is pushed to the remote; a push that fails is a `warning: push branch ref: …` line on stderr (`cmd/branch/prune_tracker.go:339-344`).
- **Intent:** nothing in the repository says whether a failed push is meant to fail the command.
- **Hint:** page side, say that the records are pushed and that a failed push is only a warning.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: the base branch is never a candidate

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** the base branch is left out of the candidates (`cmd/branch/prune_tracker.go:72-74`). It is `--base`, else the remote's HEAD, else a local `main`, else a local `master`, and the command fails when none is found (`cmd/branch/prune_tracker.go:270-277`, `git/git.go:482-507`); the `base` key of `[branch]` (`config/config.go:88`) is not read here. The page shows `--base main` in its example and does not say what the flag does.
- **Intent:** the help of the flag says "base branch name to exclude from candidate discovery (default: auto-detect)" (`cmd/branch/prune_tracker.go:210`). Nothing says whether leaving the configuration key out is meant.
- **Hint:** page side, say what `--base` is for and how the base is chosen without it. Code side, read the configured base before detecting one.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: without a configured tracker the command fails, in a dry run too

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** the tracker is built before anything else (`cmd/branch/prune_tracker.go:240-243`); with no tracker type configured, the default (`config/default.toml:77`), no adapter matches and the command fails with "build tracker: unknown tracker type …" (`tracker/tracker.go:149-156`), whatever the flags.
- **Intent:** nothing in the repository says more than the code.
- **Hint:** page side, say that the command needs `[issue-tracker]` to be configured and what it answers otherwise.
- **Found by:** both
- **Checked:** read, not run

#### prune-tracker: the branch records are fetched first, with `--dry-run` too

- **Kind:** omission
- **Page:** section "Branches of closed tracker issues"
- **Code:** before it looks for candidates, the command fetches the remote's branch chains and reconciles the local ones with them, merging diverged chains (`cmd/branch/prune_tracker.go:279-287`, `branch/repo.go:285-301`, `git/chain_ref_sync.go:508-527`); a failure is a warning on stderr. `--dry-run` returns only after that (`cmd/branch/prune_tracker.go:310-312`), so a dry run contacts the remote and may write the local record refs, while it deletes no branch and records no status.
- **Intent:** the code side is deliberate: its comment says "What other clones started or closed is on the remote's chains" (`cmd/branch/prune_tracker.go:279`).
- **Hint:** page side, say that the dry run still fetches and updates the local records.
- **Found by:** both
- **Checked:** read, not run

## Not settled

### README.md

- A `pre-push` hook that asks a question may not show it in the bottom part as the page says ("the questions of a git hook included", page line 18): the push runs under a spinner, during which git writes to wrappers of the output streams and not to the terminal (cmd/pushflow/pushflow.go:104-106). Reported by: the Claude reader. Read: `Propose`, `Spin` and `lineWiper` (internal/pkg/spin.go:41-49, internal/pkg/spin.go:98-110), `PushBranch` (git/push.go:103-117) and `pkg.Cmd` (internal/pkg/helper.go:41-47): stdin stays the terminal, and a line without a newline holds the spinner. Would settle it: how git and a hook behave when their output is a pipe, seen on a split terminal with a `pre-push` hook that asks a question; `scripts/split-check.sh` lists such steps.
- The release archive may not hold a binary named `git-zf` at its top, which `sudo ./git-zf install` needs (page lines 35-37): the release configuration sets the link flags only and leaves the name of the binary and the layout of the archive to GoReleaser's defaults (.goreleaser.yml:1-5). Reported by: the Critic. Read: `.goreleaser.yml` and `Makefile`. Would settle it: the content of a published release archive, or GoReleaser's documented defaults.

## Not checkable

### README.md

- "(omit `sudo` if that directory is user-writable, as with a Homebrew git on macOS)"
- "Both put `git-zf` in Go's bin directory (`go env GOBIN`, else `GOPATH/bin`), which must be on your `PATH`."
- "On Windows, run it from Git Bash."
- "This project is assisted by LLMs."

### website/docs/workflows/close-an-issue.md

- "Squash and Rebase need `-D`, since neither preserves ancestry"
- "When `<remote>/<branch>` holds commits it lacks, merging it would leave them out, or merge an old copy of the work."
- "what came in has to be looked at, and reviewed when the issue has a review, before a close merges it."
- "a merge would bring back what the rewrite dropped."
- "within the reflog's expiry (90 days by default)"
- "the remote branch may hold commits this clone never fetched."
- "git shows no progress counters meanwhile."

### website/docs/workflows/pruning.md

- "since it may be work they have not pushed yet"
- "commits that are not merged anywhere are lost with the branch"

## Reported and rejected

### README.md

- "Everything git-zf records lives in the repository, under `refs/zf/`, as chains of commits" (page line 22) is contradicted by the answers of the commit form, kept in the file `git-zf-history.jsonl` of the git directory, and by the issue of `commit --issue`, kept in the clone's git config (commit/history.go:19, git/branch_issue.go:49-51). Reported by: both. Rejected: the sentence goes on after a colon with what it means, the issues, the branches and the reviews, and those three are chains of commits under `refs/zf/` (git/chain_ref.go:28-37); the two things kept elsewhere are local to the clone and are not among them.
- "the forms open there", in the bottom part (page line 17), is contradicted by the row menu and the abandon confirmation of the issue table and by the filter pickers of the branch table, drawn under the table in the top part (tui/issue.go:620, tui/issue.go:654-656, tui/branch.go:386-388). Reported by: both. Rejected: the sentence is true of the forms a command runs between two screens, which are told the height of the output part (tui/form.go:14-17, tui/form.go:25-38); a menu drawn inside a table is part of the screen, which the page puts in the top part.
- "two people acting at once are merged, never overwritten" (page line 25) would fail if two clones acting at once could leave on the remote an issue chain that is left out of the merge, then pushed over with a lease by `issue sync` (git/chain_ref_sync.go:176-183, git/chain_ref_sync.go:309). Reported by: the Claude reader. Rejected: only a remote chain that does not hold the root commit of the issue is pushed over (git/chain_ref_sync.go:280-305), and both places that create an issue name its ref after its root commit (issue/repo.go:61-71, issue/mirror.go:259), so two clones of this version do not produce such a chain; chains that diverge are joined by a commit with two parents (git/chain_ref_sync.go:212-217).
- "the issues when there is no tracker, the branches in progress and the reviews" (page line 23) fails if it is read as a limit: an issue of the mirror is stored under `refs/zf/issues/` with a tracker configured, and a branch stays under `refs/zf/branches/` once merged or closed (issue/mirror.go:259, branch/repo.go:281-283). Reported by: the Critic. Rejected: the clause lists what is stored and does not say that nothing else is, and each of the three is stored as it says (git/chain_ref.go:28-37).

### website/docs/workflows/close-an-issue.md

- "Never forced: a worktree with modified or untracked files is left in place." is contradicted by the `git worktree remove --force` used for a worktree that holds submodules (git/worktree.go:202-210). Reported by: both, the Claude reader as a disagreement and the Critic as not settled. Rejected: the sentence reads as "never forced past modified or untracked files", and the code keeps that, with or without submodules (git/worktree.go:232-239); what the page leaves out about a worktree with submodules is kept as an omission.
- The row "is behind the approved commit", with its way out `git merge --ff-only <commit>`, cannot be reached because the remote branch check stops the close first (cmd/issue/close.go:274-278). Reported by: the Claude reader, as not settled. Rejected: the row is reached when the branch is no longer on the remote or the clone has no remote, since the remote check then lets the close go on (cmd/issueflow/reviewed.go:67-76, cmd/issue/close_remote.go:38-40); the message exists as quoted (cmd/issueflow/reviewed.go:226-228), and the page itself puts the remote check before the review.

### website/docs/workflows/pruning.md

- "a branch still on the remote is left alone" (page line 24) fails for a branch that is also local and merged into the base, which is marked `merged` (cmd/branch/branch.go:429-446). Reported by: both, as not settled. Rejected: the bullets of the page are cases, and the first one already says that a local branch merged into the base is marked `merged`; for a branch gone locally and still on the remote, and for a local branch that is not merged, the code leaves the record alone (cmd/branch/branch.go:436-445).
- "`--dry-run` previews with no prompts or mutations" (page line 59) fails because the branch chains are fetched and reconciled before the dry run returns (cmd/branch/prune_tracker.go:279-287). Reported by: both, as not settled. Rejected: read as what the command is for, the sentence holds: with `--dry-run` no question is asked, no branch is deleted, no status is recorded and nothing is pushed (cmd/branch/prune_tracker.go:310-312). The fetch is kept as an omission.
- The page does not say that `branch prune` prints a summary and asks for a confirmation, prints "Nothing to prune." when there is nothing, and "Aborted." when the answer is no (cmd/branch/branch.go:374-396). Reported by: the Critic. Rejected: the page names the confirmation and the two ways around it ("`--dry-run`", "`--yes` (skip the confirmation, for CI)", lines 27-28) and the listing of the branches left to others (line 20); what is left is the wording of two messages.
- The page does not say that `branch prune-tracker` prints "Nothing to prune from tracker." when there is no candidate, and refuses more than one of `--safe-delete`, `--force-delete` and `--skip-delete` (cmd/branch/prune_tracker.go:216-224, cmd/branch/prune_tracker.go:299-303). Reported by: the Critic. Rejected: the page says to "pass exactly one of" the three flags (line 57), and the other part is the wording of a message. The fetch before discovery, reported in the same item, is kept as an omission.
