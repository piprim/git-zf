package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"

	reviewpkg "github.com/piprim/git-zf/review"
)

// stateOf returns the review of issue 77 as the reviewer's clone has it.
func (r *startRig) stateOf(t *testing.T) *reviewpkg.State {
	t.Helper()

	st, err := reviewpkg.Load(t.Context(), r.reviewer.client, "77")
	if err != nil || st == nil {
		t.Fatalf("Load = %v, %v", st, err)
	}

	return st
}

// startedRig is a startRig whose reviewer ran review start.
func startedRig(t *testing.T) *startRig {
	t.Helper()

	rig := newStartRig(t, nil)
	if err := rig.start(t); err != nil {
		t.Fatalf("review start: %v", err)
	}
	rig.stdout.Reset()

	return rig
}

func TestReviewApprove_RecordsFeatureTip(t *testing.T) {
	t.Parallel()

	t.Run("with a reviewer commit the approval covers the branch tip", func(t *testing.T) {
		t.Parallel()

		rig := startedRig(t)
		commitFile(t, rig.dir, "nit.txt")
		tip := tipOf(t, rig.dir, startBranch)
		if err := runReviewApprove(t.Context(), rig.reviewer, "77"); err != nil {
			t.Fatalf("runReviewApprove: %v", err)
		}
		st := rig.stateOf(t)
		if len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != tip || !st.Approvals[0].HasCommits {
			t.Errorf("approvals = %+v, tip = %s", st.Approvals, tip)
		}
	})

	t.Run("without one it covers the submitted commit", func(t *testing.T) {
		t.Parallel()

		rig := startedRig(t)
		if err := runReviewApprove(t.Context(), rig.reviewer, "77"); err != nil {
			t.Fatalf("runReviewApprove: %v", err)
		}
		st := rig.stateOf(t)
		if len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != st.FeatureSHA || st.Approvals[0].HasCommits {
			t.Errorf("approvals = %+v, feature_sha = %s", st.Approvals, st.FeatureSHA)
		}
	})
}

// assertApproveRefused runs approve and checks that it refuses with a message
// holding want and writes no op. It returns the refusal.
func assertApproveRefused(t *testing.T, rig *startRig, want string) error {
	t.Helper()

	err := runReviewApprove(t.Context(), rig.reviewer, "77")

	t.Run("approve refuses", func(t *testing.T) {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want one holding %q", err, want)
		}
	})
	t.Run("no approve op is written", func(t *testing.T) {
		if st := rig.stateOf(t); st.Status != reviewpkg.StatusInReview || len(st.Approvals) != 0 {
			t.Errorf("status = %s, approvals = %+v", st.Status, st.Approvals)
		}
	})

	return err
}

func TestReviewApprove_MissingLocalBranchRefuses(t *testing.T) {
	t.Parallel()

	assertApproveRefused(t, newStartRig(t, nil), "git zf review start")
}

func TestReviewApprove_StaleLocalBranchRefuses(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t, nil)
	rig.staleCopy(t)
	assertApproveRefused(t, rig, "git zf review start")
}

func TestReviewApprove_RemoteAheadRefuses(t *testing.T) {
	t.Parallel()

	// The developer pushes after the reviewer's start; the reviewer does not
	// fetch: approve does.
	rig := startedRig(t)
	commitFile(t, rig.dev.dir, "more.txt")
	gitIn(t, rig.dev.dir, "push", "-q", "origin", startBranch)
	assertApproveRefused(t, rig, "origin/"+startBranch)
}

func TestReviewApprove_NoRemote(t *testing.T) {
	t.Parallel()

	rig := newReviewE2ERig(t)
	bringRigToInReview(t, rig)
	err := runReviewApprove(t.Context(), rig.deps(), "77")

	t.Run("approve succeeds", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runReviewApprove: %v", err)
		}
	})
	t.Run("the approval covers the submitted commit", func(t *testing.T) {
		st, lErr := reviewpkg.Load(t.Context(), rig.client, "77")
		if lErr != nil || st == nil || len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != st.FeatureSHA {
			t.Errorf("Load = %+v, %v", st, lErr)
		}
	})
}

