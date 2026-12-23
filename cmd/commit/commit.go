package commit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/cmd/pushflow"
	commitpkg "github.com/piprim/git-zf/commit"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tui"
	"github.com/spf13/cobra"
)

type Commit struct {
	appConfig *config.AppConfig
	// fillForm runs the commit form; nil means commitpkg.FillOutForm. Tests
	// set it to play the form without a terminal.
	fillForm func(
		ctx context.Context, cfg *config.AppConfig, defaults tui.CommitOption,
		history *commitpkg.History, prefill map[string]any, entries []git.StatusEntry,
	) ([]byte, tui.CommitOption, error)
	// pushConfirm and tagForms are the questions of the push proposal.
	pushConfirm pushflow.ConfirmFunc
	tagForms    pushflow.TagForms
}

func New(appConfig *config.AppConfig) Commit {
	return Commit{
		appConfig:   appConfig,
		pushConfirm: pushflow.NewHuhConfirm(),
		tagForms:    pushflow.NewHuhTagForms(),
	}
}

func (c Commit) GetRootCmd() *cobra.Command {
	var opts tui.CommitOption

	desc := `Compose a commit message in a form (type, scope, subject, body, footer)
followed by an options page (stage all, amend, sign-off, hooks, push), then
commit. Every option has a flag; if any of those is passed the options page
is skipped and the flags are used directly (--issue is not one of them: the
options page still opens).

On an issue branch the form is pre-filled from the branch name: the type,
the issue ID as the scope, and the footer from ref-format. Every field stays
editable.

On any other branch, --issue <id> sets the issue once: this commit and the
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
nothing and tags nothing.`
	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Record changes to the repository",
		Long:  desc,
	}

	f := cmd.Flags()
	f.BoolVarP(&opts.Skip, "yes", "y", false, "skip the commit options form and assume defaults")
	f.BoolVarP(&opts.All, "all", "a", false, "stage all tracked modified/deleted files before committing")
	f.BoolVarP(&opts.IncludeUntracked, "include-untracked", "u", false, "stage untracked files before committing")
	f.BoolVar(&opts.Amend, "amend", false, "replace the tip of the current branch")
	f.BoolVarP(&opts.NoVerify, "no-verify", "n", false, "bypass pre-commit and commit-msg hooks")
	f.BoolVarP(&opts.Signoff, "signoff", "s", false, "add Signed-off-by trailer to the commit message")
	f.BoolVar(&opts.AllowEmpty, "allow-empty", false, "allow a commit with no changes")
	f.StringVar(&opts.Author, "author", "", `override commit author as "Name <email>"`)
	var in commitInput
	f.StringVar(&in.issue, "issue", "",
		`refer this commit and the next ones on the current branch to an issue; "" forgets it`)
	cmdutil.AddPushFlags(cmd, &in.push)

	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		in.issueGiven = cmd.Flags().Changed("issue")
		in.yes = opts.Skip

		return c.runE(cmd, commitOptions(cmd, opts), in)
	}

	return cmd
}

// commitOptions returns opts with Skip set when any commit option was passed:
// those also skip the options form. --issue is not one of them.
func commitOptions(cmd *cobra.Command, opts tui.CommitOption) tui.CommitOption {
	for _, name := range []string{
		"all", "include-untracked", "amend", "no-verify", "signoff", "allow-empty", "author",
	} {
		opts.Skip = opts.Skip || cmd.Flags().Changed(name)
	}

	return opts
}

// commitInput is what the commit command's own flags hold beside the commit
// options.
type commitInput struct {
	push       cmdutil.PushFlags
	yes        bool   // -y itself, not the Skip the other options imply: the push proposal asks nothing
	issueGiven bool   // --issue was passed, even empty
	issue      string // its raw value
}

func (c Commit) runE(cmd *cobra.Command, flags tui.CommitOption, in commitInput) error {
	client, err := cmdutil.NewClientForCmd(cmd, c.appConfig)
	if err != nil {
		return err
	}

	issueOpt, err := checkIssueFlag(cmd.Context(), client, in.issueGiven, in.issue)
	if err != nil {
		return err
	}

	authors, err := client.Authors(cmd.Context())
	if err != nil {
		slog.Warn("could not load author list", "error", err)
		authors = []string{}
	}

	defaults := flags
	defaults.Authors = authors

	hint := issueOpt.hint(cmd.Context(), client)

	history, err := commitpkg.OpenHistory(client)
	if err != nil {
		return fmt.Errorf("open commit history: %w", err)
	}

	prefill := hint.Prefill(c.appConfig.CommitMessage)

	entries, err := client.StatusEntries(cmd.Context())
	if err != nil {
		slog.Warn("could not load git status", "error", err)

		entries = nil
	}

	var (
		msg  []byte
		opts tui.CommitOption
	)
	if c.fillForm != nil {
		msg, opts, err = c.fillForm(cmd.Context(), c.appConfig, defaults, history, prefill, entries)
	} else {
		// client: the repository ctrl+g reads the diff from.
		msg, opts, err = commitpkg.FillOutForm(cmd.Context(), c.appConfig, defaults, history, prefill, entries, client)
	}
	if err != nil {
		return fmt.Errorf("failed to fill form: %w", err)
	}

	// Only now: a form left with Esc must change nothing, and a commit a hook
	// rejects keeps the issue for the retry.
	if err := issueOpt.store(cmd.Context(), client); err != nil {
		return fmt.Errorf("--issue: %w", err)
	}

	if err := client.Commit(cmd.Context(), msg, opts.CommitOptions); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}

	return c.proposeCommitPush(cmd.Context(), client, in)
}

