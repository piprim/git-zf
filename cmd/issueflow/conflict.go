package issueflow

import (
	"errors"
	"fmt"

	"github.com/piprim/git-zf/branch"
)

// rebuildVariantBranch is the pure half of the variant flow: b with the label
// the operator typed as its variant, in place of any b had. It reads the
// branch, not the issue's subject: a slug edited at the question is kept.
// Extracted so it can be unit-tested without the TUI.
func rebuildVariantBranch(b *branch.Branch, label string) (*branch.Branch, error) {
	if label == "" {
		return nil, errors.New("variant label is empty")
	}

	nb, err := b.WithSlug(b.Title(), label)
	if err != nil {
		return nil, fmt.Errorf("rebuild branch with variant: %w", err)
	}

	return nb, nil
}
