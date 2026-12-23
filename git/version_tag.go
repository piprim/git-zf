package git

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// versionRE is SemVer 2.0 with an optional lowercase v.
var versionRE = regexp.MustCompile(`^(v?)(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(-(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*)?` +
	`(\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?$`)

// versionLikeRE is what a mistyped version starts with.
var versionLikeRE = regexp.MustCompile(`^(?:[vV]\.?\d|\d+\.)`)

// version is a well-formed version tag without a suffix: 1.2.3 or v1.2.3.
type version struct {
	prefix  string    // "v" or ""
	numbers [3]uint64 // major, minor, patch
}

func (v version) String() string {
	return fmt.Sprintf("%s%d.%d.%d", v.prefix, v.numbers[0], v.numbers[1], v.numbers[2])
}

// readVersion reads a version and its suffix (pre-release and build, "" for
// none). ok is false for a name that is not one, or a number over 64 bits.
func readVersion(name string) (v version, suffix string, ok bool) {
	m := versionRE.FindStringSubmatch(name)
	if m == nil {
		return version{}, "", false
	}

	v.prefix = m[1]
	for i := range v.numbers {
		n, err := strconv.ParseUint(m[2+i], 10, 64)
		if err != nil {
			return version{}, "", false
		}
		v.numbers[i] = n
	}

	return v, m[5] + m[6], true
}

// parseVersion reads a well-formed version tag; one with a suffix is not.
func parseVersion(name string) (version, bool) {
	v, suffix, ok := readVersion(name)

	return v, ok && suffix == ""
}

// lastVersion returns the highest well-formed version of tags. The versions
// are compared as numbers; of 1.2.3 and v1.2.3 the one with the v wins.
func lastVersion(tags []string) (last version, found bool) {
	for _, tag := range tags {
		v, ok := parseVersion(tag)
		if !ok {
			continue
		}
		order := slices.Compare(v.numbers[:], last.numbers[:])
		if !found || order > 0 || (order == 0 && v.prefix != "") {
			last, found = v, true
		}
	}

	return last, found
}

// NextVersion is one proposal: the tag's name and its level.
type NextVersion struct {
	Name  string
	Level string // "patch", "minor" or "major"
}

// nextVersions returns the versions that follow last, without those refused
// says a tag cannot be named, nor those whose number would overflow.
func nextVersions(last version, refused func(name string) bool) []NextVersion {
	var next []NextVersion
	for i, level := range []string{"patch", "minor", "major"} {
		at := len(last.numbers) - 1 - i // the number that moves; those after it go back to 0
		if last.numbers[at] == math.MaxUint64 {
			continue
		}
		v := last
		v.numbers[at]++
		clear(v.numbers[at+1:])
		if name := v.String(); !refused(name) {
			next = append(next, NextVersion{Name: name, Level: level})
		}
	}

	return next
}

// tagNameError returns why no tag can be given that name beside tags and
// branches, nil when one can. What `git check-ref-format` says is not asked
// here.
func tagNameError(name string, tags, branches []string) error {
	// git reads "@" as HEAD.
	if name == "" || name == "HEAD" || name == "@" || strings.HasPrefix(name, "-") {
		return invalidTagName(name)
	}
	if slices.Contains(tags, name) {
		return fmt.Errorf("the tag %q exists already", name)
	}
	if slices.Contains(branches, name) {
		return fmt.Errorf("%q is the name of a branch", name)
	}
	for _, tag := range tags {
		if strings.HasPrefix(tag, name+"/") || strings.HasPrefix(name, tag+"/") {
			return fmt.Errorf("the tag %q exists: git cannot store both", tag)
		}
	}
	if _, _, ok := readVersion(name); !ok && versionLikeRE.MatchString(name) {
		return fmt.Errorf("%q looks like a version but is not a version: "+
			"1.2.3 or v1.2.3, then an optional -suffix", name)
	}

	return nil
}

func invalidTagName(name string) error { return fmt.Errorf("%q is not a valid tag name", name) }

// VersionTags is what the tag question needs to know of a branch.
type VersionTags struct {
	Last   string        // highest well-formed version in its history, "" for none
	Tagged bool          // its tip has a well-formed version tag
	Next   []NextVersion // in the order patch, minor, major
}

// VersionTags reads the version tags of the local branch: local work only.
func (c *Client) VersionTags(ctx context.Context, branch string) (VersionTags, error) {
	// The full ref: a tag may have the branch's name.
	ref := "refs/heads/" + branch

	merged, err := c.tagNames(ctx, "--merged="+ref)
	if err != nil {
		return VersionTags{}, err
	}
	last, ok := lastVersion(merged)
	if !ok {
		return VersionTags{}, nil
	}

	onTip, err := c.tagNames(ctx, "--points-at="+ref)
	if err != nil {
		return VersionTags{}, err
	}
	_, tagged := lastVersion(onTip)

	tags, err := c.tagNames(ctx)
	if err != nil {
		return VersionTags{}, err
	}
	branches, err := c.LocalBranchNames()
	if err != nil {
		return VersionTags{}, err
	}
	remotes, err := c.RemoteBranchNames()
	if err != nil {
		return VersionTags{}, err
	}
	branches = append(branches, remotes...)

	return VersionTags{
		Last:   last.String(),
		Tagged: tagged,
		Next:   nextVersions(last, func(name string) bool { return tagNameError(name, tags, branches) != nil }),
	}, nil
}

