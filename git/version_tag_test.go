package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piprim/git-zf/internal/pkg"
)

func TestLastVersion(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		tags string
		want string
	}{
		{"strays are ignored", "v0.21.4 v.0.21.5 v14.0 v0.22.0-rc.1 beta", "v0.21.4"},
		{"compared as numbers, not text", "v0.9.0 v0.10.0", "v0.10.0"},
		{"a backport hides nothing", "v0.20.0 v0.19.1", "v0.20.0"},
		{"no v", "1.2.3", "1.2.3"},
		{"a well-formed accident wins", "v0.21.4 v14.0.0", "v14.0.0"},
		{"the same number twice, v last", "1.2.3 v1.2.3", "v1.2.3"},
		{"the same number twice, v first", "v1.2.3 1.2.3", "v1.2.3"},
		{"out of 64 bits", "v99999999999999999999999.0.0", ""},
		{"a leading zero", "v01.2.3", ""},
		{"a capital V", "V0.21.5", ""},
		{"a build suffix", "v1.2.3+build.5", ""},
		{"no tag", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ""
			if v, ok := lastVersion(strings.Fields(tc.tags)); ok {
				got = v.String()
			}
			if got != tc.want {
				t.Errorf("lastVersion(%s) = %q, want %q", tc.tags, got, tc.want)
			}
		})
	}
}

func TestNextVersions(t *testing.T) {
	t.Parallel()

	const top = "18446744073709551615" // the highest 64-bit number

	for _, tc := range []struct {
		name    string
		last    string
		refused []string
		want    []NextVersion
	}{
		{
			name: "patch, minor, major", last: "v0.21.4",
			want: []NextVersion{{"v0.21.5", "patch"}, {"v0.22.0", "minor"}, {"v1.0.0", "major"}},
		},
		{
			name: "the absence of v is kept", last: "1.2.3",
			want: []NextVersion{{"1.2.4", "patch"}, {"1.3.0", "minor"}, {"2.0.0", "major"}},
		},
		{
			name: "a refused one is left out", last: "v0.21.4", refused: []string{"v0.22.0"},
			want: []NextVersion{{"v0.21.5", "patch"}, {"v1.0.0", "major"}},
		},
		{
			name: "the three refused", last: "v0.21.4", refused: []string{"v0.21.5", "v0.22.0", "v1.0.0"},
		},
		{
			name: "the patch would overflow", last: "v1.2." + top,
			want: []NextVersion{{"v1.3.0", "minor"}, {"v2.0.0", "major"}},
		},
		{
			name: "the minor would overflow", last: "v1." + top + ".3",
			want: []NextVersion{{"v1." + top + ".4", "patch"}, {"v2.0.0", "major"}},
		},
		{
			name: "the major would overflow", last: "v" + top + ".2.3",
			want: []NextVersion{{"v" + top + ".2.4", "patch"}, {"v" + top + ".3.0", "minor"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			last, ok := parseVersion(tc.last)
			if !ok {
				t.Fatalf("parseVersion(%q) refused it", tc.last)
			}
			got := nextVersions(last, func(name string) bool { return slices.Contains(tc.refused, name) })
			if !slices.Equal(got, tc.want) {
				t.Errorf("nextVersions(%s) = %v, want %v", tc.last, got, tc.want)
			}
		})
	}
}

func TestTagNameError(t *testing.T) {
	t.Parallel()

	tags := []string{"release", "foo/bar", "v0.21.4"}
	branches := []string{"master", "feat/x"}

	for _, name := range []string{
		"v0.22.0-rc.1", "v0.22.0", "1.2.3", "v1.2.3+build.5", "beta", "2026-12-23", "foo/baz", "version-2",
	} {
		t.Run("accepts "+name, func(t *testing.T) {
			t.Parallel()

			if err := tagNameError(name, tags, branches); err != nil {
				t.Errorf("tagNameError(%q) = %v, want nil", name, err)
			}
		})
	}

	for _, tc := range []struct{ name, want string }{
		{"v.0.21.5", "not a version"},
		{"V0.21.5", "not a version"},
		{"v14.0", "not a version"},
		{"v1.2.3.4", "not a version"},
		{"v01.2.3", "not a version"},
		{"v1.2.3-", "not a version"},
		{"2026.12", "not a version"},
		{"v1.2.3-01", "not a version"},
		{"v99999999999999999999999.0.0", "not a version"},
		{"HEAD", "not a valid tag name"},
		{"@", "not a valid tag name"},
		{"-x", "not a valid tag name"},
		{"v0.21.4", "exists"},
		{"master", "branch"},
		{"feat/x", "branch"},
		{"release/1", `"release"`},
		{"foo", `"foo/bar"`},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			t.Parallel()

			err := tagNameError(tc.name, tags, branches)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("tagNameError(%q) = %v, want it to say %q", tc.name, err, tc.want)
			}
		})
	}
}

