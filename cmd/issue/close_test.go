package issue

import (
	"slices"
	"testing"

	"github.com/piprim/git-zf/cmd/cmdutil"
	"github.com/piprim/git-zf/config"
)

// TestMergeTargetCandidates pins the merge-target candidate rules: defaultBase
// leads the list (even when remote-only), the branch being closed is never
// offered, duplicates and empty names are dropped.
func TestMergeTargetCandidates(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		locals      []string
		closing     string
		defaultBase string
		want        []string
	}{
		{
			name:        "default base placed first and deduped against locals",
			locals:      []string{"other", "main", "second"},
			closing:     "ABC-1@feat@x",
			defaultBase: "main",
			want:        []string{"main", "other", "second"},
		},
		{
			name:        "closing branch excluded",
			locals:      []string{"main", "ABC-1@feat@x"},
			closing:     "ABC-1@feat@x",
			defaultBase: "main",
			want:        []string{"main"},
		},
		{
			name:        "remote-only default base included when absent from locals",
			locals:      []string{"X.2@feat@part"},
			closing:     "X.1@feat@other",
			defaultBase: "X@feat@big",
			want:        []string{"X@feat@big", "X.2@feat@part"},
		},
		{
			name:        "empty names skipped",
			locals:      []string{"", "main"},
			closing:     "ABC-1@feat@x",
			defaultBase: "main",
			want:        []string{"main"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := mergeTargetCandidates(tc.locals, tc.closing, tc.defaultBase)
			if !slices.Equal(got, tc.want) {
				t.Errorf("mergeTargetCandidates(%v, %q, %q) = %v, want %v",
					tc.locals, tc.closing, tc.defaultBase, got, tc.want)
			}
		})
	}
}

// TestCloseCmd_Flags pins the flags of `issue close`.
func TestCloseCmd_Flags(t *testing.T) {
	i := New(&config.AppConfig{})
	root := i.GetRootCmd()

	closeSub, _, err := root.Find([]string{"close"})
	if err != nil {
		t.Fatalf("find close subcommand: %v", err)
	}

	t.Run("close subcommand still defines --base", func(t *testing.T) {
		if closeSub.Flags().Lookup("base") == nil {
			t.Fatal("close subcommand lost its --base flag")
		}
	})

	t.Run("--base set on the close subcommand is still read", func(t *testing.T) {
		if err := closeSub.Flags().Set("base", "develop"); err != nil {
			t.Fatalf("set --base: %v", err)
		}
		if got := cmdutil.StringFlag(closeSub, "base"); got != "develop" {
			t.Errorf("StringFlag = %q, want %q", got, "develop")
		}
	})

	t.Run("a command without --base reads as empty", func(t *testing.T) {
		if got := cmdutil.StringFlag(root, "base"); got != "" {
			t.Errorf("StringFlag = %q, want empty", got)
		}
	})
}
