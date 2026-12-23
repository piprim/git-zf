package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/tracker"
)

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("returns error when token is empty", func(t *testing.T) {
		t.Parallel()

		_, err := New(config.IssueTrackerConfig{})
		if err == nil {
			t.Fatal("New with empty Token: expected error, got nil")
		}
	})

	t.Run("returns a non-nil adapter with a valid token", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if a == nil {
			t.Fatal("New returned nil adapter")
		}
	})

	t.Run("accepts an enterprise base URL", func(t *testing.T) {
		t.Parallel()

		_, err := New(config.IssueTrackerConfig{
			Token: "x",
			URL:   "https://github.example.com/api/v3/",
		})
		if err != nil {
			t.Fatalf("New with enterprise URL: %v", err)
		}
	})
}

// newTestAdapter returns a *githubAdapter whose BaseURL points at srv.
func newTestAdapter(t *testing.T, srv *httptest.Server, projects []string) *githubAdapter {
	t.Helper()

	a, err := New(config.IssueTrackerConfig{Token: "test", Projects: withProjects(projects...)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ga, ok := a.(*githubAdapter)
	if !ok {
		t.Fatalf("New returned %T, want *githubAdapter", a)
	}

	u, err := url.Parse(srv.URL + "/")
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}

	ga.client.BaseURL = u

	return ga
}

func TestListIssues(t *testing.T) {
	t.Parallel()

	t.Run("returns issues excluding pull requests", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("/issues", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[
				{"number": 42, "title": "Fix login", "body": "details", "state": "open",
				 "repository": {"full_name": "octocat/hello"}},
				{"number": 99, "title": "PR title", "body": "", "state": "open",
				 "repository": {"full_name": "octocat/hello"},
				 "pull_request": {"url": "https://api.github.com/repos/octocat/hello/pulls/99"}}
			]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, nil)

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
		if len(issues) != 1 {
			t.Fatalf("got %d issues, want 1 (PR should be filtered)", len(issues))
		}
		got := issues[0]
		if got.ID != "42" || got.Subject != "Fix login" || got.Status != "open" || got.Project != "octocat/hello" || got.TrackerType != "github" {
			t.Errorf("issue mismatch: %+v", got)
		}
	})

	t.Run("without a project lists the issues involving the user and flags the assigned ones", func(t *testing.T) {
		t.Parallel()

		var gotFilter string
		mux := http.NewServeMux()
		mux.HandleFunc("/issues", func(w http.ResponseWriter, r *http.Request) {
			gotFilter = r.URL.Query().Get("filter")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[
				{"number": 1, "title": "mine", "state": "open", "repository": {"full_name": "o/r"}, "assignees": [{"login": "me"}]},
				{"number": 2, "title": "theirs", "state": "open", "repository": {"full_name": "o/r"}, "assignees": [{"login": "them"}]},
				{"number": 3, "title": "nobody's", "state": "open", "repository": {"full_name": "o/r"}}
			]`)
		})
		mux.HandleFunc("/user", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"login": "me"}`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, nil)

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
		if gotFilter != "all" {
			t.Errorf("filter = %q, want all", gotFilter)
		}
		if len(issues) != 3 || !issues[0].AssignedToMe || issues[1].AssignedToMe || issues[2].AssignedToMe {
			t.Errorf("issues = %+v, want only the first assigned to me", issues)
		}
	})

	t.Run("follows pagination link headers", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("/issues", func(w http.ResponseWriter, r *http.Request) {
			page := r.URL.Query().Get("page")
			w.Header().Set("Content-Type", "application/json")

			switch page {
			case "", "1":
				// page 1 announces a next page
				w.Header().Set("Link", `<`+"http://"+r.Host+`/issues?page=2>; rel="next"`)
				fmt.Fprint(w, `[{"number":1,"title":"a","state":"open","repository":{"full_name":"o/r"}}]`)
			case "2":
				fmt.Fprint(w, `[{"number":2,"title":"b","state":"open","repository":{"full_name":"o/r"}}]`)
			default:
				http.Error(w, "unexpected page", http.StatusBadRequest)
			}
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, nil)

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
		if len(issues) != 2 {
			t.Fatalf("got %d issues, want 2", len(issues))
		}
		if issues[0].ID != "1" || issues[1].ID != "2" {
			t.Errorf("ids in wrong order: %+v", issues)
		}
	})

	t.Run("lists every open issue of the configured repository", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("/issues", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "the assigned listing must not be used", http.StatusBadRequest)
		})
		mux.HandleFunc("/repos/a/b/issues", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("state") != "open" {
				http.Error(w, "unexpected "+r.URL.String(), http.StatusBadRequest)

				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"number": 1, "title": "keep", "state": "open"}]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
		if len(issues) != 1 || issues[0].ID != "1" || issues[0].Project != "a/b" {
			t.Errorf("issues = %+v, want id=1 project=a/b", issues)
		}
	})
}