// commitFile records a new file on the branch checked out in dir.
func commitFile(t *testing.T, dir, name string) {
	t.Helper()
	writeFile(t, dir, name, name+"\n")
	mustGit(t, dir, "add", name)
	mustGit(t, dir, "commit", "-q", "-m", "feat: "+name)
}

func TestVersionTags(t *testing.T) {
	t.Parallel()

	// read is VersionTags of main, whatever is checked out.
	read := func(t *testing.T, c *Client) VersionTags {
		t.Helper()
		got, err := c.VersionTags(t.Context(), "main")
		if err != nil {
			t.Fatalf("VersionTags: %v", err)
		}

		return got
	}

	t.Run("stray tags around the last version", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "v0.21.4")
		commitFile(t, dir, "a.txt")
		mustGit(t, dir, "tag", "v.0.21.5")
		mustGit(t, dir, "tag", "v14.0")
		if got := read(t, c); got.Last != "v0.21.4" || got.Tagged {
			t.Errorf("got %+v, want last v0.21.4 and an untagged tip", got)
		}
	})

	t.Run("an annotated version tag on the tip", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "-a", "-m", "release", "v0.21.4")
		if got := read(t, c); got.Last != "v0.21.4" || !got.Tagged {
			t.Errorf("got %+v, want last v0.21.4 on the tip", got)
		}
	})

	t.Run("a pre-release on the tip is no version tag", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "v0.21.4")
		commitFile(t, dir, "a.txt")
		mustGit(t, dir, "tag", "v0.22.0-rc.1")
		if got := read(t, c); got.Last != "v0.21.4" || got.Tagged {
			t.Errorf("got %+v, want last v0.21.4 and an untagged tip", got)
		}
	})

	t.Run("a merged backport", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "switch", "-q", "-c", "side")
		mustGit(t, dir, "switch", "-q", "main")
		commitFile(t, dir, "a.txt")
		mustGit(t, dir, "tag", "v0.20.0")
		mustGit(t, dir, "switch", "-q", "side")
		commitFile(t, dir, "b.txt")
		mustGit(t, dir, "tag", "v0.19.1")
		mustGit(t, dir, "switch", "-q", "main")
		mustGit(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
		if got := read(t, c); got.Last != "v0.20.0" || got.Tagged {
			t.Errorf("got %+v, want last v0.20.0 and an untagged tip", got)
		}
	})

	t.Run("a version on an unmerged branch", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "v0.21.4")
		mustGit(t, dir, "switch", "-q", "-c", "side")
		commitFile(t, dir, "a.txt")
		mustGit(t, dir, "tag", "v0.21.5")
		got := read(t, c)
		want := []NextVersion{{"v0.22.0", "minor"}, {"v1.0.0", "major"}}
		if got.Last != "v0.21.4" || !slices.Equal(got.Next, want) {
			t.Errorf("got %+v, want last v0.21.4 and next %v", got, want)
		}
	})

	t.Run("a branch or tags under it take a proposal", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "v0.21.4")
		mustGit(t, dir, "branch", "v1.0.0")
		mustGit(t, dir, "tag", "v0.22.0/x")
		want := []NextVersion{{"v0.21.5", "patch"}}
		if got := read(t, c); !slices.Equal(got.Next, want) {
			t.Errorf("next = %v, want %v", got.Next, want)
		}
	})

	t.Run("a tag named main, on an older commit", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "main")
		commitFile(t, dir, "a.txt")
		mustGit(t, dir, "tag", "v0.21.4")
		if got := read(t, c); got.Last != "v0.21.4" || !got.Tagged {
			t.Errorf("got %+v, want last v0.21.4 on the tip", got)
		}
	})

	t.Run("no version tag", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "tag", "v14.0")
		if got := read(t, c); got.Last != "" || got.Tagged || len(got.Next) != 0 {
			t.Errorf("got %+v, want nothing", got)
		}
	})
}