// TagNameCheck reads the tags and branches once, the remote's included, and
// returns the check of a typed name: nil, or the reason it is refused. The
// check never asks the remote: it runs inside a form. When the remote does not
// answer, its branches are those of the last fetch.
func (c *Client) TagNameCheck(ctx context.Context) (func(name string) error, error) {
	tags, err := c.tagNames(ctx)
	if err != nil {
		return nil, err
	}
	branches, err := c.LocalBranchNames()
	if err != nil {
		return nil, err
	}

	onRemote, err := c.LsRemoteBranches(ctx)
	switch {
	case err == nil:
		for name := range onRemote {
			branches = append(branches, name)
		}
	case ctx.Err() != nil:
		// The fallback takes no context and would succeed.
		return nil, fmt.Errorf("read the remote's branches: %w", ctx.Err())
	default:
		known, err := c.RemoteBranchNames()
		if err != nil {
			return nil, err
		}
		branches = append(branches, known...)
	}

	return func(name string) error {
		if ok, err := c.succeeds(ctx, "check-ref-format", "refs/tags/"+name); err != nil || !ok {
			return invalidTagName(name)
		}

		return tagNameError(name, tags, branches)
	}, nil
}

// tagNames returns the short names of the tags for-each-ref keeps with filter.
func (c *Client) tagNames(ctx context.Context, filter ...string) ([]string, error) {
	args := append([]string{"for-each-ref", "--format=%(refname)"}, filter...) //nolint:goconst // a git subcommand
	out, err := c.output(ctx, append(args, "refs/tags/")...)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}

	names := strings.Fields(out)
	for i, ref := range names {
		names[i] = strings.TrimPrefix(ref, "refs/tags/")
	}

	return names, nil
}

// PushBranchAndTag creates tag on the tip of branch and pushes both, or
// neither: a remote without atomic pushes refuses.
func (c *Client) PushBranchAndTag(ctx context.Context, branch, tag string) error {
	return c.pushNewTag(ctx, branch, tag, true)
}

// PushTagAlone creates tag on the tip of branch and pushes it alone.
func (c *Client) PushTagAlone(ctx context.Context, branch, tag string) error {
	return c.pushNewTag(ctx, branch, tag, false)
}

// pushNewTag creates tag, lightweight, on the tip of branch and pushes it, in
// one atomic push with the branch when withBranch is set. The tag is deleted
// when the push fails; one that existed before is an error, and is left alone.
func (c *Client) pushNewTag(ctx context.Context, branch, tag string, withBranch bool) error {
	if tag == "" || strings.HasPrefix(tag, "-") {
		return invalidTagName(tag)
	}

	// Asked before any ref is touched.
	remote, err := c.Remote()
	if err != nil {
		return fmt.Errorf("resolve remote: %w", err)
	}
	if remote == "" {
		return errors.New("no remote to push to")
	}

	branchRef := "refs/heads/" + branch
	tip, err := c.ResolveRef(branchRef)
	if err != nil {
		return err
	}
	// --no-sign: with tag.gpgSign git would open an editor for a message.
	if _, err := c.output(ctx, "tag", "--no-sign", "--", tag, tip.String()); err != nil {
		return fmt.Errorf("create tag %s: %w", tag, err)
	}

	ref := "refs/tags/" + tag
	// --no-follow-tags: with push.followTags other annotated tags would go too.
	var pushErr error
	if withBranch {
		pushErr = c.runInteractive(ctx, c.root,
			"push", "--atomic", "--no-follow-tags", remote, fullRefspec(branchRef), fullRefspec(ref))
	} else {
		pushErr = c.runInteractive(ctx, c.root, "push", "--no-follow-tags", remote, fullRefspec(ref))
	}
	if pushErr == nil {
		return nil
	}

	// With the hash only the tag just made goes. WithoutCancel: a ctrl+c during
	// the push must not leave it there.
	if _, err := c.output(context.WithoutCancel(ctx), "update-ref", "-d", ref, tip.String()); err != nil {
		fmt.Fprintf(c.errWriter(), "warning: tag %s was not deleted, run `git tag -d %s`: %v\n", tag, tag, err)
	}
	// git wrote its reason straight to the terminal: it is not known here,
	// unless the user cancelled the push.
	if ctx.Err() == nil {
		fmt.Fprintf(c.errWriter(), "hint: if the tag is already on %s, run `git fetch %s --tags`\n", remote, remote)
	}

	return pushErr
}