func TestReviewApprove_BranchInAnotherWorktree(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t, nil)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, rig.dir, "worktree", "add", "-q", wt, "-b", startBranch, "origin/"+startBranch)
	commitFile(t, wt, "nit.txt")
	tip := tipOf(t, wt, "HEAD")
	err := runReviewApprove(t.Context(), rig.reviewer, "77")

	t.Run("approve succeeds from the main tree", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runReviewApprove: %v", err)
		}
	})
	t.Run("the approval covers the tip of the branch in the worktree", func(t *testing.T) {
		if st := rig.stateOf(t); len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != tip {
			t.Errorf("approvals = %+v, tip = %s", st.Approvals, tip)
		}
	})
}

func TestReviewReject_WithReviewerCommits(t *testing.T) {
	t.Parallel()

	rig := startedRig(t)
	commitFile(t, rig.dir, "nit.txt")
	_, err := runReviewReject(t.Context(), rig.reviewer, "77", "")

	t.Run("reject succeeds", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runReviewReject: %v", err)
		}
	})
	t.Run("has_commits is recorded", func(t *testing.T) {
		if st := rig.stateOf(t); st.Status != reviewpkg.StatusChangesRequested || !st.HasCommits {
			t.Errorf("status = %s, has_commits = %v", st.Status, st.HasCommits)
		}
	})
	t.Run("the message shows how to see the reviewer's commits", func(t *testing.T) {
		want := "git log " + rig.stateOf(t).FeatureSHA[:7] + ".." + startBranch
		if !strings.Contains(rig.stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, rig.stdout)
		}
	})
}

func TestReviewReject_WithoutCommits(t *testing.T) {
	t.Parallel()

	rig := startedRig(t)
	if _, err := runReviewReject(t.Context(), rig.reviewer, "77", ""); err != nil {
		t.Fatalf("runReviewReject: %v", err)
	}

	t.Run("has_commits is false", func(t *testing.T) {
		if st := rig.stateOf(t); st.Status != reviewpkg.StatusChangesRequested || st.HasCommits {
			t.Errorf("status = %s, has_commits = %v", st.Status, st.HasCommits)
		}
	})
}

func TestReviewReject_StaleLocalBranch(t *testing.T) {
	t.Parallel()

	rig := newStartRig(t, nil)
	rig.staleCopy(t)
	asked := 0
	deps := rig.reviewer
	deps.cfg.Push.Propose = true
	deps.pushConfirm = func(context.Context, string) (bool, error) {
		asked++

		return true, nil
	}
	_, err := runReviewReject(t.Context(), deps, "77", "")

	t.Run("reject succeeds", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runReviewReject: %v", err)
		}
	})
	t.Run("has_commits is false", func(t *testing.T) {
		if st := rig.stateOf(t); st.Status != reviewpkg.StatusChangesRequested || st.HasCommits {
			t.Errorf("status = %s, has_commits = %v", st.Status, st.HasCommits)
		}
	})
	t.Run("no push is proposed", func(t *testing.T) {
		if asked != 0 {
			t.Errorf("push confirm asked %d time(s)", asked)
		}
	})
}

func TestReviewBranches_RowCarriesReviewedBranch(t *testing.T) {
	t.Parallel()

	t.Run("a request that names its branch", func(t *testing.T) {
		t.Parallel()

		rig := newReviewE2ERig(t)
		if err := runReviewRequest(t.Context(), rig.deps(), "77", startBranch); err != nil {
			t.Fatalf("review request: %v", err)
		}
		rows, err := inReviewBranches(t.Context(), rig.deps())
		if err != nil || len(rows) != 1 || rows[0].BranchName != startBranch {
			t.Errorf("rows = %+v, %v", rows, err)
		}
	})

	t.Run("a request without a branch: the issue's tracked branch", func(t *testing.T) {
		t.Parallel()

		rig := newReviewE2ERig(t)
		op := &reviewpkg.Op{Type: reviewpkg.OpRequest, FeatureSHA: tipOf(t, rig.dir, startBranch), Round: 1}
		if err := reviewpkg.Append(t.Context(), rig.client, "77", op, false); err != nil {
			t.Fatalf("append request: %v", err)
		}
		rows, err := inReviewBranches(t.Context(), rig.deps())
		if err != nil || len(rows) != 1 || rows[0].BranchName != startBranch {
			t.Errorf("rows = %+v, %v", rows, err)
		}
	})
}