func TestTagNameCheck(t *testing.T) {
	t.Parallel()

	// refused runs the check of c on name and wants the reason want.
	refused := func(t *testing.T, c *Client, name, want string) {
		t.Helper()
		check, err := c.TagNameCheck(t.Context())
		if err != nil {
			t.Fatalf("TagNameCheck: %v", err)
		}
		if err := check(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("check(%q) = %v, want it to say %q", name, err, want)
		}
	}

	t.Run("a free name passes", func(t *testing.T) {
		t.Parallel()
		c, _, _ := newDiskRepoWithOrigin(t)
		check, err := c.TagNameCheck(t.Context())
		if err != nil {
			t.Fatalf("TagNameCheck: %v", err)
		}
		if err := check("v0.22.0-rc.1"); err != nil {
			t.Errorf("check: %v", err)
		}
	})

	t.Run("a local branch", func(t *testing.T) {
		t.Parallel()
		c, dir, _ := newDiskRepoWithOrigin(t)
		mustGit(t, dir, "branch", "topic")
		refused(t, c, "topic", "is the name of a branch")
	})

	t.Run("a branch of the remote never fetched here", func(t *testing.T) {
		t.Parallel()
		c, _, origin := newDiskRepoWithOrigin(t)
		pushBranchFromFreshClone(t, origin, "theirs")
		refused(t, c, "theirs", "is the name of a branch")
	})

	for _, name := range []string{"a b", "a..b", "x.lock"} {
		t.Run("git refuses "+name, func(t *testing.T) {
			t.Parallel()
			c, _, _ := newDiskRepoWithOrigin(t)
			refused(t, c, name, "not a valid tag name")
		})
	}

	t.Run("the remote is gone", func(t *testing.T) {
		t.Parallel()
		c, dir, origin := newDiskRepoWithOrigin(t)
		pushBranchFromFreshClone(t, origin, "theirs")
		mustGit(t, dir, "fetch", "-q")
		mustGit(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
		refused(t, c, "theirs", "is the name of a branch")
	})

	t.Run("a cancelled context", func(t *testing.T) {
		t.Parallel()
		c, _, _ := newDiskRepoWithOrigin(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		check, err := c.TagNameCheck(ctx)
		if !errors.Is(err, context.Canceled) || check != nil {
			t.Errorf("got check set=%v, err %v; want no check and context.Canceled", check != nil, err)
		}
	})
}

const (
	pickedTag = "v0.2.0"
	fetchHint = "hint: if the tag is already on origin, run `git fetch origin --tags`\n"
)

// tagPushRig is a clone of a bare origin whose main is one commit ahead.
type tagPushRig struct {
	c           *Client
	dir, origin string
	errOut      *bytes.Buffer // what the client wrote on Err, git included
	was         string        // origin's main
	tip         string        // the clone's main
}

func newTagPushRig(t *testing.T) *tagPushRig {
	t.Helper()
	_, dir, origin := newDiskRepoWithOrigin(t)
	r := &tagPushRig{dir: dir, origin: origin, errOut: &bytes.Buffer{}}
	r.was = refAt(t, origin, "refs/heads/main")
	commitFile(t, dir, "ahead.txt")
	r.tip = refAt(t, dir, "refs/heads/main")

	c, err := NewClientAt(&pkg.IO{In: strings.NewReader(""), Out: &bytes.Buffer{}, Err: r.errOut}, dir)
	if err != nil {
		t.Fatalf("NewClientAt: %v", err)
	}
	r.c = c

	return r
}

// hook installs a pre-push hook, whatever core.hooksPath the user has.
func (r *tagPushRig) hook(t *testing.T, script string) {
	t.Helper()
	hooks := filepath.Join(r.dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, r.dir, "config", "core.hooksPath", hooks)
}

// tagElsewhere pushes the picked tag from a second clone, on another commit.
func (r *tagPushRig) tagElsewhere(t *testing.T) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	mustGit(t, r.dir, "clone", "-q", r.origin, other)
	mustGit(t, other, "tag", "--no-sign", pickedTag)
	mustGit(t, other, "push", "-q", "origin", "refs/tags/"+pickedTag)
}

// wantNothingPushed checks that origin did not move and got no picked tag.
func (r *tagPushRig) wantNothingPushed(t *testing.T) {
	t.Helper()
	if got := refAt(t, r.origin, "refs/heads/main"); got != r.was {
		t.Errorf("origin's main moved from %s to %s", r.was, got)
	}
	if got := refAt(t, r.origin, "refs/tags/"+pickedTag); got != "" {
		t.Errorf("origin got the tag, at %s", got)
	}
}

func (r *tagPushRig) wantNoLocalTag(t *testing.T) {
	t.Helper()
	if got := refAt(t, r.dir, "refs/tags/"+pickedTag); got != "" {
		t.Errorf("the tag was left behind, at %s", got)
	}
}

func TestPushBranchAndTag(t *testing.T) {
	t.Parallel()

	t.Run("both arrive", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "switch", "-q", "-c", "elsewhere", r.was)
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err != nil {
			t.Fatalf("PushBranchAndTag: %v", err)
		}
		for _, ref := range []string{"refs/heads/main", "refs/tags/" + pickedTag} {
			if got := refAt(t, r.origin, ref); got != r.tip {
				t.Errorf("origin's %s is at %q, want the tip of main %s", ref, got, r.tip)
			}
		}
		if got := rev(t, r.c, "cat-file", "-t", pickedTag); got != "commit" {
			t.Errorf("the tag is a %s, want a lightweight one", got)
		}
	})

	t.Run("refused by a tag that exists on the remote", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		r.tagElsewhere(t)
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err == nil {
			t.Error("want the push's error")
		}
		if got := refAt(t, r.origin, "refs/heads/main"); got != r.was {
			t.Errorf("origin's main moved from %s to %s", r.was, got)
		}
		r.wantNoLocalTag(t)
		if !strings.HasSuffix(r.errOut.String(), fetchHint) {
			t.Errorf("Err does not end with the hint: %q", r.errOut)
		}
	})

	t.Run("a cancelled context", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mark := filepath.Join(t.TempDir(), "mark")
		// Redirected: a hook that holds the pipes would hold Wait.
		r.hook(t, "exec >/dev/null 2>&1; touch '"+mark+"'; sleep 5")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			defer cancel()
			for range 500 {
				if _, err := os.Stat(mark); err == nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		if err := r.c.PushBranchAndTag(ctx, "main", pickedTag); err == nil {
			t.Error("want an error")
		}
		if _, err := os.Stat(mark); err != nil {
			t.Fatalf("the push never reached the hook: %v", err)
		}
		if strings.Contains(r.errOut.String(), fetchHint) {
			t.Errorf("the hint was given for a push the user cancelled: %q", r.errOut)
		}
		r.wantNoLocalTag(t)
		r.wantNothingPushed(t)
	})

	t.Run("tag.gpgSign makes no signed tag", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "config", "tag.gpgSign", "true")
		mustGit(t, r.dir, "config", "gpg.program", "false")
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err != nil {
			t.Fatalf("PushBranchAndTag: %v", err)
		}
		if got := refAt(t, r.origin, "refs/tags/"+pickedTag); got != r.tip {
			t.Errorf("origin's tag is at %q, want the commit %s", got, r.tip)
		}
	})

	t.Run("push.followTags sends no other tag", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "config", "push.followTags", "true")
		mustGit(t, r.dir, "tag", "--no-sign", "-a", "-m", "mine", "unrelated")
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err != nil {
			t.Fatalf("PushBranchAndTag: %v", err)
		}
		if got := tagsIn(t, r.origin); !slices.Equal(got, []string{pickedTag}) {
			t.Errorf("origin's tags = %v, want the picked one alone", got)
		}
	})

	t.Run("a remote without atomic pushes", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.origin, "config", "receive.advertiseAtomic", "false")
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err == nil {
			t.Error("want git's refusal")
		}
		r.wantNoLocalTag(t)
		r.wantNothingPushed(t)
	})

	t.Run("the tag exists here already", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "tag", "--no-sign", pickedTag, r.was)
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err == nil {
			t.Error("want an error")
		}
		if got := refAt(t, r.dir, "refs/tags/"+pickedTag); got != r.was {
			t.Errorf("the tag is at %q, want it untouched at %s", got, r.was)
		}
		r.wantNothingPushed(t)
		if strings.Contains(r.errOut.String(), "hint: if the tag") {
			t.Errorf("a hint about the remote: %q", r.errOut)
		}
	})

	t.Run("no remote", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "remote", "remove", "origin")
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err == nil {
			t.Error("want an error: nothing was pushed")
		}
		r.wantNoLocalTag(t)
	})

	t.Run("two remotes, none named origin", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		mustGit(t, r.dir, "remote", "rename", "origin", "one")
		mustGit(t, r.dir, "remote", "add", "two", r.origin)
		if err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag); err == nil {
			t.Error("want an error: no remote was chosen")
		}
		r.wantNoLocalTag(t)
		r.wantNothingPushed(t)
	})

	for _, name := range []string{"-f", "-d", ""} {
		t.Run("not a tag name: "+name, func(t *testing.T) {
			t.Parallel()
			r := newTagPushRig(t)
			mustGit(t, r.dir, "tag", "--no-sign", "kept")
			err := r.c.PushBranchAndTag(t.Context(), "main", name)
			if err == nil || !strings.Contains(err.Error(), "not a valid tag name") {
				t.Errorf("err = %v, want not a valid tag name", err)
			}
			if got := tagsIn(t, r.dir); !slices.Equal(got, []string{"kept"}) {
				t.Errorf("local tags = %v, want them untouched", got)
			}
			r.wantNothingPushed(t)
		})
	}

	t.Run("the deletion fails", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		lock := filepath.Join(r.dir, ".git", "refs", "tags", pickedTag+".lock")
		r.hook(t, "touch '"+lock+"'; exit 1")
		err := r.c.PushBranchAndTag(t.Context(), "main", pickedTag)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || strings.Contains(err.Error(), "deleted") {
			t.Errorf("err = %v, want the push's", err)
		}
		if out := r.errOut.String(); !strings.Contains(out, "warning: tag "+pickedTag+" was not deleted") {
			t.Errorf("Err holds no warning naming the tag: %q", out)
		}
	})
}

