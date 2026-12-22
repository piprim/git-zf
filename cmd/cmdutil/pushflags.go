package cmdutil

import "github.com/spf13/cobra"

// PushFlags are the --push and --no-push flags of a command that ends with
// the push proposal.
type PushFlags struct{ Push, NoPush bool }

// AddPushFlags registers --push and --no-push on cmd, bound to f. Cobra refuses
// both given together before it runs the command: nothing is merged, committed
// or recorded.
func AddPushFlags(cmd *cobra.Command, f *PushFlags) {
	cmd.Flags().BoolVar(&f.Push, "push", false,
		"push the resulting branch to the remote after the action (skips the prompt)")
	cmd.Flags().BoolVar(&f.NoPush, "no-push", false, "skip the post-action push proposal")
	cmd.MarkFlagsMutuallyExclusive("push", "no-push")
}