func TestListStatuses(t *testing.T) {
	t.Parallel()

	a, err := New(config.IssueTrackerConfig{Token: "x"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	got, err := a.ListStatuses(t.Context())
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}

	want := []string{"open", "closed"}
	if !slices.Equal(got, want) {
		t.Errorf("ListStatuses = %v, want %v", got, want)
	}
}

func TestUpdateIssueStatus(t *testing.T) {
	t.Parallel()

	t.Run("sends PATCH to close an issue", func(t *testing.T) {
		t.Parallel()

		var gotBody struct {
			State string `json:"state"`
		}
		hits := 0

		mux := http.NewServeMux()
		mux.HandleFunc("/repos/a/b/issues/42", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)

				return
			}

			hits++
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{"number":42,"state":"closed"}`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err != nil {
			t.Fatalf("UpdateIssueStatus: %v", err)
		}
		if hits != 1 {
			t.Errorf("server hits = %d, want 1", hits)
		}
		if gotBody.State != "closed" {
			t.Errorf(`state = %q, want "closed"`, gotBody.State)
		}
	})

	t.Run("sends PATCH to reopen an issue", func(t *testing.T) {
		t.Parallel()

		var gotBody struct {
			State string `json:"state"`
		}

		mux := http.NewServeMux()
		mux.HandleFunc("/repos/a/b/issues/42", func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{"number":42,"state":"open"}`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		if err := a.UpdateIssueStatus(t.Context(), "42", "open"); err != nil {
			t.Fatalf("UpdateIssueStatus: %v", err)
		}
		if gotBody.State != "open" {
			t.Errorf(`state = %q, want "open"`, gotBody.State)
		}
	})

	t.Run("returns error without calling server for unknown status", func(t *testing.T) {
		t.Parallel()

		hits := 0

		mux := http.NewServeMux()
		mux.HandleFunc("/", func(_ http.ResponseWriter, _ *http.Request) { hits++ })

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		err := a.UpdateIssueStatus(t.Context(), "42", "WIP")
		if err == nil {
			t.Fatal("expected error for unknown status, got nil")
		}
		if hits != 0 {
			t.Errorf("server hits = %d, want 0 (no HTTP call should be made)", hits)
		}
	})

	t.Run("returns error when no projects are configured", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error("expected error when Projects is empty, got nil")
		}
	})

	t.Run("returns error when multiple projects are configured", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{Token: "x", Projects: withProjects("a/b", "c/d")})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error("expected error when Projects has 2+ entries, got nil")
		}
	})

	t.Run("returns error for a malformed owner/repo project string", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{Token: "x", Projects: withProjects("onlyone")})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error(`expected error when Projects[0] is not "owner/repo", got nil`)
		}
	})

	t.Run("returns error for a non-integer issue ID", func(t *testing.T) {
		t.Parallel()

		hits := 0

		mux := http.NewServeMux()
		mux.HandleFunc("/", func(_ http.ResponseWriter, _ *http.Request) { hits++ })

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		err := a.UpdateIssueStatus(t.Context(), "not-a-number", "closed")
		if err == nil {
			t.Fatal("expected error for non-integer issue id, got nil")
		}
		if hits != 0 {
			t.Errorf("server hits = %d, want 0", hits)
		}
	})
}

