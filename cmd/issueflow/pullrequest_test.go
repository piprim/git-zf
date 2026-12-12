package issueflow

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/piprim/git-zf/branch"
	"github.com/piprim/git-zf/branch/branchtest"
	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/tracker"
	"github.com/piprim/git-zf/tracker/fake"
)

func TestPullRequestHead(t *testing.T) {
	t.Parallel()

	project := func(id string) *config.IssueTrackerConfig {
		return &config.IssueTrackerConfig{URL: "https://github.com", Projects: []config.TrackerProject{{ID: id}}}
	}

	for name, tc := range map[string]struct {
		remote string
		cfg    *config.IssueTrackerConfig
		want   string
	}{
		"the remote is the project (scp-like URL)":    {"git@github.com:up/sandbox.git", project("up/sandbox"), "feat"},
		"the remote is the project (https URL)":       {"https://github.com/up/sandbox.git", project("up/sandbox"), "feat"},
		"the remote is a fork (scp-like URL)":         {"git@github.com:fork/sandbox.git", project("up/sandbox"), "fork:feat"},
		"the remote is a fork (https URL)":            {"https://github.com/fork/sandbox", project("up/sandbox"), "fork:feat"},
		"the remote is a fork (ssh URL, userinfo)":    {"ssh://git@github.com:22/fork/sandbox.git", project("up/sandbox"), "fork:feat"},
		"the owner matches whatever its case":         {"git@github.com:Up/sandbox.git", project("up/sandbox"), "feat"},
		"a renamed fork is still the owner's":         {"git@github.com:fork/other-name.git", project("up/sandbox"), "fork:feat"},
		"a percent-encoded path is still the owner's": {"https://github.com/fork/my%2Drepo.git", project("up/sandbox"), "fork:feat"},
		"a path remote is not a forge":                {"", project("up/sandbox"), "feat"},
		"a file URL is not a forge":                   {"file:///srv/git/up/sandbox.git", project("up/sandbox"), "feat"},
		"no project: the bare branch":                 {"git@github.com:fork/sandbox.git", &config.IssueTrackerConfig{}, "feat"},
		"two projects: the bare branch":               {"git@github.com:fork/sandbox.git", &config.IssueTrackerConfig{Projects: []config.TrackerProject{{ID: "a/b"}, {ID: "c/d"}}}, "feat"},
		"a project that is not owner/repo":            {"git@github.com:fork/sandbox.git", project("sandbox"), "feat"},
		"a forge under a path prefix": {"https://host/forge/fork/sandbox.git",
			&config.IssueTrackerConfig{URL: "https://host/forge/", Projects: []config.TrackerProject{{ID: "up/sandbox"}}}, "fork:feat"},
		"a forge behind basic auth in the tracker URL": {"https://host/fork/sandbox.git",
			&config.IssueTrackerConfig{URL: "https://user:pw@host", Projects: []config.TrackerProject{{ID: "up/sandbox"}}}, "fork:feat"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, dir := newPushedRepo(t) // origin is a path
			if tc.remote != "" {
				gitAt(t, dir, "remote", "set-url", "origin", tc.remote)
			}
			if got := PullRequestHead(c, tc.cfg, "feat"); got != tc.want {
				t.Errorf("head = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("no remote: the bare branch", func(t *testing.T) {
		t.Parallel()
		c, dir := newPushedRepo(t)
		gitAt(t, dir, "remote", "remove", "origin")
		if got := PullRequestHead(c, project("up/sandbox"), "feat"); got != "feat" {
			t.Errorf("head = %q", got)
		}
	})
}

func TestForkUpstream(t *testing.T) {
	t.Parallel()

	project := func(url, id string) *config.IssueTrackerConfig {
		return &config.IssueTrackerConfig{URL: url, Projects: []config.TrackerProject{{ID: id}}}
	}

	for name, tc := range map[string]struct {
		remote string
		cfg    *config.IssueTrackerConfig
		want   string
	}{
		"a fork (scp-like URL)":           {"git@github.com:fork/sandbox.git", project("https://github.com", "up/sandbox"), "git@github.com:up/sandbox.git"},
		"a renamed fork keeps the suffix": {"https://github.com/fork/other.git", project("https://github.com", "up/sandbox"), "https://github.com/up/sandbox.git"},
		"a fork without .git":             {"https://github.com/fork/sandbox", project("https://github.com", "up/sandbox"), "https://github.com/up/sandbox"},
		"a forge under a path prefix":     {"https://host/forge/fork/sandbox.git", project("https://host/forge", "up/sandbox"), "https://host/forge/up/sandbox.git"},
		"the remote is the project: none": {"git@github.com:up/sandbox.git", project("https://github.com", "up/sandbox"), ""},
		"a path remote: none":             {"", project("https://github.com", "up/sandbox"), ""},
		"a percent-encoded path: none":    {"https://github.com/fork/my%2Drepo.git", project("https://github.com", "up/sandbox"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, dir := newPushedRepo(t)
			if tc.remote != "" {
				gitAt(t, dir, "remote", "set-url", "origin", tc.remote)
			}
			if got := ForkUpstream(c, tc.cfg); got != tc.want {
				t.Errorf("upstream = %q, want %q", got, tc.want)
			}
		})
	}
}

// recordedForm answers the pull-request form with Open, after an optional
// edit of the draft, and keeps what it was shown.
type recordedForm struct {
	Open  bool
	Edit  func(*PullRequestDraft)
	Err   error
	Calls int
	Seen  PullRequestDraft
	Name  string
}

func (s *recordedForm) form() PullRequestForm {
	return func(_ context.Context, branchName string, draft *PullRequestDraft) (bool, error) {
		s.Calls++
		s.Name, s.Seen = branchName, *draft
		if s.Err != nil {
			return false, s.Err
		}
		if s.Edit != nil {
			s.Edit(draft)
		}

		return s.Open, nil
	}
}

func TestOpenPullRequest(t *testing.T) {
	t.Parallel()

	draft := PullRequestDraft{Title: "Add thing", Body: "Closes #1", Base: "master"}

	t.Run("yes opens the pull request with the draft and prints its URL", func(t *testing.T) {
		t.Parallel()
		ft := &fake.Tracker{}
		out := &bytes.Buffer{}
		form := &recordedForm{Open: true}
		if err := OpenPullRequest(t.Context(), out, ft, "feat-x", draft, form.form()); err != nil {
			t.Fatalf("OpenPullRequest: %v", err)
		}
		want := fake.PullRequestCreate{Head: "feat-x", Base: "master", Title: "Add thing", Body: "Closes #1"}
		if len(ft.RecordedPullRequests) != 1 || ft.RecordedPullRequests[0] != want {
			t.Errorf("RecordedPullRequests = %+v", ft.RecordedPullRequests)
		}
		if form.Name != "feat-x" || form.Seen != draft {
			t.Errorf("form saw %q %+v", form.Name, form.Seen)
		}
		if !strings.Contains(out.String(), "fake://pr/1") {
			t.Errorf("output %q lacks the URL", out.String())
		}
	})

	t.Run("the form's edits are what is opened", func(t *testing.T) {
		t.Parallel()
		ft := &fake.Tracker{}
		form := &recordedForm{Open: true, Edit: func(d *PullRequestDraft) { d.Title, d.Base = "Better", "develop" }}
		if err := OpenPullRequest(t.Context(), &bytes.Buffer{}, ft, "feat-x", draft, form.form()); err != nil {
			t.Fatalf("OpenPullRequest: %v", err)
		}
		if got := ft.RecordedPullRequests[0]; got.Title != "Better" || got.Base != "develop" {
			t.Errorf("opened %+v", got)
		}
	})

	t.Run("no opens nothing", func(t *testing.T) {
		t.Parallel()
		ft := &fake.Tracker{}
		if err := OpenPullRequest(t.Context(), &bytes.Buffer{}, ft, "feat-x", draft, (&recordedForm{}).form()); err != nil {
			t.Fatalf("OpenPullRequest: %v", err)
		}
		if len(ft.RecordedPullRequests) != 0 {
			t.Errorf("opened %+v", ft.RecordedPullRequests)
		}
	})

	t.Run("an open pull request skips the form and prints its URL", func(t *testing.T) {
		t.Parallel()
		ft := &fake.Tracker{PullRequests: []tracker.PullRequest{{Number: "7", URL: "fake://pr/7", Head: "feat-x", Base: "master"}}}
		out := &bytes.Buffer{}
		form := &recordedForm{Open: true}
		if err := OpenPullRequest(t.Context(), out, ft, "feat-x", draft, form.form()); err != nil {
			t.Fatalf("OpenPullRequest: %v", err)
		}
		if form.Calls != 0 || len(ft.RecordedPullRequests) != 0 {
			t.Errorf("form calls %d, opened %+v", form.Calls, ft.RecordedPullRequests)
		}
		if !strings.Contains(out.String(), "#7") || !strings.Contains(out.String(), "fake://pr/7") {
			t.Errorf("output %q", out.String())
		}
	})

	t.Run("a form error is returned", func(t *testing.T) {
		t.Parallel()
		form := &recordedForm{Err: errors.New("boom")}
		if err := OpenPullRequest(t.Context(), &bytes.Buffer{}, &fake.Tracker{}, "feat-x", draft, form.form()); err == nil {
			t.Error("want an error")
		}
	})
}

// baseCfg is a config whose base branch is base, no tracker.
func baseCfg(base string) *config.AppConfig {
	return &config.AppConfig{Branch: config.BranchConfig{Base: base}}
}

func TestPullRequestDraftFor(t *testing.T) {
	t.Parallel()

	t.Run("an untracked branch: its name, the configured base, no body", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, "")
		run("branch", "feat-x")
		got := PullRequestDraftFor(t.Context(), c, baseCfg("main"), "feat-x")
		if got != (PullRequestDraft{Title: "feat-x", Base: "main", Head: "feat-x"}) {
			t.Errorf("draft = %+v", got)
		}
	})

	t.Run("a tracked branch: the issue title", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, "")
		run("branch", "ABC-1@feat@add-thing")
		branchtest.Seed(t, c, branch.Op{Branch: "ABC-1@feat@add-thing", Title: "Add thing"}, branch.StatusInProgress)
		got := PullRequestDraftFor(t.Context(), c, baseCfg("main"), "ABC-1@feat@add-thing")
		if got.Title != "Add thing" || got.Base != "main" || got.Body != "" {
			t.Errorf("draft = %+v", got)
		}
	})

	t.Run("a plain branch reusing the name of a closed record gets a bare draft", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, "")
		run("branch", "spike")
		branchtest.SeedAs(t, c, "OLD",
			branch.Op{Branch: "spike", BranchType: "feat", Title: "Old work"}, branch.StatusClosed)
		got := PullRequestDraftFor(t.Context(), c, baseCfg("main"), "spike")
		if got.Title != "spike" || got.Body != "" {
			t.Errorf("draft = %+v", got)
		}
	})

	t.Run("a plain-named branch tracked in progress is prefilled from its issue", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, "")
		run("branch", "login-work")
		branchtest.SeedAs(t, c, "L1",
			branch.Op{Branch: "login-work", BranchType: "feat", Title: "Login"}, branch.StatusInProgress)
		if got := PullRequestDraftFor(t.Context(), c, baseCfg("main"), "login-work"); got.Title != "Login" {
			t.Errorf("draft = %+v", got)
		}
	})

	t.Run("without a configured base, the default base branch", func(t *testing.T) {
		t.Parallel()
		c, run := newChainRepo(t, "")
		run("branch", "feat-x")
		if got := PullRequestDraftFor(t.Context(), c, baseCfg(""), "feat-x"); got.Base != "main" {
			t.Errorf("draft = %+v", got)
		}
	})
}