// The status picker shows the branch the review is on, not the issue's most
// recent variant.
func TestReviewStatus_PickerShowsReviewedBranch(t *testing.T) {
	t.Parallel()

	rig := newReviewE2ERig(t)
	const variant = startBranch + "@v2"
	gitIn(t, rig.dir, "branch", variant, startBranch)
	branchtest.Seed(t, rig.client, branch.Op{Branch: variant}, branch.StatusInProgress)

	for _, name := range []string{startBranch, variant} {
		// A new round on the other branch each time: one of the two is not
		// the first row of the issue's branch chain.
		if err := runReviewRequest(t.Context(), rig.deps(), "77", name); err != nil {
			t.Fatalf("review request on %s: %v", name, err)
		}
		p := &scriptedReviewPrompter{}
		if err := runReviewStatusInteractive(t.Context(), rig.deps(), p); err != nil {
			t.Fatalf("runReviewStatusInteractive: %v", err)
		}

		t.Run("the row carries the reviewed branch "+name, func(t *testing.T) {
			if len(p.Offered) != 1 || p.Offered[0].BranchName != name {
				t.Errorf("offered = %+v", p.Offered)
			}
		})
		if _, err := runReviewReject(t.Context(), rig.deps(), "77", ""); err != nil {
			t.Fatalf("reject: %v", err)
		}
	}
}

func TestReviewApprove_RewrittenSubmittedCommitRefuses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		label string
		rig   func(t *testing.T) *startRig
	}{
		{"amended", func(t *testing.T) *startRig {
			rig := startedRig(t)
			rig.devAmendPush(t, "amended.txt")

			return rig
		}},
		{"amended, under the reviewer's own commit", func(t *testing.T) *startRig {
			rig := startedRig(t)
			commitFile(t, rig.dir, "nit.txt")
			rig.devAmendPush(t, "amended.txt")

			return rig
		}},
		{"dropped: the remote is now behind the reviewer's copy", func(t *testing.T) *startRig {
			rig := newStartRig(t, func(dev string) {
				commitFile(t, dev, "extra.txt")
				gitIn(t, dev, "push", "-q", "origin", startBranch)
			})
			if err := rig.start(t); err != nil {
				t.Fatalf("review start: %v", err)
			}
			gitIn(t, rig.dev.dir, "reset", "-q", "--hard", "HEAD~1")
			gitIn(t, rig.dev.dir, "push", "-q", "--force", "origin", startBranch)

			return rig
		}},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()

			rig := tc.rig(t)
			before := tipOf(t, rig.dir, startBranch)
			err := assertApproveRefused(t, rig, "git zf review reject")

			t.Run("the message never says to merge", func(t *testing.T) {
				if err != nil && strings.Contains(err.Error(), "git merge") {
					t.Errorf("err = %v", err)
				}
			})
			t.Run("the branch did not move", func(t *testing.T) {
				if got := tipOf(t, rig.dir, startBranch); got != before {
					t.Errorf("tip = %s, want %s", got, before)
				}
			})
		})
	}
}

