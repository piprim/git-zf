package issue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/cmd/issueflow"
	"github.com/piprim/git-zf/git"
	issuepkg "github.com/piprim/git-zf/issue"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tty"
	"github.com/piprim/git-zf/tui"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type issueListFlags struct {
	status  string
	stdout  bool
	jsonOut bool
	// start carries the flags of `issue start` to the start behind `s`.
	start issuepkg.IssueStartFlags
}

type issueListInfra struct {
	tracker tracker.Tracker
	stderr  io.Writer
	// client reads the branch chains and the issues stored in the repository.
	client *git.Client
	// mirror is non-nil when the issues are mirrored with the tracker: the
	// list then reads the repository, never the assigned-to-me listing.
	mirror *issuepkg.Mirror
	// startFlags are the flags of the start behind `s`; Tracker is forced.
	startFlags issuepkg.IssueStartFlags
	// close is the merge flow behind `c`, anchored on the main tree as
	// `issue close` is (a squash checks the base out there); listAction
	// fills issueID. A nil pushConfirm (the tests) disables the push step.
	close closeDeps
	// table holds the table's filters and cursor across reopens.
	table *tui.IssueTableOptions
}

func (ir Issue) getIssueListCmd() *cobra.Command {
	var flags issueListFlags

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List issues",
		Long: `List the issues with their branch data in a table. With a tracker
configured the tracker is the primary source; otherwise the rows are the
issues stored in the repository plus the tracked branches. No sync: r syncs.

Columns: Issue ID, [Project], Title, Branch, Local Status, Issue Status,
Assigned, Created. Labels follow the title in brackets. Assigned is the first
8 characters of who works on the issue. "∅" means no branch started
yet; "N.A." means the row has neither a tracker nor a repository issue.

Keys: Enter opens the actions of the issue under the cursor: start, show,
close, edit, label, comment, abandon, as its state allows. Shortcut keys: e
edits it, s starts it, n files a new one, c closes the one under the cursor
by merging its branch (as git zf issue close <id>; a row without a branch is
told so), a twice abandons it (as git zf issue abandon <id>: the first press
asks for the second, there is no undo), l edits its labels, r syncs, /
filters the rows, tab cycles open/closed/all and shift+tab cycles back, p
picks the project, m keeps the issues assigned to you, q quits. After an
action the table reopens as it was left.

--stdout prints the table without the TUI, --json prints the rows.`,
	}

	f := cmd.Flags()
	f.StringVar(&flags.status, "status", "", "filter by status: open, closed, all")
	f.BoolVar(&flags.stdout, "stdout", false, "print table to stdout without TUI")
	f.BoolVar(&flags.jsonOut, "json", false, "print JSON array to stdout")

	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return ir.issueListRunE(cmd, flags)
	}

	return cmd
}

func (ir Issue) issueListRunE(cmd *cobra.Command, flags issueListFlags) error {
	ctx := cmd.Context()
	// No terminal on stdin (a script, a test): the table is printed, the TUI
	// cannot open /dev/tty.
	flags.stdout = flags.stdout || !term.IsTerminal(int(os.Stdin.Fd()))
	infra, err := ir.listInfra(cmd, flags)
	if err != nil {
		return err
	}

	for {
		pick, row, err := runList(ctx, cmd.OutOrStdout(), infra, flags)
		if err != nil {
			return err
		}
		reopen, err := ir.listAction(ctx, infra, huhRecordPrompter{}, issueflow.NewHuhStartPrompter(),
			newHuhPrompter(infra.close.client, ir.appConfig), pick, row)
		if !reopen {
			return err
		}
		if err != nil {
			fmt.Fprintln(infra.stderr, "error:", err)
			tui.Pause(infra.stderr)
		}
	}
}