// newTestAdapterWithHandler returns a *githubAdapter whose HTTP client is
// directed at an httptest.Server running handler. The server is closed via
// t.Cleanup. Projects is set to ["a/b"] so ownerRepo() resolves cleanly.
func newTestAdapterWithHandler(t *testing.T, handler http.HandlerFunc) *githubAdapter {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	return newTestAdapter(t, srv, []string{"a/b"})
}

func TestIsIssueClosed(t *testing.T) {
	t.Parallel()

	t.Run("returns true for closed issue", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/issues/42") {
				t.Fatalf("unexpected path: %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"number":42,"state":"closed"}`)
		})

		closed, err := a.IsIssueClosed(context.Background(), "42")
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if !closed {
			t.Fatal("want closed=true")
		}
	})

	t.Run("returns false for open issue", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"number":42,"state":"open"}`)
		})

		closed, err := a.IsIssueClosed(context.Background(), "42")
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if closed {
			t.Fatal("want closed=false")
		}
	})

	t.Run("returns ErrIssueNotFound on 404", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		})

		_, err := a.IsIssueClosed(context.Background(), "42")
		if !errors.Is(err, tracker.ErrIssueNotFound) {
			t.Fatalf("got %v, want ErrIssueNotFound", err)
		}
	})

	t.Run("wraps other transport errors", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `boom`, http.StatusInternalServerError)
		})

		_, err := a.IsIssueClosed(context.Background(), "42")
		if err == nil || errors.Is(err, tracker.ErrIssueNotFound) {
			t.Fatalf("want wrapped non-404 error, got %v", err)
		}
	})
}

func TestAddComment(t *testing.T) {
	t.Parallel()

	t.Run("posts the body to the issue comments endpoint", func(t *testing.T) {
		t.Parallel()

		var gotBody struct {
			Body string `json:"body"`
		}
		hits := 0

		mux := http.NewServeMux()
		mux.HandleFunc("/repos/a/b/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)

				return
			}

			hits++
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":5,"body":"`+gotBody.Body+`","user":{"login":"me"}}`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, []string{"a/b"})

		c, err := a.AddComment(t.Context(), "42", "needs tests")
		if err != nil {
			t.Fatalf("AddComment: %v", err)
		}
		if c.ID != "5" {
			t.Errorf("comment ID = %q, want 5", c.ID)
		}
		if hits != 1 {
			t.Errorf("server hits = %d, want 1", hits)
		}
		if gotBody.Body != "needs tests" {
			t.Errorf(`body = %q, want "needs tests"`, gotBody.Body)
		}
	})

	t.Run("surfaces an API error", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
		})

		if _, err := a.AddComment(t.Context(), "42", "x"); err == nil {
			t.Error("expected error on 403, got nil")
		}
	})

	t.Run("rejects a non-numeric issue id without calling the API", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(_ http.ResponseWriter, r *http.Request) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		})

		if _, err := a.AddComment(t.Context(), "abc", "x"); err == nil {
			t.Error("expected error for non-numeric id")
		}
	})
}

// withProjects builds the projects config from tracker-side IDs.
func withProjects(ids ...string) []config.TrackerProject {
	out := make([]config.TrackerProject, len(ids))
	for i, s := range ids {
		out[i] = config.TrackerProject{Name: fmt.Sprintf("p%d", i), ID: s}
	}

	return out
}