// The way out the refusal names: the reviewer rejects, the developer requests
// again, and the next start follows the new history.
func TestReviewApprove_RewrittenSubmittedCommit_RejectThenNewRound(t *testing.T) {
	t.Parallel()

	rig := startedRig(t)
	newTip := rig.devAmendPush(t, "amended.txt")
	if _, err := runReviewReject(t.Context(), rig.reviewer, "77", "rewritten"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if err := runReviewRequest(t.Context(), rig.dev.deps(), "77", startBranch); err != nil {
		t.Fatalf("review request: %v", err)
	}
	if err := reviewpkg.Fetch(t.Context(), rig.reviewer.client); err != nil {
		t.Fatalf("reviewer fetch reviews: %v", err)
	}
	err := rig.start(t)

	t.Run("round 2 is in review on the new tip", func(t *testing.T) {
		st := rig.stateOf(t)
		if st.Round != 2 || st.Status != reviewpkg.StatusInReview || st.FeatureSHA != newTip {
			t.Errorf("round = %d, status = %s, feature_sha = %s, want %s", st.Round, st.Status, st.FeatureSHA, newTip)
		}
	})
	t.Run("start brings the reviewer to the new history", func(t *testing.T) {
		if err != nil {
			t.Fatalf("runReviewStart: %v", err)
		}
		if got := tipOf(t, rig.dir, startBranch); got != newTip {
			t.Errorf("tip = %s, want %s", got, newTip)
		}
	})
}

// movedOnRig is a startedRig whose developer pushed one more commit that the
// reviewer took with a second start: the reviewer's branch and the remote one
// are both on it, past the submitted commit. It returns that commit.
func movedOnRig(t *testing.T) (rig *startRig, oldRemote string) {
	t.Helper()

	rig = startedRig(t)
	commitFile(t, rig.dev.dir, "more.txt")
	gitIn(t, rig.dev.dir, "push", "-q", "origin", startBranch)
	if err := rig.start(t); err != nil {
		t.Fatalf("second review start: %v", err)
	}
	rig.stdout.Reset()

	return rig, tipOf(t, rig.dir, startBranch)
}

// rewriteCase is one way the developer rewrites the commit pushed after the
// submission, on a movedOnRig.
type rewriteCase struct {
	label string
	own   bool // the reviewer committed nit.txt on top before the rewrite
	drop  bool // the commit is dropped, not amended: the remote is behind
}

var rewriteCases = []rewriteCase{
	{label: "amended, an old copy"},
	{label: "amended, under the reviewer's own commit", own: true},
	{label: "dropped, an old copy", drop: true},
	{label: "dropped, under the reviewer's own commit", own: true, drop: true},
}

// rig builds the case and returns the command that follows the rewrite and
// the commit the rewrite dropped.
func (tc rewriteCase) rig(t *testing.T) (rig *startRig, want, oldRemote string) {
	t.Helper()

	const remote = "origin/" + startBranch
	rig, oldRemote = movedOnRig(t)
	want = "git checkout -B " + startBranch + " " + remote
	if tc.own {
		commitFile(t, rig.dir, "nit.txt")
		want = "git rebase --onto " + remote + " " + oldRemote[:7] + " " + startBranch
	}
	if tc.drop {
		gitIn(t, rig.dev.dir, "reset", "-q", "--hard", "HEAD~1")
		gitIn(t, rig.dev.dir, "push", "-q", "--force", "origin", startBranch)
	} else {
		rig.devAmendPush(t, "amended.txt")
	}

	return rig, want, oldRemote
}

// seeDropped is the command a rewrite message gives to see what was dropped.
const seeDropped = "git log origin/" + startBranch + ".." + startBranch

func TestReviewApprove_RewrittenAfterSubmission(t *testing.T) {
	t.Parallel()

	for _, tc := range rewriteCases {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()

			rig, want, oldRemote := tc.rig(t)
			err := assertApproveRefused(t, rig, want)
			msg := ""
			if err != nil {
				msg = err.Error()
			}

			t.Run("the message says the branch was rewritten", func(t *testing.T) {
				if !strings.Contains(msg, "rewritten") {
					t.Errorf("err = %v", err)
				}
			})
			t.Run("the message never says to merge it", func(t *testing.T) {
				if strings.Contains(msg, "git merge origin/"+startBranch) {
					t.Errorf("err = %v", err)
				}
			})

			t.Run("the message shows how to see what the rewrite dropped", func(t *testing.T) {
				if !strings.Contains(msg, seeDropped) {
					t.Errorf("err lacks %q: %v", seeDropped, err)
				}
			})

			gitIn(t, rig.dir, strings.Fields(want)[1:]...)
			approveErr := runReviewApprove(t.Context(), rig.reviewer, "77")
			st := rig.stateOf(t)

			t.Run("after the printed command approve succeeds", func(t *testing.T) {
				if approveErr != nil {
					t.Fatalf("runReviewApprove: %v", approveErr)
				}
				if tip := tipOf(t, rig.dir, startBranch); len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != tip {
					t.Errorf("approvals = %+v, tip = %s", st.Approvals, tip)
				}
			})
			t.Run("the commit the rewrite dropped is not in the approved history", func(t *testing.T) {
				tip := tipOf(t, rig.dir, startBranch)
				isAncestor := exec.CommandContext(t.Context(), "git", "-C", rig.dir, "merge-base", "--is-ancestor", oldRemote, tip)
				if isAncestor.Run() == nil {
					t.Errorf("%s is still under %s", oldRemote, tip)
				}
			})
			if tc.own {
				t.Run("the reviewer's commit is in the approved history", func(t *testing.T) {
					if _, statErr := os.Stat(filepath.Join(rig.dir, "nit.txt")); statErr != nil {
						t.Errorf("nit.txt: %v", statErr)
					}
					if len(st.Approvals) != 1 || !st.Approvals[0].HasCommits {
						t.Errorf("approvals = %+v", st.Approvals)
					}
				})
			}
			if tc.drop && !tc.own {
				t.Run("the dropped commit is not approved", func(t *testing.T) {
					if len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != st.FeatureSHA || st.Approvals[0].HasCommits {
						t.Errorf("approvals = %+v, feature_sha = %s", st.Approvals, st.FeatureSHA)
					}
				})
			}
		})
	}
}

