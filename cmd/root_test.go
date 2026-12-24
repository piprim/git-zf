package cmd

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/piprim/git-zf/cmd/branch"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/tracker"
	"github.com/spf13/cobra"
)

// TestTrackerAdaptersRegistered pins the composition root: loading package
// cmd registers every tracker adapter, whichever subcommand package runs.
func TestTrackerAdaptersRegistered(t *testing.T) {
	t.Parallel()

	for _, typ := range []string{"forgejo", "gitea", "github", "redmine"} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()

			// New validates and constructs: no network call.
			tr, err := tracker.New(config.IssueTrackerConfig{Type: typ, URL: "https://example.invalid", Token: "t"})
			if err != nil {
				t.Fatalf("tracker.New(%q): %v", typ, err)
			}
			if tr == nil {
				t.Fatalf("tracker.New(%q) returned a nil tracker", typ)
			}
		})
	}
}

func TestGetRootCmd_menu(t *testing.T) {
	root, err := GetRootCmd()
	if err != nil {
		t.Fatalf("GetRootCmd: %v", err)
	}

	t.Run("runs the home screen when invoked without a subcommand", func(t *testing.T) {
		if root.RunE == nil {
			t.Fatal("root command has no RunE; expected the home screen")
		}
	})

	t.Run("menu offers the workflow commands in order", func(t *testing.T) {
		want := []string{"commit", "push", "issue", "branch", "review", "log"}

		var got []string
		for _, sub := range menuSubs(root) {
			got = append(got, sub.Name())
		}

		if !slices.Equal(got, want) {
			t.Errorf("menu subs = %v, want %v", got, want)
		}
	})

	t.Run("menu entries are registered subcommands of the root", func(t *testing.T) {
		registered := root.Commands()
		for _, sub := range menuSubs(root) {
			if !slices.Contains(registered, sub) {
				t.Errorf("menu entry %q is not a registered subcommand", sub.Name())
			}
		}
	})

	t.Run("every menu entry has a key of its own", func(t *testing.T) {
		seen := map[string]string{}
		for _, name := range rootMenu {
			key := homeKeys[name]
			if key == "" || slices.Contains([]string{"s", "r", "q"}, key) {
				t.Errorf("%s: key %q, want one that is not the screen's s, r or q", name, key)
			}
			if other, dup := seen[key]; dup {
				t.Errorf("%s and %s share the key %q", name, other, key)
			}
			seen[key] = name
		}
	})

	t.Run("push has the key p", func(t *testing.T) {
		if homeKeys["push"] != "p" {
			t.Errorf("key %q", homeKeys["push"])
		}
	})

	t.Run("the root help lists the key of push", func(t *testing.T) {
		if !strings.Contains(root.Long, "c commit, p push, i issue") {
			t.Error("the Long of the root does not list p push")
		}
	})

	t.Run("setup commands stay out of the menu", func(t *testing.T) {
		menu := menuSubs(root)
		for _, name := range []string{"install", "uninstall", "init", "config", "completion", "version"} {
			if slices.ContainsFunc(menu, func(c *cobra.Command) bool { return c.Name() == name }) {
				t.Errorf("setup command %q is in the menu", name)
			}
		}
	})
}

// binaryName matches a command written as the binary is called, not as users
// type it: "git-zf issue start" instead of "git zf issue start". The project
// name on its own ("the git-zf TUI") is fine.
var binaryName = regexp.MustCompile(`\bgit-zf (commit|push|issue|branch|review|log|init|install|uninstall|config|completion|version)\b`)

func TestGetRootCmd_help(t *testing.T) {
	root, err := GetRootCmd()
	if err != nil {
		t.Fatalf("GetRootCmd: %v", err)
	}

	t.Run("root long description is the pitch", func(t *testing.T) {
		want := "A TUI powered CLI that wraps a git-flow workflow"
		if !strings.HasPrefix(root.Long, want) {
			t.Errorf("root.Long = %q, want prefix %q", root.Long, want)
		}
	})

	t.Run("every visible command has a long description", func(t *testing.T) {
		var walk func(c *cobra.Command)
		walk = func(c *cobra.Command) {
			for _, sub := range c.Commands() {
				if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
					continue
				}
				if strings.TrimSpace(sub.Long) == "" {
					t.Errorf("%s: no Long description", sub.CommandPath())
				}
				walk(sub)
			}
		}
		walk(root)
	})

	t.Run("the reference pages the spec binds say what they must", func(t *testing.T) {
		find := func(path ...string) *cobra.Command {
			c := root
			for _, name := range path {
				var next *cobra.Command
				for _, sub := range c.Commands() {
					if sub.Name() == name {
						next = sub
					}
				}
				if next == nil {
					t.Fatalf("no command %v", path)
				}
				c = next
			}
			return c
		}
		for _, tc := range []struct {
			path []string
			want string
		}{
			{[]string{"issue", "close"}, "git zf issue abandon"},
			{[]string{"branch", "new"}, "files an issue in the repository"},
			{[]string{"branch", "new"}, "never asks the tracker"},
			{[]string{"commit"}, "pre-filled"},
		} {
			if got := find(tc.path...).Long; !strings.Contains(got, tc.want) {
				t.Errorf("%v: Long lacks %q", tc.path, tc.want)
			}
		}
	})

	t.Run("long descriptions say git zf, not git-zf", func(t *testing.T) {
		var walk func(c *cobra.Command)
		walk = func(c *cobra.Command) {
			for _, sub := range c.Commands() {
				if binaryName.MatchString(sub.Long) {
					t.Errorf("%s: Long names a command as git-zf <sub>", sub.CommandPath())
				}
				walk(sub)
			}
		}
		walk(root)
	})
}