// listInfra is the production issueListInfra of one run of the table.
func (ir Issue) listInfra(cmd *cobra.Command, flags issueListFlags) (issueListInfra, error) {
	var (
		t   tracker.Tracker
		err error
	)
	if ir.appConfig.IssueTracker.Type != "" {
		t, err = tracker.New(ir.appConfig.IssueTracker)
		if err != nil {
			fmt.Fprintf(cmd.OutOrStderr(), "warning: could not initialize tracker: %v\n", err)
		}
	}

	client, err := cmdutil.NewClientForCmd(cmd, ir.appConfig)
	if err != nil {
		return issueListInfra{}, fmt.Errorf("open repository: %w", err)
	}
	mainClient, invokedFrom, err := cmdutil.NewMainClientForCmd(cmd, ir.appConfig)
	if err != nil {
		return issueListInfra{}, fmt.Errorf("open main working tree: %w", err)
	}

	infra := issueListInfra{
		tracker:    t,
		stderr:     cmd.OutOrStderr(),
		client:     client,
		mirror:     issueflow.MirrorOf(ir.appConfig, t),
		startFlags: flags.start,
		close: closeDeps{
			client: mainClient, cfg: ir.appConfig, tracker: t, invokedFrom: invokedFrom,
			invokedBranch: invokedBranchFor(cmd.Context(), mainClient, invokedFrom),
		},
		table: &tui.IssueTableOptions{Status: flags.status},
	}
	infra.close.setPushForms()

	return infra, nil
}

// listAction runs the command behind a key of the table once its program
// has exited and the forms get the terminal. It reports whether the table
// reopens: a start leaves the operator on the new branch, and a form left
// with esc is no error.
func (ir Issue) listAction(
	ctx context.Context, infra issueListInfra, p recordPrompter, sp issueflow.StartPrompter, cp ClosePrompter,
	pick tui.IssuePick, row *issuepkg.Row,
) (reopen bool, err error) {
	// The table outlives its actions and so do its clients: a remote that was
	// down for the last action is asked again by this one.
	infra.client.RetryRemote()
	if infra.close.client != nil {
		infra.close.client.RetryRemote()
	}

	switch pick {
	case tui.IssuePickRow:
		deps := infra.deps()
		deps.Cfg = ir.appConfig
		if err = issueflow.StartRow(ctx, deps, sp, row); !errors.Is(err, huh.ErrUserAborted) {
			return false, err
		}
	case tui.IssuePickNew:
		deps := infra.deps()
		deps.Cfg = ir.appConfig
		var started bool
		started, err = runNewWithStart(ctx, deps, issuepkg.NewIssue{}, p, sp)
		if started {
			return false, nil
		}
	case tui.IssuePickClose:
		// The merge flow of `issue close <id>`: the row's issue names the
		// branch, the flow confirms on its own.
		deps := infra.close
		deps.issueID = row.IssueSlug
		err = runClose(ctx, deps, cp)
	case tui.IssuePickAbandon:
		err = runAbandon(ctx, infra.client, p, []string{row.IssueSlug}, infra.mirror)
	case tui.IssuePickLabel:
		err = runLabel(ctx, infra.client, p, []string{row.IssueSlug}, infra.mirror)
	case tui.IssuePickComment:
		err = runComment(ctx, infra.client, p, []string{row.IssueSlug}, "", infra.mirror)
	case tui.IssuePickEdit:
		err = runEdit(ctx, infra.client, p, []string{row.IssueSlug}, editFlags{}, infra.mirror)
	case tui.IssuePickSync:
		err = runSync(ctx, infra.client, infra.mirror)
	case tui.IssuePickNone:
		return false, nil
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return true, nil
	}

	return true, err
}

// runList prints or shows the issues. It returns how the table was quit
// and, for a key that acts on a row, the row under the cursor; the stdout
// and JSON outputs never pick.
func runList(
	ctx context.Context, w io.Writer, infra issueListInfra, flags issueListFlags,
) (tui.IssuePick, *issuepkg.Row, error) {
	// The TUI filters by status inside the table model, so it needs every row.
	status := flags.status
	if !flags.jsonOut && !flags.stdout {
		status = ""
	}

	rows, err := buildRows(ctx, infra, status)
	if err != nil {
		return tui.IssuePickNone, nil, fmt.Errorf("build issue rows: %w", err)
	}

	if flags.jsonOut {
		if err := json.NewEncoder(w).Encode(normalizeRows(rows)); err != nil {
			return tui.IssuePickNone, nil, fmt.Errorf("encode json: %w", err)
		}

		return tui.IssuePickNone, nil, nil
	}

	if len(rows) == 0 {
		// The table needs a row, so `r` is out of reach: name the sync that
		// pulls the remote's issues and, with the mirror on, the tracker's.
		fmt.Fprintln(w, "No issues found. `git zf issue sync` pulls them from the remote and the tracker,",
			"`git zf issue new` files one, `git zf issue start <id>` starts one by its ID.")

		return tui.IssuePickNone, nil, nil
	}

	if flags.stdout {
		tty.RenderIssueTable(w, rows)

		return tui.IssuePickNone, nil, nil
	}

	actions := tui.IssueActions{
		Show:  func(slug string) (string, error) { return renderIssue(ctx, infra, slug) },
		Start: true, // s starts the issue under the cursor
	}
	opts := tui.IssueTableOptions{Status: flags.status}
	if infra.table != nil {
		opts = *infra.table
	}
	m, err := tui.IssueTableModelWith(rows, opts, actions)
	if err != nil {
		return tui.IssuePickNone, nil, fmt.Errorf("failed to construct issue table: %w", err)
	}
	final, err := tui.RunScreen(ctx, m)
	if err != nil {
		return tui.IssuePickNone, nil, fmt.Errorf("run table: %w", err)
	}
	if infra.table != nil {
		*infra.table = tui.IssueTableState(final)
	}
	pick, slug := tui.PickedIssue(final)
	if slug == "" {
		return pick, nil, nil
	}
	i := slices.IndexFunc(rows, func(r issuepkg.Row) bool { return r.IssueSlug == slug })
	if i < 0 {
		return tui.IssuePickNone, nil, nil
	}

	return pick, &rows[i], nil
}

