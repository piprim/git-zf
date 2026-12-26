package git

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// newestFirst is the for-each-ref order of the branch pickers.
const newestFirst = "--sort=-committerdate"

// LocalBranchesByDate returns the local branches, newest commit first. The
// names come from %(refname), never %(refname:short): a branch that shares
// its name with a tag would print as heads/<name>.
func (c *Client) LocalBranchesByDate(ctx context.Context) ([]string, error) {
	out, err := c.output(ctx, "for-each-ref", newestFirst, "--format=%(refname)", "refs/heads/")
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}

	refs := strings.Fields(out) // a ref name holds no whitespace; no ref gives no name
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, strings.TrimPrefix(ref, "refs/heads/"))
	}

	return names, nil
}

// RemoteBranchesByDate returns the branches of the remote, newest commit
// first, without the remote's name: RemoteBranchNames, ordered. It reads the
// remote-tracking refs, so it is as fresh as the last fetch. No remote is
// nil, no error.
func (c *Client) RemoteBranchesByDate(ctx context.Context) ([]string, error) {
	return c.remoteBranches(ctx, newestFirst)
}

// branchDistance is one local branch seen from a source branch.
type branchDistance struct {
	name string
	// sourceAhead counts the commits of the source the branch lacks,
	// branchAhead those of the branch the source lacks.
	sourceAhead, branchAhead int
}

// ClosestBranch returns the local branch source, a local branch, was most
// likely created from: where the cursor of a target picker starts when the
// branch merged is the current one. Git does not record the parent of a
// branch, so it is read from the history, the same in every clone.
//
// Among the other local branches that lack a commit of source (one that holds
// them all is a child of source, or a copy): the fewest commits source is
// ahead of it; on a tie the base branch; then the fewest commits it is ahead
// of source (the parent a sibling was also forked from wins over the
// sibling); then the newest. With no such branch: the base branch, or the
// newest branch when the base is not one of the others. "" when source is
// the only local branch.
//
// The base is DefaultBaseBranch when it names one of those branches. Its
// error (no base to detect) and a base that is not a local branch both read
// as "no base branch": the answer only places a cursor.
func (c *Client) ClosestBranch(ctx context.Context, source string) (string, error) {
	// The full ref and its hash: a tag may have the branch's name, and a ")"
	// in a name would end the ahead-behind field.
	hash, err := c.output(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+source+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve branch %q: %w", source, err)
	}

	out, err := c.output(ctx, "for-each-ref", newestFirst,
		"--format=%(refname)%09%(ahead-behind:"+hash+")", "refs/heads/")
	if err != nil {
		return "", fmt.Errorf("compare the branches with %q: %w", source, err)
	}

	others, err := parseBranchDistances(out, source)
	if err != nil {
		return "", err
	}
	if len(others) == 0 {
		return "", nil
	}

	base, err := c.DefaultBaseBranch()
	isOther := slices.ContainsFunc(others, func(b branchDistance) bool { return b.name == base })
	if err != nil || !isOther {
		base = "" // no base branch: rule 2 breaks no tie, and it is no fallback
	}

	best := -1
	for i := range others {
		if others[i].sourceAhead == 0 {
			continue
		}
		// Strictly closer: of two equal branches the first, the newest, stays.
		if best < 0 || closerThan(&others[i], &others[best], base) {
			best = i
		}
	}

	switch {
	case best >= 0:
		return others[best].name, nil
	case base != "":
		return base, nil
	default:
		return others[0].name, nil
	}
}

// closerThan says whether a is strictly closer to the source than b.
func closerThan(a, b *branchDistance, base string) bool {
	if a.sourceAhead != b.sourceAhead {
		return a.sourceAhead < b.sourceAhead
	}
	if aBase, bBase := a.name == base, b.name == base; aBase != bBase {
		return aBase
	}

	return a.branchAhead < b.branchAhead
}

// parseBranchDistances reads the lines "<refname> TAB <ahead> SPACE <behind>"
// of for-each-ref, in their order, without the line of source. ahead-behind
// prints the commits the ref is ahead of the commit first: "source is ahead
// of the branch" is the second number.
func parseBranchDistances(out, source string) ([]branchDistance, error) {
	var others []branchDistance
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" { // no branch at all
			continue
		}
		ref, counts, _ := strings.Cut(line, "\t")
		name := strings.TrimPrefix(ref, "refs/heads/")
		if name == source {
			continue
		}

		ahead, behind, ok := strings.Cut(counts, " ")
		branchAhead, aerr := strconv.Atoi(ahead)
		sourceAhead, berr := strconv.Atoi(behind)
		if !ok || aerr != nil || berr != nil {
			return nil, fmt.Errorf("read the ahead-behind counts of branch %q: %q", name, counts)
		}
		others = append(others, branchDistance{name: name, sourceAhead: sourceAhead, branchAhead: branchAhead})
	}

	return others, nil
}