func TestBranchActions(t *testing.T) {
	t.Parallel()

	a := branchActions(&config.AppConfig{})

	t.Run("close issue is lent", func(t *testing.T) {
		t.Parallel()
		if a.CloseIssue == nil {
			t.Error("CloseIssue is nil")
		}
	})
	t.Run("log is lent", func(t *testing.T) {
		t.Parallel()
		if a.Log == nil {
			t.Error("Log is nil")
		}
	})
}

// Not parallel: GetRootCmd writes the package variable appConfig.
func TestGetRootCmd_LendsBranchActions(t *testing.T) {
	var (
		calls int
		got   *config.AppConfig
	)
	t.Cleanup(func() { lendBranchActions = branchActions })
	lendBranchActions = func(cfg *config.AppConfig) branch.Actions {
		calls++
		got = cfg

		return branchActions(cfg)
	}

	if _, err := GetRootCmd(); err != nil {
		t.Fatalf("GetRootCmd: %v", err)
	}

	t.Run("the root asks for the actions once, with its config", func(t *testing.T) {
		if calls != 1 || got != appConfig {
			t.Errorf("calls = %d, config %p, want 1 and %p", calls, got, appConfig)
		}
	})
}

// track is one command under three groups; the root registers the two that
// are not the review's own. Not parallel: GetRootCmd writes appConfig.
func TestTrackCmd_ThreeGroups(t *testing.T) {
	root, err := GetRootCmd()
	if err != nil {
		t.Fatalf("GetRootCmd: %v", err)
	}

	groups := []string{"review", "issue", "branch"}
	found := make([]*cobra.Command, len(groups))
	errs := make([]error, len(groups))
	for i, g := range groups {
		found[i], _, errs[i] = root.Find([]string{g, "track"})
	}

	for i, g := range groups {
		t.Run(g+" track exists under its group", func(t *testing.T) {
			sub := found[i]
			if errs[i] != nil || sub.Name() != "track" || sub.CommandPath() != root.Name()+" "+g+" track" {
				t.Fatalf("find %s track: %v (%v)", g, errs[i], sub)
			}
		})
	}

	t.Run("the three are distinct commands", func(t *testing.T) {
		if found[0] == found[1] || found[1] == found[2] || found[0] == found[2] {
			t.Errorf("commands = %v", found)
		}
	})
}

func TestExecute_UsageHint(t *testing.T) {
	cases := []struct {
		args []string
		hint string // "" when no hint is due
	}{
		{[]string{"close"}, "Run 'git-zf --help' for usage."},
		{[]string{"--nope"}, "Run 'git-zf --help' for usage."},
		{[]string{"issue", "sync", "extra"}, "Run 'git-zf issue sync --help' for usage."},
		{[]string{"boom"}, ""},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			root, err := GetRootCmd()
			if err != nil {
				t.Fatalf("GetRootCmd: %v", err)
			}
			root.AddCommand(&cobra.Command{
				Use:  "boom",
				RunE: func(*cobra.Command, []string) error { return errors.New("boom") },
			})
			root.SetArgs(tc.args)

			err = Execute(root)
			if err == nil {
				t.Fatal("Execute: no error")
			}
			if got := strings.Contains(err.Error(), "--help' for usage."); got != (tc.hint != "") {
				t.Fatalf("error = %q, want hint %q", err, tc.hint)
			}
			if tc.hint != "" && !strings.HasSuffix(err.Error(), "\n"+tc.hint) {
				t.Errorf("error = %q, want it to end with %q", err, tc.hint)
			}
		})
	}
}
