package issueflow

import (
	"testing"

	"github.com/piprim/git-zf/branch"
)

func TestRebuildVariantBranch(t *testing.T) {
	t.Parallel()

	proposed, err := branch.New("ABC-42", "feat", "Add OAuth Login", "")
	if err != nil {
		t.Fatalf("branch.New: %v", err)
	}
	edited, err := proposed.WithSlug("login", "")
	if err != nil {
		t.Fatalf("WithSlug: %v", err)
	}
	editedTwo, err := proposed.WithSlug("login", "two")
	if err != nil {
		t.Fatalf("WithSlug: %v", err)
	}

	for _, tt := range []struct {
		name  string
		b     *branch.Branch
		label string
		want  string // "" = an error
	}{
		{"a label names a variant", proposed, "spike", "ABC-42@feat@add-oauth-login@spike"},
		{"a label that slugs to nothing is refused", proposed, "!!!", ""},
		{"an empty label is refused", proposed, "", ""},
		{"the variant is built on an edited slug", edited, "spike", "ABC-42@feat@login@spike"},
		{"a variant of the branch is replaced", editedTwo, "spike", "ABC-42@feat@login@spike"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rebuildVariantBranch(tt.b, tt.label)
			if tt.want == "" {
				if err == nil {
					t.Errorf("rebuildVariantBranch(%q, %q): no error", tt.b.Name(), tt.label)
				}

				return
			}
			if err != nil {
				t.Fatalf("rebuildVariantBranch(%q, %q): %v", tt.b.Name(), tt.label, err)
			}
			if got.Name() != tt.want {
				t.Errorf("Name() = %q, want %q", got.Name(), tt.want)
			}
		})
	}
}