// issueFlag is what --issue asks for on the current branch. The zero value
// is "no flag"; given with an empty id is "forget the issue".
type issueFlag struct {
	given  bool
	branch string
	id     string
}

// checkIssueFlag takes --issue (given or not, and its raw value) and refuses
// it when it cannot apply: not on a
// branch, an ID that cannot be one, or a branch that already belongs to an
// issue. It writes nothing: store does, once the form is submitted. Unlike
// the hint it does not swallow errors: an unreadable HEAD or branch chain is
// returned, not read as "no issue".
func checkIssueFlag(ctx context.Context, c *git.Client, given bool, raw string) (issueFlag, error) {
	if !given {
		return issueFlag{}, nil
	}

	name, err := c.HeadBranch(ctx)
	if err != nil {
		return issueFlag{}, fmt.Errorf("--issue: %w", err)
	}
	if name == "" {
		return issueFlag{}, errors.New("--issue: not on a branch (detached HEAD)")
	}

	// "Forget" is the raw empty value alone: "#" is a missing ID.
	id := strings.TrimPrefix(raw, "#")
	if raw != "" && (id == "" || strings.HasPrefix(id, "#") || strings.HasPrefix(id, "-") || !issueflow.ValidID(id)) {
		return issueFlag{}, fmt.Errorf(
			`--issue: invalid issue ID %q: no "/", "@" or space, no leading "-", one "#" at most`, raw)
	}

	owner := hintFromBranchName(name).IssueID
	if owner == "" {
		st, e, err := branch.Find(ctx, c, name)
		if err != nil {
			return issueFlag{}, fmt.Errorf("--issue: list branches: %w", err)
		}
		if e != nil && e.Status == branch.StatusInProgress {
			owner = st.Slug
		}
	}
	if owner != "" {
		return issueFlag{}, fmt.Errorf("--issue: branch %q already belongs to issue %s", name, owner)
	}

	return issueFlag{given: true, branch: name, id: id}, nil
}

// hint returns the issue hint of the commit: the one of the flag when it was
// given (the key is not written yet, so the config is not asked), else the
// one the branch gives.
func (f issueFlag) hint(ctx context.Context, c *git.Client) commitpkg.IssueHint {
	switch {
	case !f.given:
		return issueHintFromClient(ctx, c)
	case f.id == "":
		return commitpkg.IssueHint{}
	default:
		return resolvedHint(ctx, c, f.id)
	}
}

// store writes the flag's issue for its branch, or forgets the one stored.
// Without the flag it does nothing.
func (f issueFlag) store(ctx context.Context, c *git.Client) error {
	switch {
	case !f.given:
		return nil
	case f.id == "":
		return c.UnsetBranchIssue(ctx, f.branch) //nolint:wrapcheck // the caller names the flag
	default:
		return c.SetBranchIssue(ctx, f.branch, f.id) //nolint:wrapcheck // the caller names the flag
	}
}

// proposeCommitPush offers to push the current branch after a successful commit,
// enriched (on a git-zf issue branch) with a merge-vs-parent preview and (on
// the base branch) with a version tag.
func (c Commit) proposeCommitPush(ctx context.Context, client *git.Client, in commitInput) error {
	cfg := c.appConfig
	skip, auto, err := pushflow.ResolveFlags(in.push.Push, in.push.NoPush, cfg.Push.Propose)
	if err != nil {
		return err
	}

	// Not CurrentBranch: with a tag of the branch's name it says heads/<name>.
	branchName, err := client.HeadBranch(ctx)
	if err != nil || branchName == "" {
		return nil //nolint:nilerr // detached/unknown HEAD → nothing to offer
	}

	parent, includeMerge := resolveCommitMergeParent(ctx, client, branchName, cfg.Branch.Base)

	return pushflow.Propose(ctx, client, pushflow.Opts{
		Branch:              branchName,
		Skip:                skip,
		AutoConfirm:         auto,
		NonInteractive:      in.yes,
		IncludeMergePreview: includeMerge,
		Parent:              parent,
		PullRequest: pullRequestOffer(client, cfg, branchName,
			issueflow.HuhPullRequestConfirm()),
		Tag: pushflow.NewTagOffer(client, c.tagForms, false),
	}, c.pushConfirm)
}

