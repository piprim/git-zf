package cmdutil

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
)

func TestIOForCmd(t *testing.T) {
	t.Parallel()

	var in, out, errOut bytes.Buffer
	cmd := &cobra.Command{Use: "x"}
	cmd.SetIn(&in)
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	t.Run("holds the command's three streams", func(t *testing.T) {
		t.Parallel()

		got := IOForCmd(cmd)
		if got.In != &in || got.Out != &out || got.Err != &errOut {
			t.Errorf("IOForCmd = %+v, want the command's in, out and err", got)
		}
	})

	t.Run("is a fresh value at each call", func(t *testing.T) {
		t.Parallel()

		if IOForCmd(cmd) == IOForCmd(cmd) {
			t.Error("two calls returned the same *pkg.IO: two clients would share one Spin")
		}
	})
}
