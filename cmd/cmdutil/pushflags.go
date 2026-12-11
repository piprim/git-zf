package cmdutil

import "github.com/spf13/cobra"

// PushFlags are the --push and --no-push flags of a command that ends with
// the push proposal. Both set is refused later, by pushflow.ResolveFlags.
type PushFlags struct{ Push, NoPush bool }

// AddPushFlags registers --push and --no-push on cmd, bound to f.
func AddPushFlags(cmd *cobra.Command, f *PushFlags) {
	cmd.Flags().BoolVar(&f.Push, "push", false,
		"push the resulting branch to the remote after the action (skips the prompt)")
	cmd.Flags().BoolVar(&f.NoPush, "no-push", false, "skip the post-action push proposal")
}