// renderIssue renders the issue of a table row as `issue show` does, for the
// list's dialog. A row with no issue in the repository is a tracker issue:
// it is read from the tracker, with its comments.
func renderIssue(ctx context.Context, infra issueListInfra, slug string) (string, error) {
	var b strings.Builder

	rec, err := issuepkg.Resolve(ctx, infra.client, slug)
	if err == nil {
		renderRecord(&b, &rec)

		return b.String(), nil
	}
	if !errors.Is(err, git.ErrIssueNotFound) || infra.tracker == nil {
		return "", fmt.Errorf("resolve issue %s: %w", slug, err)
	}

	iss, err := infra.tracker.GetIssue(ctx, slug)
	if err != nil {
		return "", fmt.Errorf("tracker issue %s: %w", slug, err)
	}
	comments, err := infra.tracker.ListComments(ctx, slug)
	if err != nil {
		return "", fmt.Errorf("tracker issue %s comments: %w", slug, err)
	}
	renderTrackerIssue(&b, &iss, comments)

	return b.String(), nil
}

// renderTrackerIssue prints a tracker issue the way renderRecord prints a
// record.
func renderTrackerIssue(w io.Writer, iss *tracker.Issue, comments []tracker.Comment) {
	fmt.Fprintf(w, "%s  %s\n", iss.ID, iss.Subject)
	fmt.Fprintf(w, "Status: %s   Project: %s   Created: %s\n",
		iss.Status, iss.Project, iss.CreatedAt.Local().Format(showTimeLayout))
	if len(iss.Labels) > 0 {
		fmt.Fprintf(w, "Labels: %s\n", strings.Join(iss.Labels, ", "))
	}
	renderPeople(w, iss.Author, iss.Assignees)
	fmt.Fprintf(w, "Tracker: %s %s #%s (not stored in the repository)\n", iss.TrackerType, iss.Project, iss.ID)

	if iss.Description != "" {
		fmt.Fprintf(w, "\n%s\n", iss.Description)
	}

	for _, c := range comments {
		fmt.Fprintf(w, "\n--- %s  %s\n%s\n", c.CreatedAt.Local().Format(showTimeLayout), c.Author, c.Body)
	}
}

// deps is the start flow's view of the list's infrastructure: the rows come
// from issueflow.ListRows, with the tracker listed.
func (infra issueListInfra) deps() issueflow.StartDeps {
	flags := infra.startFlags
	flags.Tracker = true

	return issueflow.StartDeps{
		Client: infra.client, Tracker: infra.tracker, Mirror: infra.mirror, Stderr: infra.stderr, Flags: flags,
	}
}

// buildRows lists the issue rows matching status, as the TUI's status tab
// does; "" keeps every row.
func buildRows(ctx context.Context, infra issueListInfra, status string) ([]issuepkg.Row, error) {
	return issueflow.ListRows(ctx, infra.deps(), status)
}

func normalizeRows(rows []issuepkg.Row) []issuepkg.Row {
	out := make([]issuepkg.Row, len(rows))
	for i, r := range rows {
		if r.TrackerStatus == nil {
			na := "N.A."
			r.TrackerStatus = &na
		}
		if r.Labels == nil {
			r.Labels = []string{}
		}
		out[i] = r
	}

	return out
}
