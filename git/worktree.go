package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CreateWorktree creates a new branch from baseBranch and checks it out
// in a linked worktree at path. Wraps `git worktree add -b <branch> <path> <base>`.
// For a path inside the working tree, its first component (the directory
// holding the worktrees) is added to .git/info/exclude once, so the main tree
// never sees the worktrees as untracked (and never stages them).
// When the new worktree has submodules they are then initialized, recursively;
// a failure there is a warning: the worktree and its branch exist.
func (c *Client) CreateWorktree(ctx context.Context, branchName, baseBranch, path string) error {
	root := c.root

	if err := c.runInteractive(ctx, root, "worktree", "add", "-b", branchName, path, baseBranch); err != nil {
		return fmt.Errorf("create worktree %q: %w", path, err)
	}

	if rel, err := filepath.Rel(root, path); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		if err := c.excludeDir(strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]); err != nil {
			return fmt.Errorf("exclude worktree %q: %w", path, err)
		}
	}

	c.initSubmodules(ctx, path)

	return nil
}

// initSubmodules runs `git submodule update --init --recursive` in the
// worktree at path when it holds a .gitmodules file, for the submodules at
// subs or for all of them. A failure (network, auth) is reported on Err with
// the command to retry, never returned.
func (c *Client) initSubmodules(ctx context.Context, path string, subs ...string) {
	if _, err := os.Stat(filepath.Join(path, ".gitmodules")); err != nil {
		return
	}

	args := append([]string{"submodule", "update", "--init", "--recursive", "--"}, subs...)
	err := c.runInteractive(ctx, path, args...)
	if err == nil {
		return
	}

	fmt.Fprintf(c.errWriter(), "warning: submodules not updated in %s: %v\n"+
		"run 'git -C %s submodule update --init --recursive' to retry\n", path, err, path)
}

// errWriter is where the client writes its warnings: Err, or os.Stderr when no
// stream was injected. Read it at each write: a spinner replaces Err.
func (c *Client) errWriter() io.Writer {
	if c.io != nil && c.io.Err != nil {
		return c.io.Err
	}

	return os.Stderr
}

// UpdateMovedSubmodules checks out, in the client's working tree, the
// submodules whose recorded commit differs between from and HEAD. A merge or
// a checkout moves that commit and leaves the submodule's checkout behind,
// which `git status` then shows as a modification nobody made. The other
// submodules are left alone: one the user moved on purpose stays there.
func (c *Client) UpdateMovedSubmodules(ctx context.Context, from Hash) {
	out, err := c.output(ctx, "diff", "--raw", "-z", "--no-renames", string(from), "HEAD")
	if err != nil {
		return
	}

	// -z: ":<old mode> <new mode> <old> <new> <status>" NUL "<path>" NUL.
	var moved []string
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		if meta := strings.Fields(fields[i]); len(meta) > 1 && meta[1] == "160000" {
			moved = append(moved, fields[i+1])
		}
	}

	if len(moved) > 0 {
		c.initSubmodules(ctx, c.root, moved...)
	}
}

// excludeDir appends "/<dir>/" to .git/info/exclude unless the line is there.
func (c *Client) excludeDir(dir string) error {
	common, err := c.CommonDir()
	if err != nil {
		return err
	}

	exclude := filepath.Join(common, "info", "exclude")
	line := "/" + dir + "/\n"

	if cur, err := os.ReadFile(exclude); err == nil && strings.Contains("\n"+string(cur), "\n"+line) {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		return err
	}

	f, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = f.WriteString(line)

	return err
}

// Worktree is one entry of `git worktree list --porcelain`.
type Worktree struct {
	Path     string // absolute path of the working tree
	Branch   string // short branch name; "" when HEAD is detached
	Main     bool   // the main working tree (always the first entry)
	Prunable bool   // git flagged the entry prunable (its directory is gone)
}

// parseWorktreeList parses `git worktree list --porcelain` output. Entries are
// blank-line separated; the first entry is the main working tree.
func parseWorktreeList(out string) []Worktree {
	var (
		list []Worktree
		cur  *Worktree
	)

	flush := func() {
		if cur != nil {
			list = append(list, *cur)
			cur = nil
		}
	}

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "worktree "):
			flush()
			cur = &Worktree{Path: strings.TrimPrefix(line, "worktree "), Main: len(list) == 0}
		case cur == nil:
			// attribute line before any "worktree" header: ignore
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case strings.HasPrefix(line, "prunable"):
			cur.Prunable = true
		}
	}
	flush()

	return list
}

// Worktrees lists every working tree of the repository (main first).
func (c *Client) Worktrees(ctx context.Context) ([]Worktree, error) {
	cmd := c.gitCmd(ctx, "worktree", "list", "--porcelain")
	cmd.Env = append(os.Environ(), "LC_ALL=C")

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}

	return parseWorktreeList(string(out)), nil
}

