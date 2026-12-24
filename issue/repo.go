package issue

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/chain"
)

// minPrefixLen is the shortest ID prefix Resolve accepts.
const minPrefixLen = 4

// marshalOp fills the fields every op written by this clone shares (V, At,
// Author) and returns the op.json bytes. At keeps its nanoseconds: the ID of
// an issue is the hash of its create op, and two issues created with the same
// title in the same second would otherwise be one. RFC 3339 parsing accepts
// the fraction, so an older binary reads it.
func marshalOp(ctx context.Context, c *git.Client, op *Op) ([]byte, error) {
	author, _ := c.ConfigUser(ctx)
	op.V, op.At, op.Author = OpVersion, time.Now().UTC().Format(time.RFC3339Nano), author

	return chain.Encode(op.Type, op) //nolint:wrapcheck // names the op already
}

// NewIssue is the input of Create.
type NewIssue struct {
	Title       string
	Description string
	BranchType  string
	Labels      []string
	// Assign assigns the issue to the git identity that creates it.
	Assign bool
}

// Prepare writes the create op of a new issue and returns the issue's ID
// without making the issue exist: no ref points at it until Publish. It lets a
// caller know the ID (to name a branch) before committing to the issue. A
// prepared issue that is never published leaves nothing behind. in.Labels and
// in.Assign are not used: labels and the assignment are ops on a published
// issue.
func Prepare(ctx context.Context, c *git.Client, in NewIssue) (string, error) {
	payload, err := marshalOp(ctx, c, &Op{
		Type: OpCreate, Title: in.Title, Description: in.Description, BranchType: in.BranchType,
	})
	if err != nil {
		return "", err
	}

	id, err := c.WriteChainRoot(ctx, payload, OpCreate, false)
	if err != nil {
		return "", fmt.Errorf("prepare issue: %w", err)
	}

	return id, nil
}

// Publish makes the issue prepared under id exist. Nothing is pushed.
func Publish(ctx context.Context, c *git.Client, id string) error {
	if err := c.PublishChainRoot(ctx, git.IssueRefs, id, id); err != nil {
		return fmt.Errorf("publish issue %s: %w", id, err)
	}

	return nil
}

// Create writes a new issue (a create op, then one add_label op per label and
// an assign op when in.Assign and git's config holds an identity) and returns
// its record. Nothing is pushed.
func Create(ctx context.Context, c *git.Client, in NewIssue) (Record, error) {
	id, err := Prepare(ctx, c, in)
	if err != nil {
		return Record{}, err
	}

	if err := Publish(ctx, c, id); err != nil {
		return Record{}, err
	}

	for _, label := range in.Labels {
		if err := Append(ctx, c, id, &Op{Type: OpAddLabel, Value: label}); err != nil {
			return Record{}, err
		}
	}

	if me, _ := c.ConfigUser(ctx); in.Assign && me != "" {
		if err := Append(ctx, c, id, &Op{Type: OpAssign, Value: me}); err != nil {
			return Record{}, err
		}
	}

	return Load(ctx, c, id)
}

// Append writes op on top of issue id. V, At and Author are filled in here.
// Nothing is pushed.
func Append(ctx context.Context, c *git.Client, id string, op *Op) error {
	payload, err := marshalOp(ctx, c, op)
	if err != nil {
		return err
	}

	if _, err := c.AppendChainCommit(ctx, git.IssueRefs, id, payload, op.Type, false); err != nil {
		return fmt.Errorf("write %s op on issue %s: %w", op.Type, id, err)
	}

	return nil
}

// foldCommits decodes and folds the commits of chain id. ok is false when none of
// them is a root named id: the ref does not name its chain's root. Malformed
// commits are skipped and named in warnings and in Record.Warnings.
func foldCommits(id string, commits []git.ChainCommit) (rec Record, warnings []string, ok bool) {
	isRoot := func(commit git.ChainCommit) bool { return commit.ID == id && len(commit.Parents) == 0 }
	if !slices.ContainsFunc(commits, isRoot) {
		return Record{}, nil, false
	}

	ops, warnings := chain.Decode("issue "+id, commits, DecodeOp)

	rec = Fold(id, ops)
	rec.Warnings = warnings

	return rec, warnings, true
}

