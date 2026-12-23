//go:build unix

package pushflow

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/piprim/git-zf/git"
)

// Not parallel: it interrupts the test process. Without the interrupt context
// the signal ends it, and the tag is never deleted.
func TestPropose_TagInterrupt(t *testing.T) {
	for _, tc := range []struct {
		name string
		dry  git.PushOutcome
		ok   bool
	}{
		{"with the branch", git.PushOutcome{Kind: git.PushFastForward}, true},
		{"the tag alone", git.PushOutcome{Kind: git.PushUpToDate}, false},
	} {
		t.Run("an interrupt cancels the push, not the process: "+tc.name, func(t *testing.T) {
			p, g := newFake(), newFakeTagger()
			p.dry, p.dryOK = tc.dry, tc.ok
			g.onPush = func(ctx context.Context) error {
				if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
					return err
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Second):
					return errors.New("the push was not cancelled")
				}
			}
			err := Propose(t.Context(), p, Opts{Branch: "main", Tag: NewTagOffer(g, picks(t, "v0.21.5"), true)}, yes)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}
			if len(g.pushed) != 1 {
				t.Errorf("pushes = %v, want one", g.pushed)
			}
		})
	}
}