// HoldingWorktree returns the working tree — main or linked — that has branch
// checked out, or nil when no tree holds it. The main working tree is
// included, for callers that themselves run from a linked worktree and need
// to know where a branch lives regardless of which tree it is. A returned
// entry may be Prunable (its directory is gone but git still records it).
func (c *Client) HoldingWorktree(ctx context.Context, branch string) (*Worktree, error) {
	list, err := c.Worktrees(ctx)
	if err != nil {
		return nil, err
	}

	for i := range list {
		if list[i].Branch == branch {
			return &list[i], nil
		}
	}

	return nil, nil //nolint:nilnil // nil,nil is the documented "not checked out anywhere" answer
}

// ErrWorktreeHoldsWork is returned by RemoveWorktree for a worktree with
// submodules that holds work existing nowhere else: forcing its removal would
// delete the only copy.
var ErrWorktreeHoldsWork = errors.New("worktree holds work that exists nowhere else")

// RemoveWorktree runs `git worktree remove <path>` without --force, so git's
// own safety checks (modified or untracked files) apply and the error carries
// git's reason. git refuses a worktree holding submodules whatever its state:
// that one is checked here, then removed with --force.
func (c *Client) RemoveWorktree(ctx context.Context, path string) error {
	out, err := c.worktreeRemove(ctx, path)
	if err != nil && strings.Contains(out, "containing submodules") {
		if err := c.submoduleWorktreeSafe(ctx, path); err != nil {
			return fmt.Errorf("worktree remove %s: %w", path, err)
		}

		out, err = c.worktreeRemove(ctx, "--force", path)
	}
	if err != nil {
		return fmt.Errorf("worktree remove %s: %w: %s", path, err, out)
	}

	return nil
}

func (c *Client) worktreeRemove(ctx context.Context, args ...string) (string, error) {
	cmd := c.gitCmd(ctx, append([]string{"worktree", "remove"}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()

	return strings.TrimSpace(string(out)), err
}

// submoduleWorktreeSafe says whether the worktree at path can be removed with
// --force, which skips git's checks and deletes the submodules' repositories
// (they live under the worktree's own git dir, shared with no other tree). It
// returns ErrWorktreeHoldsWork for modified or untracked files, in the
// worktree or in a submodule, and for a submodule holding a commit (HEAD, a
// branch, a stash) that none of its remote-tracking refs reaches.
func (c *Client) submoduleWorktreeSafe(ctx context.Context, path string) error {
	status, err := c.output(ctx, "-C", path, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}
	if status != "" {
		return fmt.Errorf("%w: modified or untracked files:\n%s", ErrWorktreeHoldsWork, status)
	}

	unpushed, err := c.output(ctx, "-C", path, "submodule", "--quiet", "foreach", "--recursive",
		`test -z "$(git rev-list -n 1 HEAD --all --not --remotes)" || echo "$displaypath"`)
	if err != nil {
		return fmt.Errorf("git submodule foreach: %w", err)
	}
	if unpushed != "" {
		return fmt.Errorf("%w: commits that are on no remote in the submodule(s) %s",
			ErrWorktreeHoldsWork, strings.Join(strings.Split(unpushed, "\n"), ", "))
	}

	return nil
}

// CommonDir returns the absolute path of the common .git directory shared by
// every worktree. In the main tree it equals GitDir; in a linked worktree
// GitDir is .git/worktrees/<name> while CommonDir is the main .git.
func (c *Client) CommonDir() (string, error) {
	return c.revParsePath("--git-common-dir")
}

// MainTree returns a client anchored on the main working tree. When c already
// is the main tree it returns c. Otherwise it opens a new client at the main
// tree path and carries over the pinned remote. Close and other target-side
// flows use it so checkouts of the base branch and branch deletions run in the
// tree that holds the base, even when the command was typed inside a linked
// worktree.
func (c *Client) MainTree() (*Client, error) {
	root := c.root

	list, err := c.Worktrees(context.Background())
	if err != nil {
		return nil, err
	}

	for _, w := range list {
		if !w.Main {
			continue
		}
		if SamePath(w.Path, root) {
			return c, nil
		}

		m, err := NewClientAt(c.io, w.Path)
		if err != nil {
			return nil, err
		}
		m.remote, m.remoteResolved = c.remote, c.remoteResolved
		m.base = c.base

		return m, nil
	}

	return c, nil
}

// SamePath reports whether a and b name the same directory once symlinks are
// resolved (t.TempDir on macOS and go-git roots may differ only by symlinks).
func SamePath(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		ra = filepath.Clean(a)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		rb = filepath.Clean(b)
	}

	return ra == rb
}
