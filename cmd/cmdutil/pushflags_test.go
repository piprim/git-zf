package cmdutil

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAddPushFlags(t *testing.T) {
	t.Parallel()

	// newCmd is a command with the push flags; ran tells whether its action was
	// reached. It is executed, not only parsed: cobra checks the flag groups
	// between the two.
	newCmd := func(f *PushFlags, ran *bool, args ...string) *cobra.Command {
		cmd := &cobra.Command{
			Use: "x", SilenceUsage: true, SilenceErrors: true,
			RunE: func(*cobra.Command, []string) error {
				*ran = true

				return nil
			},
		}
		AddPushFlags(cmd, f)
		cmd.SetArgs(args)

		return cmd
	}

	for name, tc := range map[string]struct {
		args []string
		want PushFlags
	}{
		"no flag leaves the zero value": {[]string{}, PushFlags{}},
		"--push sets Push":              {[]string{"--push"}, PushFlags{Push: true}},
		"--no-push sets NoPush":         {[]string{"--no-push"}, PushFlags{NoPush: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got PushFlags
			var ran bool
			if err := newCmd(&got, &ran, tc.args...).Execute(); err != nil || !ran {
				t.Fatalf("err = %v, ran = %v, want the action to run", err, ran)
			}
			if got != tc.want {
				t.Errorf("flags = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("both are refused before the action runs", func(t *testing.T) {
		t.Parallel()

		var f PushFlags
		var ran bool
		err := newCmd(&f, &ran, "--push", "--no-push").Execute()
		if err == nil || !strings.Contains(err.Error(), "[push no-push] are set none of the others can be") {
			t.Errorf("err = %v, want the refusal of both flags", err)
		}
		if ran {
			t.Error("the action ran")
		}
	})

	t.Run("the usage texts are unchanged", func(t *testing.T) {
		t.Parallel()

		cmd := newCmd(new(PushFlags), new(bool))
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
