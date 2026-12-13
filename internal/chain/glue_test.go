package chain

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/piprim/git-zf/git"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// newRepo creates an empty repository with a user identity.
func newRepo(t *testing.T) *git.Client {
	t.Helper()

	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.name", "dev")
	runGit(t, dir, "config", "user.email", "dev@test.com")
	runGit(t, dir, "config", "commit.gpgsign", "false")

	c, err := git.NewClientAt(nil, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}

	return c
}

// writeBlobRef makes ref point at a JSON blob, the format before the chains.
func writeBlobRef(t *testing.T, c *git.Client, ref string) {
	t.Helper()

	dir := c.WorkingTreeRoot()
	cmd := exec.CommandContext(t.Context(), "git", "-C", dir, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(`{}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("hash-object: %v", err)
	}
	runGit(t, dir, "update-ref", ref, strings.TrimSpace(string(out)))
}

type toyOp struct {
	ID, Type string
	Parents  []string
}

func decodeToy(id string, parents []string, payload []byte) (toyOp, bool) {
	if string(payload) != "ok" {
		return toyOp{ID: id, Parents: parents}, false
	}

	return toyOp{ID: id, Parents: parents, Type: "ok"}, true
}

func TestEncode(t *testing.T) {
	t.Parallel()

	t.Run("keeps <, > and & and ends without a newline", func(t *testing.T) {
		t.Parallel()

		got, err := Encode("start", map[string]string{"author": "Ann <ann@test.com> & co"})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		if want := `{"author":"Ann <ann@test.com> & co"}`; string(got) != want {
			t.Errorf("Encode = %q, want %q", got, want)
		}
	})

	t.Run("a failure names the op type", func(t *testing.T) {
		t.Parallel()

		_, err := Encode("start", make(chan int))
		if err == nil || !strings.HasPrefix(err.Error(), "marshal start op: ") {
			t.Errorf("Encode error = %v, want one starting with %q", err, "marshal start op: ")
		}
	})
}

func TestDecode(t *testing.T) {
	t.Parallel()

	commits := []git.ChainCommit{
		{ID: "a", Payload: []byte("ok")},
		{ID: "b", Parents: []string{"a"}, Payload: []byte("junk")},
	}
	ops, warnings := Decode("review 42", commits, decodeToy)

	t.Run("a refused commit stays in the ops with its ID and parents", func(t *testing.T) {
		t.Parallel()

		if len(ops) != 2 {
			t.Fatalf("len(ops) = %d, want 2: %+v", len(ops), ops)
		}
		if ops[0].Type != "ok" {
			t.Errorf("ops[0] = %+v, want a decoded op", ops[0])
		}
		if ops[1].ID != "b" || !slices.Equal(ops[1].Parents, []string{"a"}) || ops[1].Type != "" {
			t.Errorf("ops[1] = %+v, want the refused commit b on top of a", ops[1])
		}
	})

	t.Run("and is named in one warning", func(t *testing.T) {
		t.Parallel()

		want := []string{"WARN: review 42: skipping malformed op b"}
		if !slices.Equal(warnings, want) {
			t.Errorf("warnings = %q, want %q", warnings, want)
		}
	})

	t.Run("no commit: no op, nil warnings", func(t *testing.T) {
		t.Parallel()

		ops, warnings := Decode("review 42", nil, decodeToy)
		if len(ops) != 0 || warnings != nil {
			t.Errorf("Decode(nil) = %+v, %#v, want no op and nil warnings", ops, warnings)
		}
	})

	t.Run("a label holding % is printed as is", func(t *testing.T) {
		t.Parallel()

		_, warnings := Decode("review 50%off", commits[1:], decodeToy)
		want := []string{"WARN: review 50%off: skipping malformed op b"}
		if !slices.Equal(warnings, want) {
			t.Errorf("warnings = %q, want %q", warnings, want)
		}
	})
}

func TestFamily_Name(t *testing.T) {
	t.Parallel()

	f := Family{Label: "branches of %s"}

	t.Run("a slug holding % is not read as a verb", func(t *testing.T) {
		t.Parallel()

		if got, want := f.Name("50%off"), "branches of 50%off"; got != want {
			t.Errorf("Name = %q, want %q", got, want)
		}
	})
}

func TestFamily_Read(t *testing.T) {
	t.Parallel()

	errLegacy := errors.New("old blob format")
	f := Family{Refs: git.ReviewRefs, Legacy: errLegacy, Label: "review %s"}
	c, ctx := newRepo(t), t.Context()

	t.Run("no chain: nil commits, no error", func(t *testing.T) {
		commits, err := f.Read(ctx, c, "42")
		if commits != nil || err != nil {
			t.Errorf("Read = %+v, %v, want nil, nil", commits, err)
		}
	})

	t.Run("a chain: its commits, the root first", func(t *testing.T) {
		root, err := c.WriteChainRoot(ctx, []byte(`{"n":1}`), "request", false)
		if err != nil {
			t.Fatalf("WriteChainRoot: %v", err)
		}
		if err := c.PublishChainRoot(ctx, git.ReviewRefs, "43", root); err != nil {
			t.Fatalf("PublishChainRoot: %v", err)
		}
		if _, err := c.AppendChainCommit(ctx, git.ReviewRefs, "43", []byte(`{"n":2}`), "approve", false); err != nil {
			t.Fatalf("AppendChainCommit: %v", err)
		}

		commits, err := f.Read(ctx, c, "43")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(commits) != 2 {
			t.Fatalf("len(commits) = %d, want 2", len(commits))
		}
		if commits[0].ID != root || string(commits[0].Payload) != `{"n":1}` {
			t.Errorf("commits[0] = %s %q, want the root %s", commits[0].ID, commits[0].Payload, root)
		}
	})

	t.Run("a blob: the legacy error, the slug printed as is", func(t *testing.T) {
		writeBlobRef(t, c, "refs/zf/reviews/50%off")

		commits, err := f.Read(ctx, c, "50%off")
		if commits != nil {
			t.Errorf("commits = %+v, want nil", commits)
		}
		if !errors.Is(err, errLegacy) {
			t.Fatalf("err = %v, want errLegacy", err)
		}
		if want := "review 50%off: old blob format"; err.Error() != want {
			t.Errorf("err = %q, want %q", err, want)
		}
	})
}
