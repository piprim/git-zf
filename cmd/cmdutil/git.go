package cmdutil

import (
	"fmt"

	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/internal/pkg"
	"github.com/spf13/cobra"
)

// IOForCmd returns a fresh *pkg.IO on cmd's streams. Never share one between
// two clients: a spinner replaces its Out and Err in place.
func IOForCmd(cmd *cobra.Command) *pkg.IO {
	return &pkg.IO{In: cmd.InOrStdin(), Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr()}
}

// NewClient builds a git.Client on ioStreams and pins the remote and the
// base branch from cfg when configured.
func NewClient(ioStreams *pkg.IO, cfg *config.AppConfig) (*git.Client, error) {
	c, err := git.NewClient(ioStreams)
	if err != nil {
		return nil, fmt.Errorf("not a git repository: %w", err)
	}
	if cfg.Branch.Remote != "" {
		c.SetRemote(cfg.Branch.Remote)
	}
	c.SetBaseBranch(cfg.Branch.Base)

	return c, nil
}

// NewMainClient opens the repository like NewClient and re-anchors the client
// on the main working tree when the command was typed inside a linked
// worktree. invokedFrom is the working-tree root of the directory the command
// was typed in, so callers can tell whether a worktree they remove is the one
// the user's shell is standing in.
func NewMainClient(
	ioStreams *pkg.IO, cfg *config.AppConfig,
) (mainClient *git.Client, invokedFrom string, err error) {
	c, err := NewClient(ioStreams, cfg)
	if err != nil {
		return nil, "", err
	}
	invokedFrom = c.WorkingTreeRoot()
	mainClient, err = c.MainTree()
	if err != nil {
		return nil, "", fmt.Errorf("resolve main working tree: %w", err)
	}

	return mainClient, invokedFrom, nil
}

// NewClientForCmd is NewClient on cmd's streams.
func NewClientForCmd(cmd *cobra.Command, cfg *config.AppConfig) (*git.Client, error) {
	return NewClient(IOForCmd(cmd), cfg)
}

// NewMainClientForCmd is NewMainClient on cmd's streams.
func NewMainClientForCmd(
	cmd *cobra.Command, cfg *config.AppConfig,
) (mainClient *git.Client, invokedFrom string, err error) {
	return NewMainClient(IOForCmd(cmd), cfg)
}