func TestListIssues_Project(t *testing.T) {
	t.Parallel()

	a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/a/b/issues" || r.URL.Query().Get("state") != "open" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.String(), http.StatusBadRequest)

			return
		}
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `[{"number": 9, "title": "Second page", "state": "open", "created_at": "2026-09-03T08:00:00Z"}]`)

			return
		}
		w.Header().Set("Link", `<http://`+r.Host+`/repos/a/b/issues?state=open&page=2>; rel="next"`)
		fmt.Fprint(w, `[
			{"number": 7, "title": "Bug", "body": "Steps", "state": "open", "created_at": "2026-09-01T08:00:00Z"},
			{"number": 8, "title": "A pull request", "state": "open", "pull_request": {"url": "x"}, "created_at": "2026-09-02T08:00:00Z"}
		]`)
	})

	got, err := a.ListIssues(t.Context())

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
	})
	t.Run("pull requests are dropped and every page is read", func(t *testing.T) {
		if len(got) != 2 || got[0].ID != "7" || got[1].ID != "9" {
			t.Fatalf("issues = %+v", got)
		}
	})
	t.Run("an issue carries its fields and creation date", func(t *testing.T) {
		want := tracker.Issue{
			TrackerType: "github", ID: "7", Subject: "Bug", Description: "Steps", Status: "open", Project: "a/b",
			Labels: []string{}, CreatedAt: time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC),
		}
		if len(got) == 0 || !got[0].CreatedAt.Equal(want.CreatedAt) {
			t.Fatalf("CreatedAt = %v", got)
		}
		got[0].CreatedAt = want.CreatedAt
		if !reflect.DeepEqual(got[0], want) {
			t.Errorf("issue = %+v, want %+v", got[0], want)
		}
	})
}

