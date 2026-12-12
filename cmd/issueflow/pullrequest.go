package issueflow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tui"
)

// PullRequestDraft is what a pull request is opened with. Head is the
// forge's name of the branch (PullRequestHead): the branch, or
// "owner:branch" from a fork; "" stands for the branch.
type PullRequestDraft struct {
	Title, Body, Base, Head string
}

// PullRequestForm shows the draft of branchName's pull request and reports
// whether to open it. branch pr lets the operator edit the draft; the push
// step only asks. Esc is a no.
type PullRequestForm func(ctx context.Context, branchName string, draft *PullRequestDraft) (open bool, err error)

// OpenPullRequest prints the URL of branchName's open pull request, or runs
// form and opens one from the draft. It is the step behind branch pr and
// behind the push proposal of commit.
//
//nolint:revive // argument-limit: six plain inputs, moved as is from cmd/branch
func OpenPullRequest(
	ctx context.Context, out io.Writer, forge tracker.PullRequests,
	branchName string, draft PullRequestDraft, form PullRequestForm,
) error {
	head := draft.Head
	if head == "" {
		head = branchName
	}
	pr, err := forge.FindPullRequest(ctx, head)
	switch {
	case err == nil:
		fmt.Fprintf(out, "Pull request #%s is open for %q: %s\n", pr.Number, branchName, pr.URL)

		return nil
	case !errors.Is(err, tracker.ErrNoPullRequest):
		return fmt.Errorf("look up the pull request of %q: %w", branchName, err)
	}

	open, err := form(ctx, branchName, &draft)
	if err != nil {
		return err
	}
	if !open {
		return nil
	}

	pr, err = forge.CreatePullRequest(ctx, head, draft.Base, draft.Title, draft.Body)
	if err != nil {
		return fmt.Errorf("open a pull request for %q: %w", branchName, err)
	}
	fmt.Fprintf(out, "Opened pull request #%s for %q against %q: %s\n", pr.Number, branchName, pr.Base, pr.URL)

	return nil
}

// PullRequestDraftFor prefills from what the branch chain records: the issue
// title (else the branch name), the parent branch (else the configured base,
// else the default base branch), "Closes #N" when the issue has a tracker
// number, and the head the forge knows the branch by.
func PullRequestDraftFor(ctx context.Context, c *git.Client, cfg *config.AppConfig, branchName string) PullRequestDraft {
	cfgBase := cfg.Branch.Base
	head := PullRequestHead(c, &cfg.IssueTracker, branchName)
	d := PullRequestDraft{Title: branchName, Base: cfgBase, Head: head}
	if d.Base == "" {
		if b, err := c.DefaultBaseBranch(); err == nil {
			d.Base = b
		}
	}

	st, e, err := branch.Find(ctx, c, branchName)
	if err != nil || e == nil {
		return d
	}
	// A free name is used again: a record that is not in progress may be the
	// one of an earlier branch of that name.
	if _, perr := branch.Parse(branchName); perr != nil && e.Status != branch.StatusInProgress {
		return d
	}
	if st.Title != "" {
		d.Title = st.Title
	}
	if parent, err := ResolveParentBranch(ctx, c, st.Slug, cfgBase); err == nil && parent != "" {
		d.Base = parent
	}
	if n := issue.TrackerNumber(ctx, c, st.IssueID); n != "" {
		d.Body = "Closes #" + n
	}

	return d
}

// HuhPullRequestForm is the production form of branch pr: the three fields
// and a confirm. Esc declines.
func HuhPullRequestForm() PullRequestForm {
	return func(ctx context.Context, branchName string, d *PullRequestDraft) (bool, error) {
		confirmed := true
		err := tui.Form(tui.PullRequestForm(branchName, &d.Title, &d.Body, &d.Base, &confirmed)).RunWithContext(ctx)
		if errors.Is(err, huh.ErrUserAborted) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("pull request form: %w", err)
		}

		return confirmed, nil
	}
}

// HuhPullRequestConfirm is the push step's offer: one question naming the
// branch and the base, no edit. Esc declines.
func HuhPullRequestConfirm() PullRequestForm {
	return func(ctx context.Context, branchName string, d *PullRequestDraft) (bool, error) {
		confirmed := true
		err := tui.Form(tui.PullRequestConfirm(branchName, d.Base, &confirmed)).RunWithContext(ctx)
		if errors.Is(err, huh.ErrUserAborted) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("pull request confirm: %w", err)
		}

		return confirmed, nil
	}
}

// PullRequestHead is the head of branchName's pull request on the forge
// hosting the tracker's project: the bare branch when this clone's remote
// is that project, "owner:branch" when it is a fork of it (its owner
// differs; a fork cannot share its owner). A remote that is not a forge
// URL (a path), no remote or no single project keep the bare branch.
func PullRequestHead(c *git.Client, cfg *config.IssueTrackerConfig, branchName string) string {
	if owner, _ := fork(c, cfg); owner != "" {
		return owner + ":" + branchName
	}

	return branchName
}

// ForkUpstream is the URL of the tracker's project on the forge when this
// clone's remote is a fork of it: the remote's URL with the project in
// place of its owner/repo. "" when the remote is the project, a path, or
// absent: the remote is then the place to fetch from.
func ForkUpstream(c *git.Client, cfg *config.IssueTrackerConfig) string {
	_, upstream := fork(c, cfg)

	return upstream
}

// fork reports the owner of this clone's remote and the URL of the
// tracker's project on the same forge when the remote is a fork of that
// project; both "" otherwise.
func fork(c *git.Client, cfg *config.IssueTrackerConfig) (owner, upstream string) {
	if len(cfg.Projects) != 1 {
		return "", ""
	}
	project := cfg.Projects[0].ID
	projectOwner, _, ok := strings.Cut(project, "/")
	remote, err := c.RemoteURL()
	if !ok || err != nil {
		return "", ""
	}

	owner, repo := remoteOwnerRepo(remote, cfg.URL)
	if owner == "" || strings.EqualFold(owner, projectOwner) {
		return "", ""
	}
	if strings.HasSuffix(repo, ".git") {
		project += ".git"
	}
	i := strings.LastIndex(remote, owner+"/"+repo)
	if i < 0 { // the URL encodes its path: the fork is known, its upstream is not derived
		return owner, ""
	}

	return owner, remote[:i] + project + remote[i+len(owner)+1+len(repo):]
}

// remoteOwnerRepo splits a forge remote into its owner and repository
// segments: "https://host/owner/repo.git", "ssh://git@host/owner/repo.git"
// or "git@host:owner/repo.git". A forge served under a path (trackerURL
// "https://host/forge") has it stripped. A path, or anything else, is "".
func remoteOwnerRepo(remote, trackerURL string) (owner, repo string) {
	var p string
	switch {
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil || u.Host == "" {
			return "", ""
		}
		p = u.Path
		if t, err := url.Parse(trackerURL); err == nil {
			p = strings.TrimPrefix(p, strings.TrimSuffix(t.Path, "/"))
		}
	default: // scp-like [user@]host:owner/repo.git; a path has no colon before its first slash
		host, path, ok := strings.Cut(remote, ":")
		if !ok || strings.Contains(host, "/") {
			return "", ""
		}
		p = path
	}

	segs := strings.Split(strings.Trim(p, "/"), "/")
	if len(segs) != 2 {
		return "", ""
	}

	return segs[0], segs[1]
}
