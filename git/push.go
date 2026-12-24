package git

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// PushKind classifies what a dry-run push to the remote would do for a branch.
type PushKind int

const (
	// PushUnknown means the preview could not be read. The zero value.
	PushUnknown PushKind = iota
	// PushUpToDate means the remote already has the branch tip (nothing to push).
	PushUpToDate
	// PushNewBranch means the branch does not yet exist on the remote.
	PushNewBranch
	// PushFastForward means the remote branch would advance by fast-forward.
	PushFastForward
	// PushRejected means the push would be rejected (non-fast-forward divergence).
	PushRejected
)

// PushOutcome is the parsed result of a dry-run push for a single branch.
type PushOutcome struct {
	Kind    PushKind
	Summary string // friendly line for the preview, e.g. "abc1234..def5678" or "[new branch]"
}

// fullRefspec pushes ref to the ref of the same name. ref is a full name: git
// refuses `main:main` as ambiguous once a tag has the branch's name.
func fullRefspec(ref string) string { return ref + ":" + ref }

// PushDryRun runs `git push --porcelain --dry-run <remote> <branch>`, the
// branch given as a full ref name (under LC_ALL=C), and parses the per-ref
// porcelain flag char into a PushOutcome.
// The remote is contacted for ref negotiation but no objects transfer, so the
// result reflects the true remote state. ok is false (caller skips the proposal)
// when no remote is configured, when the branch is up to date, or when the
// dry-run output cannot be parsed. A real dry-run command failure (e.g. remote
// unreachable) returns a wrapped error with ok=false. Of these, only the
// branch that is up to date has the kind PushUpToDate: the others are
// PushUnknown. A dry run cut by its context returns the context's error, at
// most a second after: a transport that outlives git is not waited for.
func (c *Client) PushDryRun(ctx context.Context, branch string) (PushOutcome, bool, error) {
	remote, err := c.Remote()
	if err != nil {
		return PushOutcome{}, false, fmt.Errorf("resolve remote: %w", err)
	}
	if remote == "" {
		return PushOutcome{}, false, nil
	}

	cmd := c.gitCmd(ctx, "push", "--porcelain", "--dry-run", remote, fullRefspec("refs/heads/"+branch))
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	// A transport git started (ssh, git-remote-https) can outlive a cancelled
	// git and keep its output open: the wait must not last as long as it does.
	cmd.WaitDelay = time.Second
	out, runErr := cmd.CombinedOutput()

	// Parse regardless of exit code: a rejected (non-fast-forward) push exits 1
	// but still emits a porcelain status line we want to surface.
	outcome, parsed := parsePushPorcelain(string(out))
	if !parsed {
		if ctx.Err() != nil {
			// A git killed by the context ends with "signal: killed".
			return PushOutcome{}, false, fmt.Errorf("push --dry-run %s: %w", branch, ctx.Err())
		}
		if runErr != nil {
			return PushOutcome{}, false, fmt.Errorf("push --dry-run %s: %w (%s)", branch, runErr, strings.TrimSpace(string(out)))
		}
		return PushOutcome{}, false, nil
	}
	if outcome.Kind == PushUpToDate {
		return outcome, false, nil
	}
	return outcome, true, nil
}

// parsePushPorcelain reads the first ref status line of `git push --porcelain`
// output. The leading flag char is the contract: '=' up to date, ' ' (or empty)
// fast-forward, '*' new ref, '!' rejected, '+' forced. Header ("To ...") and
// trailer ("Done") lines are ignored. Returns parsed=false when no ref line is
// found.
func parsePushPorcelain(out string) (PushOutcome, bool) {
	for _, line := range strings.Split(out, "\n") {
		if line == "" || strings.HasPrefix(line, "To ") || strings.HasPrefix(line, "Done") {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 2 {
			continue
		}
		flag := fields[0]
		summary := ""
		if len(fields) == 3 {
			summary = fields[2]
		}
		switch flag {
		case "=":
			return PushOutcome{Kind: PushUpToDate, Summary: "up to date"}, true
		case "*":
			return PushOutcome{Kind: PushNewBranch, Summary: "[new branch]"}, true
		case "!":
			return PushOutcome{Kind: PushRejected, Summary: "rejected (non-fast-forward)"}, true
		case "", " ", "+":
			if summary == "" {
				summary = "fast-forward"
			}
			return PushOutcome{Kind: PushFastForward, Summary: summary}, true
		}
	}
	return PushOutcome{}, false
}

// PushBranch runs `git push <remote> <branch>`, the branch given as a full ref
// name, through the interactive IO streams (live progress). Never uses
// --force. No-op when no remote.
func (c *Client) PushBranch(ctx context.Context, branch string) error {
	remote, err := c.Remote()
	if err != nil {
		return fmt.Errorf("resolve remote: %w", err)
	}
	if remote == "" {
		return nil
	}

	root := c.root

	if err := c.runInteractive(ctx, root, "push", remote, fullRefspec("refs/heads/"+branch)); err != nil {
		return fmt.Errorf("push %s: %w", branch, err)
	}
	return nil
}