// A rewrite the reviewer already followed is history: what diverges afterwards
// is an ordinary divergence.
func TestReviewApprove_RewrittenThenFollowed_OrdinaryDivergenceMerges(t *testing.T) {
	t.Parallel()

	const remote = "origin/" + startBranch
	rig, _ := movedOnRig(t)
	rig.devAmendPush(t, "amended.txt")
	gitIn(t, rig.dir, "fetch", "-q", "origin")
	gitIn(t, rig.dir, "checkout", "-q", "-B", startBranch, remote)
	commitFile(t, rig.dir, "nit.txt")
	commitFile(t, rig.dev.dir, "again.txt")
	gitIn(t, rig.dev.dir, "push", "-q", "origin", startBranch)

	err := assertApproveRefused(t, rig, "git merge "+remote)

	t.Run("it is not called a rewrite", func(t *testing.T) {
		if err != nil && strings.Contains(err.Error(), "rewritten") {
			t.Errorf("err = %v", err)
		}
	})
}

// A reviewer who pushed a commit and made another: the tracking ref's reflog
// holds their own push, and nothing was rewritten.
func TestReviewApprove_RewrittenNotReported_ReviewerPushedThenAhead(t *testing.T) {
	t.Parallel()

	rig := startedRig(t)
	commitFile(t, rig.dir, "pushed.txt")
	gitIn(t, rig.dir, "push", "-q", "origin", startBranch)
	commitFile(t, rig.dir, "nit.txt")
	tip := tipOf(t, rig.dir, startBranch)
	startErr := rig.start(t)
	approveErr := runReviewApprove(t.Context(), rig.reviewer, "77")

	t.Run("start says nothing of a rewrite", func(t *testing.T) {
		if startErr != nil || strings.Contains(rig.stdout.String(), "rewritten") {
			t.Errorf("err = %v, stdout:\n%s", startErr, rig.stdout)
		}
	})
	t.Run("approve covers the reviewer's tip", func(t *testing.T) {
		if approveErr != nil {
			t.Fatalf("runReviewApprove: %v", approveErr)
		}
		if st := rig.stateOf(t); len(st.Approvals) != 1 || st.Approvals[0].ApprovedSHA != tip {
			t.Errorf("approvals = %+v, tip = %s", st.Approvals, tip)
		}
	})
}
