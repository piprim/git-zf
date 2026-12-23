package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: SSHRemote sets the environment.
func TestSSHRemote(t *testing.T) {
	// t.TempDir keeps & and $ of the test's name: the script's path holds them.
	t.Run("a path & a $name the shell would read", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "it's bare")
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		run(t, dir, "git", "init", "-q", "--bare", "-b", "main")
		SSHRemote(t, dir)

		out, err := exec.CommandContext(
			t.Context(), "git", "ls-remote", "--symref", "git@forge.test:any/where.git").CombinedOutput()
		if err != nil {
			t.Fatalf("ls-remote: %v\n%s", err, out)
		}
		if strings.TrimSpace(string(out)) != "" {
			t.Errorf("ls-remote = %q, want the empty repository", out)
		}
	})
}
