package issue

import (
	"strings"
	"testing"

	"github.com/piprim/git-zf/config"
)

// TestStartCmd_Flags pins the flags of `issue start` and that the command
// runs as itself, the way a menu runs it (cmdutil.RunSub): no flag parsed.
func TestStartCmd_Flags(t *testing.T) {
	i := New(&config.AppConfig{})
	root := i.GetRootCmd()

	t.Run("start subcommand still defines --variant", func(t *testing.T) {
		startSub, _, err := root.Find([]string{"start"})
		if err != nil {
			t.Fatalf("find start subcommand: %v", err)
		}
		if startSub.Flags().Lookup("variant") == nil {
			t.Fatal("start subcommand lost its --variant flag")
		}
	})

	t.Run("start run as itself fails outside a repository", func(t *testing.T) {
		t.Chdir(t.TempDir()) // a directory outside any git repo

		startSub, _, err := root.Find([]string{"start"})
		if err != nil {
			t.Fatalf("find start subcommand: %v", err)
		}

		startSub.SetContext(t.Context())
		err = startSub.RunE(startSub, nil) // what a menu does
		if err == nil {
			t.Fatal("expected an error outside a git repo, got nil")
		}
		if !strings.Contains(err.Error(), "git repository") {
			t.Fatalf("expected a git-repository error, got: %v", err)
		}
	})
}