func TestCreateIssue(t *testing.T) {
	t.Parallel()

	var sent struct{ Title, Body string }
	a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/a/b/issues" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)

			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"number": 57, "title": "Bug", "state": "open", "created_at": "2026-09-01T08:00:00Z"}`)
	})

	got, err := a.CreateIssue(t.Context(), "Bug", "Steps")

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("CreateIssue: %v", err)
		}
	})
	t.Run("the title and description are sent", func(t *testing.T) {
		if sent.Title != "Bug" || sent.Body != "Steps" {
			t.Errorf("sent = %+v", sent)
		}
	})
	t.Run("the created issue's number, status and creation date are returned", func(t *testing.T) {
		if got.ID != "57" || got.Status != "open" || !got.CreatedAt.Equal(time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)) {
			t.Errorf("issue = %+v", got)
		}
	})
}

func TestSetIssueOpen(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		open bool
		want string
	}{"closing sends closed": {false, "closed"}, "reopening sends open": {true, "open"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var sent struct{ State string }
			a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPatch || r.URL.Path != "/repos/a/b/issues/57" {
					http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)

					return
				}
				_ = json.NewDecoder(r.Body).Decode(&sent)
				fmt.Fprint(w, `{"number": 57}`)
			})

			if err := a.SetIssueOpen(t.Context(), "57", tc.open); err != nil {
				t.Fatalf("SetIssueOpen: %v", err)
			}
			if sent.State != tc.want {
				t.Errorf("state sent = %q, want %q", sent.State, tc.want)
			}
		})
	}
}

const ghIssue42 = `{"number":42,"title":"T","body":"D","state":"closed","created_at":"2026-09-01T08:00:00Z","updated_at":"2026-09-02T09:00:00Z","labels":[{"name":"bug"},{"name":"ui"}]}`

func TestGetIssue(t *testing.T) {
	t.Parallel()

	t.Run("returns title, body, labels, updated time and the closed state", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/a/b/issues/42" {
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)

				return
			}
			fmt.Fprint(w, ghIssue42)
		})

		iss, err := a.GetIssue(t.Context(), "42")
		if err != nil || iss.Subject != "T" || iss.Description != "D" || !iss.Closed ||
			!slices.Equal(iss.Labels, []string{"bug", "ui"}) ||
			!iss.UpdatedAt.Equal(time.Date(2026, 9, 2, 9, 0, 0, 0, time.UTC)) {
			t.Errorf("GetIssue = %+v, %v", iss, err)
		}
	})

	t.Run("a 404 is ErrIssueNotFound", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
		if _, err := a.GetIssue(t.Context(), "42"); !errors.Is(err, tracker.ErrIssueNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestUpdateIssue(t *testing.T) {
	t.Parallel()

	t.Run("PATCHes title and body", func(t *testing.T) {
		t.Parallel()

		var got struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch || r.URL.Path != "/repos/a/b/issues/42" {
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)

				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			fmt.Fprint(w, ghIssue42)
		})

		if err := a.UpdateIssue(t.Context(), "42", "New T", "New D"); err != nil || got.Title != "New T" || got.Body != "New D" {
			t.Errorf("err = %v, sent %+v", err, got)
		}
	})
}

func TestListLabels(t *testing.T) {
	t.Parallel()

	t.Run("lists the repository's labels", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/a/b/labels" {
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)

				return
			}
			fmt.Fprint(w, `[{"name":"bug"},{"name":"ui"}]`)
		})

		if got, err := a.ListLabels(t.Context()); err != nil || !slices.Equal(got, []string{"bug", "ui"}) {
			t.Errorf("ListLabels = %q, %v", got, err)
		}
	})
}

func TestSetLabels(t *testing.T) {
	t.Parallel()

	t.Run("creates the missing labels, then replaces the issue's set by name", func(t *testing.T) {
		t.Parallel()

		var created, put []string
		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/repos/a/b/labels":
				fmt.Fprint(w, `[{"name":"bug"}]`)
			case r.Method == http.MethodPost && r.URL.Path == "/repos/a/b/labels":
				var body struct {
					Name string `json:"name"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				created = append(created, body.Name)
				w.WriteHeader(http.StatusCreated)
				fmt.Fprintf(w, `{"name":%q}`, body.Name)
			case r.Method == http.MethodPut && r.URL.Path == "/repos/a/b/issues/42/labels":
				_ = json.NewDecoder(r.Body).Decode(&put)
				fmt.Fprint(w, `[]`)
			default:
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			}
		})

		if err := a.SetLabels(t.Context(), "42", []string{"bug", "urgent"}); err != nil {
			t.Fatalf("SetLabels: %v", err)
		}
		if !slices.Equal(created, []string{"urgent"}) || !slices.Equal(put, []string{"bug", "urgent"}) {
			t.Errorf("created %q, put %q", created, put)
		}
	})

	t.Run("a name existing in another case is not created and is sent in the tracker's spelling", func(t *testing.T) {
		t.Parallel()

		var created, put []string
		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/repos/a/b/labels":
				fmt.Fprint(w, `[{"name":"bug"}]`)
			case r.Method == http.MethodPost && r.URL.Path == "/repos/a/b/labels":
				created = append(created, "post")
				http.Error(w, "already exists", http.StatusUnprocessableEntity)
			case r.Method == http.MethodPut && r.URL.Path == "/repos/a/b/issues/42/labels":
				_ = json.NewDecoder(r.Body).Decode(&put)
				fmt.Fprint(w, `[]`)
			default:
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			}
		})

		if err := a.SetLabels(t.Context(), "42", []string{"Bug"}); err != nil || created != nil || !slices.Equal(put, []string{"bug"}) {
			t.Errorf("err = %v, created %q, put %q", err, created, put)
		}
	})
}

func TestListComments(t *testing.T) {
	t.Parallel()

	t.Run("returns the comments oldest first and drops empty bodies", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/a/b/issues/42/comments" {
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)

				return
			}
			fmt.Fprint(w, `[{"id":7,"body":"First","user":{"login":"bob"},"created_at":"2026-09-01T09:00:00Z"},`+
				`{"id":8,"body":"","user":{"login":"bot"},"created_at":"2026-09-01T09:30:00Z"},`+
				`{"id":9,"body":"Second","user":{"login":"alice"},"created_at":"2026-09-01T10:00:00Z"}]`)
		})

		got, err := a.ListComments(t.Context(), "42")
		if err != nil || len(got) != 2 || got[0].ID != "7" || got[0].Author != "bob" || got[0].Body != "First" ||
			got[1].ID != "9" || !got[1].CreatedAt.Equal(time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)) {
			t.Errorf("ListComments = %+v, %v", got, err)
		}
	})
}