// resolveCommitMergeParent returns the parent integration branch for the
// merge-vs-parent preview (as a ref IsAncestor/MergeDryRun can use), and whether
// to show the preview at all. include is false when the current branch is not a
// git-zf issue branch, when no distinct parent/base resolves, or on any error —
// in those cases commit shows the push preview only.
func resolveCommitMergeParent(
	ctx context.Context,
	client *git.Client,
	currentBranch, cfgBase string) (string, bool) {
	parsed, err := branch.Parse(currentBranch)
	if err != nil {
		return "", false // not a git-zf issue branch
	}

	parentBranch, err := issueflow.ResolveParentBranch(ctx, client, parsed.IssueID(), cfgBase)
	if err != nil || parentBranch == "" || parentBranch == currentBranch {
		return "", false
	}

	// Resolve to a ref the read-only preview primitives can read: the local head,
	// or <remote>/<parent> when the parent is remote-only.
	return client.LocalOrRemoteRef(parentBranch), true
}

// issueHintFromClient detects whether the current branch is an issue branch
// ("<id>@<type>@<slug>", or a free name tracked in progress) and returns the
// corresponding IssueHint, with the issue title its branch chain records. A
// branch named after a repo issue's short hash refers, once the issue is
// mirrored with the tracker, to the tracker's number: that is what the
// tracker links a "Refs #" to.
//
// Only when the name and the records name no issue, the hint comes from the
// sticky issue of the branch (`commit --issue`), a key in the clone's own
// config: a branch that later becomes an issue's branch ignores a stale key.
//
// All other cases (detached HEAD, a plain branch with no key) collapse to the
// zero value, leaving the form unchanged; a chain or a key that cannot be
// read only skips what it would have given, and must never block a commit.
func issueHintFromClient(ctx context.Context, c *git.Client) commitpkg.IssueHint {
	name, err := c.HeadBranch(ctx)
	if err != nil || name == "" {
		slog.Debug("not on a branch", "error", err)

		return commitpkg.IssueHint{}
	}

	hint := hintFromBranchName(name)

	var st *branch.State
	if hint.IssueID == "" {
		// A free name says nothing: the chains say whether it is tracked.
		if st = plainBranchState(ctx, c, name, &hint); st == nil {
			return stickyHint(ctx, c, name)
		}
	} else {
		if st, err = branch.Load(ctx, c, hint.IssueID); err != nil || st == nil {
			slog.Debug("could not look up the issue's branch chain", "slug", hint.IssueID, "error", err)

			return hint
		}
	}

	hint.IssueSubject = st.Title
	if n := issue.TrackerNumber(ctx, c, st.IssueID); n != "" {
		hint.IssueID = n
	}

	return hint
}

// plainBranchState fills hint from the record that tracks the branch name in
// progress under a name that is not a git-zf branch name, and returns its
// chain; nil, hint untouched, when there is none (an untracked branch, a
// record closed or merged, a chain that cannot be read). It reads every
// chain once and fetches nothing.
func plainBranchState(ctx context.Context, c *git.Client, name string, hint *commitpkg.IssueHint) *branch.State {
	st, e, err := branch.Find(ctx, c, name)
	if err != nil || e == nil || e.Status != branch.StatusInProgress {
		slog.Debug("no record in progress for the branch", "branch", name, "error", err)

		return nil
	}
	hint.IssueID, hint.BranchType = st.Slug, e.Type

	return st
}

// hintFromBranchName reads the issue slug and the branch type off a git-zf
// branch name. A name with an empty issue segment ("@feat@x") parses but
// names no issue: it is a plain branch, and gives the zero hint.
func hintFromBranchName(name string) commitpkg.IssueHint {
	b, err := branch.Parse(name)
	if err != nil || b.IssueID() == "" {
		return commitpkg.IssueHint{}
	}

	return commitpkg.IssueHint{IssueID: b.IssueID(), BranchType: b.Type()}
}

// stickyHint returns the hint of the sticky issue stored for the plain branch
// name, the zero hint when none is stored or the key cannot be read.
func stickyHint(ctx context.Context, c *git.Client, name string) commitpkg.IssueHint {
	id, err := c.BranchIssue(ctx, name)
	if err != nil || id == "" {
		slog.Debug("no sticky issue for the branch", "branch", name, "error", err)

		return commitpkg.IssueHint{}
	}

	return resolvedHint(ctx, c, id)
}

// resolvedHint returns the hint of an issue ID typed by the user: the title
// and the displayed ID of the repo issue it designates (the tracker's number
// once mirrored), or the ID as typed when the repository knows no such issue
// (one living where git-zf does not look) or cannot tell. Local work only,
// and no branch type: a sticky issue is independent of the branch chains.
func resolvedHint(ctx context.Context, c *git.Client, id string) commitpkg.IssueHint {
	rec, err := issue.Resolve(ctx, c, id)
	if err != nil {
		slog.Debug("the sticky issue is not a repo issue", "id", id, "error", err)

		return commitpkg.IssueHint{IssueID: id}
	}

	return commitpkg.IssueHint{IssueID: rec.DisplayID(), IssueSubject: rec.Title}
}
