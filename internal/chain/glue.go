package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/piprim/git-zf/git"
)

// Encode returns the op.json bytes of op: JSON without HTML escaping, no
// trailing newline. A failure is "marshal <opType> op: <cause>".
func Encode(opType string, op any) ([]byte, error) {
	// The author is "Name <email>": keep the angle brackets readable.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(op); err != nil {
		return nil, fmt.Errorf("marshal %s op: %w", opType, err)
	}

	return bytes.TrimSpace(buf.Bytes()), nil
}

// Decode calls decode on each commit and returns every op, in the order of
// commits, and one "WARN: <label>: skipping malformed op <id>" per commit
// decode refused. warnings is nil when it refused none.
//
// decode is a family's DecodeOp. When it refuses a payload it still returns
// an op holding the commit's ID and parents: Order needs every commit to keep
// the chain connected, so a refused op is in ops like any other.
func Decode[Op any](
	label string, commits []git.ChainCommit,
	decode func(id string, parents []string, payload []byte) (Op, bool),
) (ops []Op, warnings []string) {
	ops = make([]Op, 0, len(commits))
	for _, commit := range commits {
		op, ok := decode(commit.ID, commit.Parents, commit.Payload)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("WARN: %s: skipping malformed op %s", label, commit.ID))
		}
		ops = append(ops, op)
	}

	return ops, warnings
}

// Family is a chain family keyed by issue slug: branches, reviews.
type Family struct {
	Refs git.ChainRefs
	// Legacy is what Read returns for a ref in the old blob format.
	Legacy error
	// Label names one chain in a message, with one %s for the slug:
	// "review %s".
	Label string
	// Merge builds the op.json of the commit that joins two diverged chains.
	Merge func(ctx context.Context, c *git.Client) ([]byte, error)
}

// Name names the chain of slug in a message.
func (f Family) Name(slug string) string { return fmt.Sprintf(f.Label, slug) }

// Read returns the commits of slug's chain, the root first. It returns
// (nil, nil) when slug has no chain, and f.Legacy when the ref is a blob.
func (f Family) Read(ctx context.Context, c *git.Client, slug string) ([]git.ChainCommit, error) {
	kind, err := c.ChainRefKind(ctx, f.Refs, slug)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name(slug), err)
	}

	switch kind {
	case git.ChainAbsent:
		return nil, nil
	case git.ChainLegacy:
		return nil, fmt.Errorf("%s: %w", f.Name(slug), f.Legacy)
	}

	commits, err := c.ReadChainCommits(ctx, f.Refs, slug)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name(slug), err)
	}

	return commits, nil
}

// Fetch fetches the remote's chains and reconciles the local ones with them,
// merging diverged chains. A failed fetch still reconciles; its error is
// returned after. silent prints nothing. No-op without a remote.
func (f Family) Fetch(ctx context.Context, c *git.Client, silent bool) error {
	payload, err := f.Merge(ctx, c)
	if err != nil {
		return err
	}

	return c.FetchChains(ctx, f.Refs, payload, silent) //nolint:wrapcheck // names the family already
}

// Push pushes the chain of slug. A rejected push (someone pushed first)
// triggers one fetch, merge and retry. No-op without a remote.
func (f Family) Push(ctx context.Context, c *git.Client, slug string) error {
	payload, err := f.Merge(ctx, c)
	if err != nil {
		return err
	}

	return c.PushChain(ctx, f.Refs, slug, payload) //nolint:wrapcheck // names the family already
}

// Sync fetches and reconciles every chain, then pushes the ones the remote
// does not have yet. No-op without a remote.
func (f Family) Sync(ctx context.Context, c *git.Client) error {
	payload, err := f.Merge(ctx, c)
	if err != nil {
		return err
	}

	return c.SyncChains(ctx, f.Refs, payload) //nolint:wrapcheck // names the family already
}