func TestListIssues_ProjectContent(t *testing.T) {
	t.Parallel()

	t.Run("the listing carries labels, updated time and the open state", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `[`+strings.Replace(ghIssue42, `"closed"`, `"open"`, 1)+`]`)
		})

		got, err := a.ListIssues(t.Context())
		if err != nil || len(got) != 1 || got[0].Closed || !slices.Equal(got[0].Labels, []string{"bug", "ui"}) || got[0].UpdatedAt.IsZero() {
			t.Errorf("ListIssues = %+v, %v", got, err)
		}
	})
}

func TestCurrentUser(t *testing.T) {
	t.Parallel()

	t.Run("the token's login, which is how an assignee is named", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/user" {
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)

				return
			}
			fmt.Fprint(w, `{"login": "alice"}`)
		})
		if name, err := a.CurrentUser(t.Context()); err != nil || name != "alice" {
			t.Errorf("CurrentUser = %q, %v", name, err)
		}
	})

	t.Run("a server error is reported", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "down", http.StatusInternalServerError)
		})
		if _, err := a.CurrentUser(t.Context()); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestAssignToMe(t *testing.T) {
	t.Parallel()

	t.Run("the token's user is added to the issue's assignees", func(t *testing.T) {
		t.Parallel()

		var sent struct{ Assignees []string }
		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/user":
				fmt.Fprint(w, `{"login": "alice"}`)
			case r.Method == http.MethodPost && r.URL.Path == "/repos/a/b/issues/57/assignees":
				_ = json.NewDecoder(r.Body).Decode(&sent)
				fmt.Fprint(w, `{"number": 57}`)
			default:
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			}
		})

		if err := a.AssignToMe(t.Context(), "57"); err != nil {
			t.Fatalf("AssignToMe: %v", err)
		}
		if !slices.Equal(sent.Assignees, []string{"alice"}) {
			t.Errorf("assignees sent = %v, want [alice]", sent.Assignees)
		}
	})

	t.Run("a server error is reported", func(t *testing.T) {
		t.Parallel()

		a := newTestAdapterWithHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "down", http.StatusInternalServerError)
		})
		if err := a.AssignToMe(t.Context(), "57"); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestIssues_AuthorAndAssignees(t *testing.T) {
	t.Parallel()

	const assigned = `{"number": 42, "title": "T", "state": "open", "user": {"login": "alice"},
		"assignees": [{"login": "bob"}, {"login": "carol"}]}`
	serve := func(one string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/issues/42"):
				fmt.Fprint(w, one)
			case strings.HasSuffix(r.URL.Path, "/issues"):
				fmt.Fprint(w, "["+one+"]")
			default:
				fmt.Fprint(w, `{"login": "me"}`)
			}
		}
	}

	t.Run("listing reports author and assignees in order", func(t *testing.T) {
		t.Parallel()

		got, err := newTestAdapterWithHandler(t, serve(assigned)).ListIssues(t.Context())
		if err != nil || len(got) != 1 || got[0].Author != "alice" || !slices.Equal(got[0].Assignees, []string{"bob", "carol"}) {
			t.Errorf("ListIssues = %+v, %v", got, err)
		}
	})
	t.Run("a single read reports them too", func(t *testing.T) {
		t.Parallel()

		got, err := newTestAdapterWithHandler(t, serve(assigned)).GetIssue(t.Context(), "42")
		if err != nil || got.Author != "alice" || !slices.Equal(got.Assignees, []string{"bob", "carol"}) {
			t.Errorf("GetIssue = %+v, %v", got, err)
		}
	})
	t.Run("a deleted author is empty", func(t *testing.T) {
		t.Parallel()

		got, err := newTestAdapterWithHandler(t, serve(`{"number": 42, "title": "T", "state": "open", "user": null}`)).GetIssue(t.Context(), "42")
		if err != nil || got.Author != "" || got.Assignees != nil {
			t.Errorf("GetIssue = %+v, %v", got, err)
		}
	})
}
