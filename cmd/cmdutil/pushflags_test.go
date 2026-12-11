package cmdutil

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestAddPushFlags(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, args ...string) (PushFlags, *cobra.Command) {
		t.Helper()

		var f PushFlags
		cmd := &cobra.Command{Use: "x"}
		AddPushFlags(cmd, &f)
		if err := cmd.ParseFlags(args); err != nil {
			t.Fatalf("parse %v: %v", args, err)
		}

		return f, cmd
	}

	for name, tc := range map[string]struct {
		args []string
		want PushFlags
	}{
		"no flag leaves the zero value": {nil, PushFlags{}},
		"--push sets Push":              {[]string{"--push"}, PushFlags{Push: true}},
		"--no-push sets NoPush":         {[]string{"--no-push"}, PushFlags{NoPush: true}},
		"both are kept for ResolveFlags to refuse": {
			[]string{"--push", "--no-push"}, PushFlags{Push: true, NoPush: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got, _ := parse(t, tc.args...); got != tc.want {
				t.Errorf("flags = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("the usage texts are unchanged", func(t *testing.T) {
		t.Parallel()

		_, cmd := parse(t)
		for flag, want := range map[string]string{
			"push":    "push the resulting branch to the remote after the action (skips the prompt)",
			"no-push": "skip the post-action push proposal",
		} {
			if f := cmd.Flags().Lookup(flag); f == nil || f.Usage != want {
				t.Errorf("--%s = %+v, want usage %q", flag, f, want)
			}
		}
	})
}
