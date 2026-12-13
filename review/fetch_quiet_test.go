package review

import (
	"bytes"
	"testing"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
)

func TestFetchQuiet(t *testing.T) {
	t.Parallel()

	t.Run("fetches like Fetch", func(t *testing.T) {
		t.Parallel()

		origin := newOrigin(t)
		dev, other := newRepo(t, "dev", origin), newRepo(t, "other", origin)
		ctx := t.Context()

		mustAppend(t, dev, "42", Op{Type: OpRequest, FeatureSHA: "f1"})
		if err := Push(ctx, dev, "42"); err != nil {
			t.Fatalf("Push: %v", err)
		}
		if err := FetchQuiet(ctx, other); err != nil {
			t.Fatalf("FetchQuiet: %v", err)
		}
		if got := mustLoad(t, other, "42"); got.Status != StatusInReview {
			t.Errorf("Load = %+v", got)
		}
	})

	t.Run("prints nothing when the remote is down", func(t *testing.T) {
		t.Parallel()

		dir := newRepo(t, "dev", "/nonexistent/origin.git").WorkingTreeRoot()
		var out, errOut bytes.Buffer
		c, err := git.NewClientAt(&pkg.IO{Out: &out, Err: &errOut}, dir)
		if err != nil {
			t.Fatalf("NewClientAt: %v", err)
		}

		err = FetchQuiet(t.Context(), c)
		if err == nil {
			t.Error("FetchQuiet returned no error for a dead remote")
		}
		if out.Len()+errOut.Len() != 0 {
			t.Errorf("printed %q / %q, want nothing", out.String(), errOut.String())
		}
	})
}