func TestPushTagAlone(t *testing.T) {
	t.Parallel()

	t.Run("arrives, the branch is not pushed", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		if err := r.c.PushTagAlone(t.Context(), "main", pickedTag); err != nil {
			t.Fatalf("PushTagAlone: %v", err)
		}
		if got := refAt(t, r.origin, "refs/tags/"+pickedTag); got != r.tip {
			t.Errorf("origin's tag is at %q, want %s", got, r.tip)
		}
		if got := refAt(t, r.origin, "refs/heads/main"); got != r.was {
			t.Errorf("origin's main moved from %s to %s", r.was, got)
		}
	})

	t.Run("refused by the remote", func(t *testing.T) {
		t.Parallel()
		r := newTagPushRig(t)
		r.tagElsewhere(t)
		if err := r.c.PushTagAlone(t.Context(), "main", pickedTag); err == nil {
			t.Error("want the push's error")
		}
		r.wantNoLocalTag(t)
		if !strings.HasSuffix(r.errOut.String(), fetchHint) {
			t.Errorf("Err does not end with the hint: %q", r.errOut)
		}
	})
}

// tagsIn lists the tags of the repository at dir.
func tagsIn(t *testing.T, dir string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "tag", "--list").Output()
	if err != nil {
		t.Fatalf("git tag --list: %v", err)
	}

	return strings.Fields(string(out))
}
