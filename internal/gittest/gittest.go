// Package gittest holds test helpers for packages that drive real
// repositories. It imports nothing from this module, so any package's tests
// can use it.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// SSHSigner makes the repository at dir able to sign commits with a fresh SSH
// key and to verify them: gpg.format, user.signingkey and
// gpg.ssh.allowedSignersFile are set in its local configuration.
// commit.gpgsign is left as it is. The test is skipped when ssh-keygen is not
// installed.
func SSHSigner(t testing.TB, dir string) {
	t.Helper()

	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not installed")
	}

	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "key")
	run(t, keyDir, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "signer@test.com", "-f", key)

	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatalf("read public key: %v", err)
	}

	allowed := filepath.Join(keyDir, "allowed_signers")
	if err := os.WriteFile(allowed, append([]byte("signer@test.com "), pub...), 0o600); err != nil {
		t.Fatalf("write allowed signers: %v", err)
	}

	for _, kv := range [][2]string{
		{"gpg.format", "ssh"},
		{"user.signingkey", key + ".pub"},
		{"gpg.ssh.allowedSignersFile", allowed},
	} {
		run(t, dir, "git", "config", kv[0], kv[1])
	}
}

// SSHRemote makes git reach the bare repository at dir through any ssh URL, so
// a test can give a clone the URL of a forge. It sets the environment: the test
// cannot be parallel.
func SSHRemote(t *testing.T, dir string) {
	t.Helper()

	// The last argument is what the server would run: git-upload-pack or
	// git-receive-pack, then the path of the URL.
	const body = `#!/bin/sh
for last; do :; done
case "$last" in
git-upload-pack*) exec git upload-pack "$GITTEST_SSH_DIR" ;;
git-receive-pack*) exec git receive-pack "$GITTEST_SSH_DIR" ;;
esac
exit 1
`
	script := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil { //nolint:gosec // git executes it
		t.Fatalf("write the ssh stand-in: %v", err)
	}
	// The paths go through the environment: a shell reads both lines, and
	// t.TempDir keeps the spaces, & and $ of a test's name.
	t.Setenv("GITTEST_SSH_DIR", dir)
	t.Setenv("GITTEST_SSH_SCRIPT", script)
	t.Setenv("GIT_SSH_COMMAND", `"$GITTEST_SSH_SCRIPT"`)
	t.Setenv("GIT_SSH_VARIANT", "ssh") // otherwise git first runs the script with -G
}

// BareCopy returns a new bare repository holding what the one at dir holds: the
// upstream of a fork, for a test that needs the two apart.
func BareCopy(t testing.TB, dir string) string {
	t.Helper()

	dst := filepath.Join(t.TempDir(), "copy.git")
	run(t, dir, "git", "clone", "-q", "--bare", dir, dst)

	return dst
}

// RefuseOnce makes the bare repository at dir refuse the next push to ref, and
// take the ones after it.
func RefuseOnce(t testing.TB, dir, ref string) {
	t.Helper()

	hooks := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = '" + ref + "' ] && mkdir refused-once 2>/dev/null && exit 1\nexit 0\n"
	//nolint:gosec // git executes it
	if err := os.WriteFile(filepath.Join(hooks, "update"), []byte(script), 0o700); err != nil {
		t.Fatalf("write the update hook: %v", err)
	}
	run(t, dir, "git", "config", "core.hooksPath", hooks)
}

func run(t testing.TB, dir, name string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}