// Load reads the chain of issue id and folds it. Malformed commits are skipped
// and named in Record.Warnings.
func Load(ctx context.Context, c *git.Client, id string) (Record, error) {
	commits, err := c.ReadChainCommits(ctx, git.IssueRefs, id)
	if err != nil {
		return Record{}, fmt.Errorf("read issue %s: %w", id, err)
	}

	rec, _, ok := foldCommits(id, commits)
	if !ok {
		return Record{}, fmt.Errorf("read issue %s: %w", id, git.ErrIssueRefCorrupt)
	}

	return rec, nil
}

// List loads every local issue, newest first, in three git processes whatever
// their number. A ref that is not a commit chain or does not name its chain's
// root is skipped; warnings names it, along with every malformed op met on
// the way.
func List(ctx context.Context, c *git.Client) (records []Record, warnings []string, err error) {
	chains, legacy, err := c.ReadAllChains(ctx, git.IssueRefs)
	if err != nil {
		return nil, nil, fmt.Errorf("list issues: %w", err)
	}

	for _, id := range legacy {
		warnings = append(warnings, fmt.Sprintf("WARN: skipping issue ref %s: not a commit chain", id))
	}

	// Sorted IDs keep the order of issues created in the same second stable.
	ids := slices.Sorted(maps.Keys(chains))

	records = make([]Record, 0, len(chains))
	for _, id := range ids {
		rec, w, ok := foldCommits(id, chains[id])
		if !ok {
			warnings = append(warnings, fmt.Sprintf(
				"WARN: skipping issue ref %s: %v; drop it with `git update-ref -d refs/zf/issues/%s`",
				id, git.ErrIssueRefCorrupt, id))

			continue
		}

		warnings = append(warnings, w...)
		records = append(records, rec)
	}

	slices.SortStableFunc(records, func(a, b Record) int { return b.CreatedAt.Compare(a.CreatedAt) })

	return records, warnings, nil
}

// trackerNumberRe matches what GitHub, Forgejo and Redmine use as issue IDs.
var trackerNumberRe = regexp.MustCompile(`^[0-9]+$`)

// Resolve finds the issue designated by query: a full ID, the number of the
// tracker issue it is mirrored with, or a unique ID prefix of at least 4
// characters.
func Resolve(ctx context.Context, c *git.Client, query string) (Record, error) {
	ids, err := c.ListChainIDs(ctx, git.IssueRefs)
	if err != nil {
		return Record{}, fmt.Errorf("list issues: %w", err)
	}

	if slices.Contains(ids, query) {
		return Load(ctx, c, query)
	}

	// An exact tracker number wins over an ID prefix made of digits.
	// ponytail: loads every issue to find one number; keep an index of the
	// numbers if repositories with thousands of issues make this slow.
	if trackerNumberRe.MatchString(query) {
		records, _, err := List(ctx, c)
		if err != nil {
			return Record{}, err
		}
		for i := range records {
			if records[i].Tracker != nil && records[i].Tracker.ID == query {
				return records[i], nil
			}
		}
	}

	if len(query) < minPrefixLen {
		return Record{}, fmt.Errorf("issue %q: %w (use at least %d characters of the ID)",
			query, git.ErrIssueNotFound, minPrefixLen)
	}

	var matches []string
	for _, id := range ids {
		if strings.HasPrefix(id, query) {
			matches = append(matches, id)
		}
	}

	switch len(matches) {
	case 0:
		return Record{}, fmt.Errorf("issue %q: %w", query, git.ErrIssueNotFound)
	case 1:
		return Load(ctx, c, matches[0])
	default:
		lines := make([]string, 0, len(matches))
		for _, id := range matches {
			title := "(unreadable)"
			if rec, err := Load(ctx, c, id); err == nil {
				title = rec.Title
			}
			lines = append(lines, "  "+id+"  "+title)
		}

		return Record{}, fmt.Errorf("issue ID %q is ambiguous:\n%s", query, strings.Join(lines, "\n"))
	}
}

// Fetch fetches the remote's issue refs and reconciles the local ones with
// them, merging diverged chains. Returns the number of merges. No-op without
// a remote.
//
// A failed fetch still reconciles, as the branches and reviews do
// (git.FetchChains): the tracking refs may hold an issue that a plain `git
// fetch` brought. The fetch error is returned after, without the
// git.ErrForeignChain of that reconcile: the callers read that one as a fetch
// that went through, and `issue sync` names the chain once the remote answers.
func Fetch(ctx context.Context, c *git.Client) (merged int, err error) { return fetch(ctx, c, false) }

// FetchQuiet is Fetch printing nothing, git's error block included: the
// caller words the failure.
func FetchQuiet(ctx context.Context, c *git.Client) (merged int, err error) { return fetch(ctx, c, true) }

func fetch(ctx context.Context, c *git.Client, silent bool) (merged int, err error) {
	payload, err := marshalOp(ctx, c, &Op{Type: OpMerge})
	if err != nil {
		return 0, err
	}

	fetchErr := c.FetchChainRefs(ctx, git.IssueRefs, silent)
	if fetchErr != nil {
		fetchErr = fmt.Errorf("fetch issues: %w", fetchErr)
	}

	merged, err = c.ReconcileChainRefs(ctx, git.IssueRefs, payload)
	if fetchErr != nil && errors.Is(err, git.ErrForeignChain) {
		err = nil
	}
	if err != nil {
		err = fmt.Errorf("reconcile issues: %w", err)
	}

	return merged, errors.Join(fetchErr, err)
}

// Push pushes issue id. See PushAll.
func Push(ctx context.Context, c *git.Client, id string) error {
	return PushAll(ctx, c, []string{id})
}

// PushAll pushes the issues ids in one git push. A rejected push (someone
// pushed first) triggers one fetch, merge and retry. No-op without a remote
// or without ids.
func PushAll(ctx context.Context, c *git.Client, ids []string) error {
	firstErr := c.PushChainRefs(ctx, git.IssueRefs, ids)
	if firstErr == nil {
		return nil
	}

	// A foreign chain on the remote does not stop the retry: the other
	// issues were reconciled.
	_, fetchErr := Fetch(ctx, c)
	if fetchErr != nil && !errors.Is(fetchErr, git.ErrForeignChain) {
		return errors.Join(firstErr, fetchErr)
	}

	if err := c.PushChainRefs(ctx, git.IssueRefs, ids); err != nil {
		return errors.Join(fmt.Errorf("after merge: %w", err), fetchErr)
	}

	return nil
}

// SyncResult summarizes one Sync.
type SyncResult struct {
	Merged   int      // diverged chains merged
	Repaired int      // local chains pushed back over a foreign one
	Pushed   int      // issues pushed
	Failed   []string // one line per issue that could not be pushed
	LeftOut  []string // one line per remote ref that is not an issue chain, with the way out
}

// Sync fetches and reconciles every issue, pushes back the local chain of an
// issue the remote holds a foreign chain for (git.ErrForeignChain), then
// pushes the ones the remote does not have yet. No-op without a remote.
func Sync(ctx context.Context, c *git.Client) (SyncResult, error) {
	var res SyncResult

	merged, err := Fetch(ctx, c)
	if err != nil && !errors.Is(err, git.ErrForeignChain) {
		return res, err
	}
	res.Merged = merged

	if err != nil {
		repaired, leftOut, err := c.RepairForeignChainRefs(ctx, git.IssueRefs)
		if err != nil {
			// Not fatal: the push of those issues fails below, and says why.
			res.Failed = append(res.Failed, fmt.Sprintf("repair: %v", err))
		}
		res.Repaired = len(repaired)
		res.LeftOut = leftOut
	}

	ids, err := c.ListChainIDs(ctx, git.IssueRefs)
	if err != nil {
		return res, fmt.Errorf("list issues: %w", err)
	}

	for _, id := range ids {
		pushed, err := c.ChainRefPushed(ctx, git.IssueRefs, id)
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", id, err))

			continue
		}
		if pushed {
			continue
		}

		if err := Push(ctx, c, id); err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", id, err))

			continue
		}
		res.Pushed++
	}

	return res, nil
}

// TrackerNumber returns the number of the tracker issue the record id is
// mirrored with, or "" when id is empty, the record cannot be read, or it is
// not mirrored. A commit message refers to an issue by that number, not by
// the short hash a branch may be named after.
func TrackerNumber(ctx context.Context, c *git.Client, id string) string {
	if id == "" {
		return ""
	}

	rec, err := Load(ctx, c, id)
	if err != nil || rec.Tracker == nil {
		return ""
	}

	return rec.Tracker.ID
}
