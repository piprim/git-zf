package forgejo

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

	t.Run("returns error when URL is empty", func(t *testing.T) {
		t.Parallel()

		_, err := New(config.IssueTrackerConfig{Token: "x"})
		if err == nil {
			t.Fatal("New with empty URL: expected error, got nil")
		}
	})

	t.Run("returns error when token is empty", func(t *testing.T) {
		t.Parallel()

		_, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org"})
		if err == nil {
			t.Fatal("New with empty Token: expected error, got nil")
		}
	})

	t.Run("returns a non-nil adapter with URL and token", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org", Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if a == nil {
			t.Fatal("New returned nil adapter")
		}
	})

	t.Run("appends /api/v1 to an instance root URL", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org/", Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		fa, ok := a.(*forgejoAdapter)
		if !ok {
			t.Fatalf("New returned %T, want *forgejoAdapter", a)
		}

		if fa.apiBase != "https://codeberg.org/api/v1" {
			t.Errorf("apiBase = %q, want %q", fa.apiBase, "https://codeberg.org/api/v1")
		}
	})

	t.Run("strips userinfo from apiBase and keeps it for proxy basic auth", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://user:password@forgejo.example.org/", Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		fa, ok := a.(*forgejoAdapter)
		if !ok {
			t.Fatalf("New returned %T, want *forgejoAdapter", a)
		}

		if fa.apiBase != "https://forgejo.example.org/api/v1" {
			t.Errorf("apiBase = %q, want %q", fa.apiBase, "https://forgejo.example.org/api/v1")
		}

		if fa.proxyAuth == nil || fa.proxyAuth.Username() != "user" {
			t.Errorf("proxyAuth = %v, want user=user", fa.proxyAuth)
		}

		if pw, _ := fa.proxyAuth.Password(); pw != "password" {
			t.Errorf("proxyAuth password = %q, want %q", pw, "password")
		}
	})

	t.Run("returns error for an unparsable URL", func(t *testing.T) {
		t.Parallel()

		if _, err := New(config.IssueTrackerConfig{URL: "https://bad url", Token: "x"}); err == nil {
			t.Fatal("expected error for unparsable URL, got nil")
		}
	})

	t.Run("tolerates a URL that already ends in /api/v1", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org/api/v1/", Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		fa, ok := a.(*forgejoAdapter)
		if !ok {
			t.Fatalf("New returned %T, want *forgejoAdapter", a)
		}

		if fa.apiBase != "https://codeberg.org/api/v1" {
			t.Errorf("apiBase = %q, want %q", fa.apiBase, "https://codeberg.org/api/v1")
		}
	})
}

// TestTransportErrorHidesToken pins that a transport failure behind a
// basic-auth gate (the token rides in the query) never quotes the token.
func TestTransportErrorHidesToken(t *testing.T) {
	t.Parallel()

	a, err := New(config.IssueTrackerConfig{
		URL:      "http://u:p@127.0.0.1:1/", // port 1 is closed
		Token:    "SECRET-TOKEN",
		Projects: withProjects("a/b"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = a.ListIssues(context.Background())

	t.Run("the request fails", func(t *testing.T) {
		if err == nil {
			t.Fatal("ListIssues against a closed port: expected error, got nil")
		}
	})

	t.Run("the error does not quote the token", func(t *testing.T) {
		if err != nil && strings.Contains(err.Error(), "SECRET-TOKEN") {
			t.Errorf("error leaks the token: %v", err)
		}
	})
}

func TestListStatuses(t *testing.T) {
	t.Parallel()

	t.Run("returns the static open/closed pair", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org", Token: "x"})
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
	})
}

// newTestAdapter returns an adapter whose API base points at srv.
func newTestAdapter(t *testing.T, srv *httptest.Server, cfg config.IssueTrackerConfig) tracker.Tracker {
	t.Helper()

	cfg.URL = srv.URL
	if cfg.Token == "" {
		cfg.Token = "test-token"
	}

	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return a
}

func TestListIssues(t *testing.T) {
	t.Parallel()

	t.Run("returns open issues excluding pull requests", func(t *testing.T) {
		t.Parallel()

		var gotAuth string
		var gotQuery url.Values

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotQuery = r.URL.Query()

			if r.URL.Query().Get("page") != "1" {
				fmt.Fprint(w, `[]`)

				return
			}

			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[
				{"number": 42, "title": "Fix login", "body": "details", "state": "open",
				 "repository": {"full_name": "octocat/hello"}, "pull_request": null},
				{"number": 99, "title": "PR title", "body": "", "state": "open",
				 "repository": {"full_name": "octocat/hello"},
				 "pull_request": {"merged": false}}
			]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}

		if len(issues) != 1 {
			t.Fatalf("got %d issues, want 1 (PR should be filtered)", len(issues))
		}

		got := issues[0]
		want := tracker.Issue{
			TrackerType: "forgejo", ID: "42", Subject: "Fix login",
			Description: "details", Status: "open", Project: "octocat/hello",
			Labels: []string{},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("issue = %+v, want %+v", got, want)
		}

		if gotAuth != "token test-token" {
			t.Errorf(`Authorization = %q, want "token test-token"`, gotAuth)
		}

		for k, v := range map[string]string{"state": "open", "type": "issues"} {
			if gotQuery.Get(k) != v {
				t.Errorf("query %s = %q, want %q", k, gotQuery.Get(k), v)
			}
		}
	})

	t.Run("paginates until an empty page", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			switch r.URL.Query().Get("page") {
			case "1":
				fmt.Fprint(w, `[{"number":1,"title":"a","state":"open","repository":{"full_name":"o/r"}}]`)
			case "2":
				fmt.Fprint(w, `[{"number":2,"title":"b","state":"open","repository":{"full_name":"o/r"}}]`)
			case "3":
				fmt.Fprint(w, `[]`)
			default:
				http.Error(w, "unexpected page", http.StatusBadRequest)
			}
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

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

	// newBasicAuthAdapter returns an adapter whose URL carries user:password
	// userinfo, pointing at srv — the shape of a Forgejo instance behind an
	// HTTP Basic auth reverse-proxy gate.
	newBasicAuthAdapter := func(t *testing.T, srv *httptest.Server) tracker.Tracker {
		t.Helper()

		u, err := url.Parse(srv.URL)
		if err != nil {
			t.Fatalf("parse server URL: %v", err)
		}

		u.User = url.UserPassword("gate-user", "gate-pass")

		a, err := New(config.IssueTrackerConfig{URL: u.String(), Token: "test-token"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		return a
	}

	t.Run("behind a basic-auth gate sends proxy credentials and the token as a query param", func(t *testing.T) {
		t.Parallel()

		var (
			gotUser, gotPass string
			gotBasicOK       bool
			gotAuthHeader    string
			gotTokenParam    string
		)

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, r *http.Request) {
			gotUser, gotPass, gotBasicOK = r.BasicAuth()
			gotAuthHeader = r.Header.Get("Authorization")
			gotTokenParam = r.URL.Query().Get("token")

			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newBasicAuthAdapter(t, srv)

		if _, err := a.ListIssues(t.Context()); err != nil {
			t.Fatalf("ListIssues: %v", err)
		}

		if !gotBasicOK || gotUser != "gate-user" || gotPass != "gate-pass" {
			t.Errorf("basic auth = (%q, %q, ok=%v), want (gate-user, gate-pass, true)", gotUser, gotPass, gotBasicOK)
		}

		if strings.HasPrefix(gotAuthHeader, "token ") {
			t.Errorf("Authorization = %q; must not carry the token when the header is needed for the gate", gotAuthHeader)
		}

		if gotTokenParam != "test-token" {
			t.Errorf("query token = %q, want %q", gotTokenParam, "test-token")
		}
	})

	t.Run("behind a basic-auth gate never leaks the token into error messages", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "", http.StatusUnauthorized)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newBasicAuthAdapter(t, srv)

		_, err := a.ListIssues(t.Context())
		if err == nil {
			t.Fatal("expected error on 401, got nil")
		}

		if strings.Contains(err.Error(), "test-token") {
			t.Errorf("error message leaks the token: %q", err.Error())
		}
	})

	t.Run("stops after maxPages when the server ignores page", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"number":1,"title":"a","state":"open","repository":{"full_name":"o/r"}}]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		issues, err := a.ListIssues(ctx)
		if err != nil {
			t.Fatalf("ListIssues: %v (an unbounded loop would hit the context deadline)", err)
		}

		if len(issues) != maxPages {
			t.Errorf("got %d issues, want %d (one per page, capped)", len(issues), maxPages)
		}
	})

	t.Run("without a project lists every issue the token sees and flags the user's", func(t *testing.T) {
		t.Parallel()

		var gotQuery url.Values
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			w.Header().Set("Content-Type", "application/json")

			if r.URL.Query().Get("page") != "1" {
				fmt.Fprint(w, `[]`)

				return
			}

			fmt.Fprint(w, `[
				{"number": 1, "title": "mine", "state": "open", "repository": {"full_name": "o/r"}, "assignees": [{"login": "me"}]},
				{"number": 2, "title": "theirs", "state": "open", "repository": {"full_name": "o/r"}, "assignees": [{"login": "them"}]},
				{"number": 3, "title": "nobody's", "state": "open", "repository": {"full_name": "o/r"}}
			]`)
		})
		mux.HandleFunc("GET /api/v1/user", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"login": "me"}`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
		if gotQuery.Has("assigned") {
			t.Errorf("query = %v, want no assigned filter", gotQuery)
		}
		if len(issues) != 3 || !issues[0].AssignedToMe || issues[1].AssignedToMe || issues[2].AssignedToMe {
			t.Errorf("issues = %+v, want only the first assigned to me", issues)
		}
	})

	t.Run("lists every open issue of the configured repository", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "the assigned listing must not be used", http.StatusBadRequest)
		})
		mux.HandleFunc("GET /api/v1/repos/a/b/issues", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("state") != "open" {
				fmt.Fprint(w, `[]`)

				return
			}

			fmt.Fprint(w, `[{"number": 1, "title": "keep", "state": "open"}]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}

		if len(issues) != 1 || issues[0].ID != "1" || issues[0].Project != "a/b" {
			t.Errorf("issues = %+v, want id=1 project=a/b", issues)
		}
	})

	t.Run("stamps the configured tracker type so the gitea alias is visible", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			if r.URL.Query().Get("page") != "1" {
				fmt.Fprint(w, `[]`)

				return
			}

			fmt.Fprint(w, `[{"number":1,"title":"a","state":"open","repository":{"full_name":"o/r"}}]`)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Type: "gitea"})

		issues, err := a.ListIssues(t.Context())
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}

		if len(issues) != 1 || issues[0].TrackerType != "gitea" {
			t.Errorf("issues = %+v, want one issue with TrackerType=gitea", issues)
		}
	})

	t.Run("returns an error on a non-200 response", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/issues/search", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"token is required"}`, http.StatusUnauthorized)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

		if _, err := a.ListIssues(t.Context()); err == nil {
			t.Fatal("expected error on 401, got nil")
		}
	})
}

func TestUpdateIssueStatus(t *testing.T) {
	t.Parallel()

	// patchRecorder serves PATCH /api/v1/repos/a/b/issues/42, capturing the
	// decoded body and counting hits.
	type patchRecorder struct {
		hits int
		body struct {
			State string `json:"state"`
		}
	}

	newPatchServer := func(t *testing.T) (*httptest.Server, *patchRecorder) {
		t.Helper()

		rec := &patchRecorder{}
		mux := http.NewServeMux()
		mux.HandleFunc("PATCH /api/v1/repos/a/b/issues/42", func(w http.ResponseWriter, r *http.Request) {
			rec.hits++
			_ = json.NewDecoder(r.Body).Decode(&rec.body)
			w.WriteHeader(http.StatusCreated) // Forgejo answers 201 on edit
			fmt.Fprint(w, `{"number":42,"state":"`+rec.body.State+`"}`)
		})

		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)

		return srv, rec
	}

	t.Run("sends PATCH to close an issue", func(t *testing.T) {
		t.Parallel()

		srv, rec := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err != nil {
			t.Fatalf("UpdateIssueStatus: %v", err)
		}

		if rec.hits != 1 {
			t.Errorf("server hits = %d, want 1", rec.hits)
		}

		if rec.body.State != "closed" {
			t.Errorf(`state = %q, want "closed"`, rec.body.State)
		}
	})

	t.Run("sends PATCH to reopen an issue", func(t *testing.T) {
		t.Parallel()

		srv, rec := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "open"); err != nil {
			t.Fatalf("UpdateIssueStatus: %v", err)
		}

		if rec.body.State != "open" {
			t.Errorf(`state = %q, want "open"`, rec.body.State)
		}
	})

	t.Run("returns error without calling server for unknown status", func(t *testing.T) {
		t.Parallel()

		srv, rec := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "WIP"); err == nil {
			t.Fatal("expected error for unknown status, got nil")
		}

		if rec.hits != 0 {
			t.Errorf("server hits = %d, want 0 (no HTTP call should be made)", rec.hits)
		}
	})

	t.Run("returns error when no projects are configured", func(t *testing.T) {
		t.Parallel()

		srv, rec := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error("expected error when Projects is empty, got nil")
		}

		if rec.hits != 0 {
			t.Errorf("server hits = %d, want 0", rec.hits)
		}
	})

	t.Run("returns error when multiple projects are configured", func(t *testing.T) {
		t.Parallel()

		srv, _ := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b", "c/d")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error("expected error when Projects has 2+ entries, got nil")
		}
	})

	t.Run("returns error for a malformed owner/repo project string", func(t *testing.T) {
		t.Parallel()

		srv, _ := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("onlyone")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Error(`expected error when Projects[0] is not "owner/repo", got nil`)
		}
	})

	t.Run("returns error for a non-integer issue ID", func(t *testing.T) {
		t.Parallel()

		srv, rec := newPatchServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if err := a.UpdateIssueStatus(t.Context(), "not-a-number", "closed"); err == nil {
			t.Fatal("expected error for non-integer issue id, got nil")
		}

		if rec.hits != 0 {
			t.Errorf("server hits = %d, want 0", rec.hits)
		}
	})

	t.Run("wraps a non-2xx response as an error", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		mux.HandleFunc("PATCH /api/v1/repos/a/b/issues/42", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
		})

		srv := httptest.NewServer(mux)
		defer srv.Close()

		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if err := a.UpdateIssueStatus(t.Context(), "42", "closed"); err == nil {
			t.Fatal("expected error on 403, got nil")
		}
	})
}

func TestIsIssueClosed(t *testing.T) {
	t.Parallel()

	// newGetServer serves GET /api/v1/repos/a/b/issues/42 with handler and
	// returns an adapter configured for project a/b.
	newGetAdapter := func(t *testing.T, handler http.HandlerFunc) tracker.Tracker {
		t.Helper()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/a/b/issues/42", handler)

		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)

		return newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})
	}

	t.Run("returns true for closed issue", func(t *testing.T) {
		t.Parallel()

		a := newGetAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"number":42,"state":"closed"}`)
		})

		closed, err := a.IsIssueClosed(t.Context(), "42")
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if !closed {
			t.Fatal("want closed=true")
		}
	})

	t.Run("returns false for open issue", func(t *testing.T) {
		t.Parallel()

		a := newGetAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"number":42,"state":"open"}`)
		})

		closed, err := a.IsIssueClosed(t.Context(), "42")
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if closed {
			t.Fatal("want closed=false")
		}
	})

	t.Run("returns ErrIssueNotFound on 404", func(t *testing.T) {
		t.Parallel()

		a := newGetAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		})

		_, err := a.IsIssueClosed(t.Context(), "42")
		if !errors.Is(err, tracker.ErrIssueNotFound) {
			t.Fatalf("got %v, want ErrIssueNotFound", err)
		}
	})

	t.Run("wraps other transport errors", func(t *testing.T) {
		t.Parallel()

		a := newGetAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `boom`, http.StatusInternalServerError)
		})

		_, err := a.IsIssueClosed(t.Context(), "42")
		if err == nil || errors.Is(err, tracker.ErrIssueNotFound) {
			t.Fatalf("want wrapped non-404 error, got %v", err)
		}
	})

	t.Run("returns error when no projects are configured", func(t *testing.T) {
		t.Parallel()

		a, err := New(config.IssueTrackerConfig{URL: "https://codeberg.org", Token: "x"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		if _, err := a.IsIssueClosed(t.Context(), "42"); err == nil {
			t.Error("expected error when Projects is empty, got nil")
		}
	})
}

func TestRegistration(t *testing.T) {
	t.Parallel()

	for _, typ := range []string{"forgejo", "gitea"} {
		t.Run("tracker.New resolves type "+typ, func(t *testing.T) {
			t.Parallel()

			a, err := tracker.New(config.IssueTrackerConfig{Type: typ, URL: "https://example.org", Token: "x"})
			if err != nil {
				t.Fatalf("tracker.New(%q): %v", typ, err)
			}

			if _, ok := a.(*forgejoAdapter); !ok {
				t.Fatalf("tracker.New(%q) returned %T, want *forgejoAdapter", typ, a)
			}
		})
	}
}

func TestAddComment(t *testing.T) {
	t.Parallel()

	type commentRecorder struct {
		hits int
		body struct {
			Body string `json:"body"`
		}
	}

	newCommentServer := func(t *testing.T) (*httptest.Server, *commentRecorder) {
		t.Helper()

		rec := &commentRecorder{}
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v1/repos/a/b/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
			rec.hits++
			_ = json.NewDecoder(r.Body).Decode(&rec.body)
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":1,"body":"`+rec.body.Body+`"}`)
		})

		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)

		return srv, rec
	}

	t.Run("posts the body to the issue comments endpoint", func(t *testing.T) {
		t.Parallel()

		srv, rec := newCommentServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		c, err := a.AddComment(t.Context(), "42", "needs tests")
		if err != nil {
			t.Fatalf("AddComment: %v", err)
		}
		if c.ID != "1" {
			t.Errorf("comment ID = %q, want 1", c.ID)
		}

		if rec.hits != 1 {
			t.Errorf("server hits = %d, want 1", rec.hits)
		}

		if rec.body.Body != "needs tests" {
			t.Errorf(`body = %q, want "needs tests"`, rec.body.Body)
		}
	})

	t.Run("surfaces a non-2xx response as an error", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		t.Cleanup(srv.Close)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if _, err := a.AddComment(t.Context(), "42", "x"); err == nil {
			t.Error("expected error on 403, got nil")
		}
	})

	t.Run("rejects a non-numeric issue id", func(t *testing.T) {
		t.Parallel()

		srv, rec := newCommentServer(t)
		a := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")})

		if _, err := a.AddComment(t.Context(), "abc", "x"); err == nil {
			t.Error("expected error for non-numeric id")
		}

		if rec.hits != 0 {
			t.Errorf("server hits = %d, want 0", rec.hits)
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

// newMirrorAdapter returns the concrete adapter for project a/b, served by handler.
func newMirrorAdapter(t *testing.T, handler http.HandlerFunc) *forgejoAdapter {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	a, ok := newTestAdapter(t, srv, config.IssueTrackerConfig{Projects: withProjects("a/b")}).(*forgejoAdapter)
	if !ok {
		t.Fatal("New did not return a *forgejoAdapter")
	}

	return a
}

func TestListIssues_Project(t *testing.T) {
	t.Parallel()

	a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/repos/a/b/issues" ||
			q.Get("state") != "open" || q.Get("type") != "issues" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.String(), http.StatusBadRequest)

			return
		}
		switch q.Get("page") {
		case "1":
			fmt.Fprint(w, `[
				{"number": 7, "title": "Bug", "body": "Steps", "state": "open", "created_at": "2026-09-01T10:00:00+02:00"},
				{"number": 8, "title": "A pull request", "state": "open", "pull_request": {}, "created_at": "2026-09-02T08:00:00Z"}
			]`)
		case "2":
			fmt.Fprint(w, `[{"number": 9, "title": "Second page", "state": "open", "created_at": "2026-09-03T08:00:00Z"}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	})

	got, err := a.ListIssues(t.Context())

	t.Run("no error", func(t *testing.T) {
		if err != nil {
			t.Fatalf("ListIssues: %v", err)
		}
	})
	t.Run("pull requests are dropped and pages are walked until an empty one", func(t *testing.T) {
		if len(got) != 2 || got[0].ID != "7" || got[1].ID != "9" {
			t.Fatalf("issues = %+v", got)
		}
	})
	t.Run("an issue carries its fields and creation date", func(t *testing.T) {
		if len(got) == 0 {
			t.Fatal("no issue")
		}
		iss := got[0]
		if iss.Subject != "Bug" || iss.Description != "Steps" || iss.Status != "open" || iss.Project != "a/b" {
			t.Errorf("issue = %+v", iss)
		}
		if want := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC); !iss.CreatedAt.Equal(want) {
			t.Errorf("CreatedAt = %v, want %v", iss.CreatedAt, want)
		}
	})
}

func TestCreateIssue(t *testing.T) {
	t.Parallel()

	var sent struct{ Title, Body string }
	a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/a/b/issues" {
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

func TestMirrorCalls_ServerError(t *testing.T) {
	t.Parallel()

	a := newMirrorAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	})

	t.Run("ListIssues reports the status", func(t *testing.T) {
		if _, err := a.ListIssues(t.Context()); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("CreateIssue reports the status", func(t *testing.T) {
		if _, err := a.CreateIssue(t.Context(), "Bug", ""); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v", err)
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
			a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/repos/a/b/issues/57" {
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

const forgejoIssue42 = `{"number":42,"title":"T","body":"D","state":"closed","created_at":"2026-09-01T08:00:00Z","updated_at":"2026-09-02T09:00:00Z","labels":[{"id":1,"name":"bug"},{"id":2,"name":"ui"}]}`

func TestGetIssue(t *testing.T) {
	t.Parallel()

	t.Run("returns title, body, labels, updated time and the closed state", func(t *testing.T) {
		t.Parallel()

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/repos/a/b/issues/42" {
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)

				return
			}
			fmt.Fprint(w, forgejoIssue42)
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

		a := newMirrorAdapter(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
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
		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/repos/a/b/issues/42" {
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)

				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			fmt.Fprint(w, forgejoIssue42)
		})

		if err := a.UpdateIssue(t.Context(), "42", "New T", "New D"); err != nil || got.Title != "New T" || got.Body != "New D" {
			t.Errorf("err = %v, sent %+v", err, got)
		}
	})
}

func TestListLabels(t *testing.T) {
	t.Parallel()

	t.Run("walks the pages of the repository's labels", func(t *testing.T) {
		t.Parallel()

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/v1/orgs/a/labels":
				http.NotFound(w, r) // the owner is a user
			case r.URL.Path != "/api/v1/repos/a/b/labels":
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)
			case r.URL.Query().Get("page") == "1":
				fmt.Fprint(w, `[{"id":1,"name":"bug"},{"id":2,"name":"ui"}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		})

		if got, err := a.ListLabels(t.Context()); err != nil || !slices.Equal(got, []string{"bug", "ui"}) {
			t.Errorf("ListLabels = %q, %v", got, err)
		}
	})

	t.Run("keeps the repository's labels when the org endpoint is forbidden", func(t *testing.T) {
		t.Parallel()

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/v1/orgs/a/labels":
				http.Error(w, "token lacks read:organization", http.StatusForbidden)
			case r.URL.Path != "/api/v1/repos/a/b/labels":
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)
			case r.URL.Query().Get("page") == "1":
				fmt.Fprint(w, `[{"id":1,"name":"bug"}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		})

		if got, err := a.ListLabels(t.Context()); err != nil || !slices.Equal(got, []string{"bug"}) {
			t.Errorf("ListLabels = %q, %v", got, err)
		}
	})

	t.Run("adds the organisation's labels, the repository's name winning", func(t *testing.T) {
		t.Parallel()

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Query().Get("page") != "1":
				fmt.Fprint(w, `[]`)
			case r.URL.Path == "/api/v1/repos/a/b/labels":
				fmt.Fprint(w, `[{"id":1,"name":"bug"}]`)
			case r.URL.Path == "/api/v1/orgs/a/labels":
				fmt.Fprint(w, `[{"id":7,"name":"org-wide"},{"id":8,"name":"bug"}]`)
			default:
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)
			}
		})

		if got, err := a.ListLabels(t.Context()); err != nil || !slices.Equal(got, []string{"bug", "org-wide"}) {
			t.Errorf("ListLabels = %q, %v", got, err)
		}
	})
}

func TestSetLabels(t *testing.T) {
	t.Parallel()

	type server struct {
		created      []string
		put          []int
		orgForbidden bool // the org labels answer 403
	}

	newServer := func(t *testing.T) (*forgejoAdapter, *server) {
		t.Helper()

		s := &server{}
		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/a/b/issues/42":
				fmt.Fprint(w, `{"number":42,"labels":[{"id":9,"name":"on-issue"}]}`)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/a/b/labels":
				if r.URL.Query().Get("page") == "1" {
					fmt.Fprint(w, `[{"id":1,"name":"bug"}]`)
				} else {
					fmt.Fprint(w, `[]`)
				}
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/a/labels":
				if s.orgForbidden {
					http.Error(w, "token lacks read:organization", http.StatusForbidden)
				} else if r.URL.Query().Get("page") == "1" {
					fmt.Fprint(w, `[{"id":7,"name":"org-wide"}]`)
				} else {
					fmt.Fprint(w, `[]`)
				}
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/a/b/labels":
				var body struct {
					Name string `json:"name"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				s.created = append(s.created, body.Name)
				w.WriteHeader(http.StatusCreated)
				fmt.Fprintf(w, `{"id":%d,"name":%q}`, 10+len(s.created), body.Name)
			case r.Method == http.MethodPut && r.URL.Path == "/api/v1/repos/a/b/issues/42/labels":
				var body struct {
					Labels []int `json:"labels"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				s.put = body.Labels
				fmt.Fprint(w, `[]`)
			default:
				http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			}
		})

		return a, s
	}

	t.Run("creates the missing labels, then replaces the issue's set by ID", func(t *testing.T) {
		t.Parallel()

		a, s := newServer(t)
		if err := a.SetLabels(t.Context(), "42", []string{"bug", "urgent"}); err != nil {
			t.Fatalf("SetLabels: %v", err)
		}
		if !slices.Equal(s.created, []string{"urgent"}) || !slices.Equal(s.put, []int{1, 11}) {
			t.Errorf("created %q, put %v", s.created, s.put)
		}
	})

	t.Run("a label on the issue the token cannot list is kept by ID, not created", func(t *testing.T) {
		t.Parallel()

		a, s := newServer(t)
		s.orgForbidden = true
		if err := a.SetLabels(t.Context(), "42", []string{"on-issue", "bug"}); err != nil {
			t.Fatalf("SetLabels: %v", err)
		}
		if len(s.created) != 0 || !slices.Equal(s.put, []int{9, 1}) {
			t.Errorf("created %q, put %v", s.created, s.put)
		}
	})

	t.Run("an organisation label is kept by ID, not created", func(t *testing.T) {
		t.Parallel()

		a, s := newServer(t)
		if err := a.SetLabels(t.Context(), "42", []string{"bug", "org-wide"}); err != nil {
			t.Fatalf("SetLabels: %v", err)
		}
		if len(s.created) != 0 || !slices.Equal(s.put, []int{1, 7}) {
			t.Errorf("created %q, put %v", s.created, s.put)
		}
	})

	t.Run("an empty set clears the labels and creates nothing", func(t *testing.T) {
		t.Parallel()

		a, s := newServer(t)
		if err := a.SetLabels(t.Context(), "42", nil); err != nil || len(s.created) != 0 || len(s.put) != 0 {
			t.Errorf("err = %v, created %q, put %v", err, s.created, s.put)
		}
	})
}

func TestListComments(t *testing.T) {
	t.Parallel()

	t.Run("returns the comments oldest first and drops empty bodies", func(t *testing.T) {
		t.Parallel()

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/repos/a/b/issues/42/comments" {
				http.Error(w, "unexpected "+r.URL.Path, http.StatusBadRequest)

				return
			}
			if r.URL.Query().Get("page") != "1" {
				fmt.Fprint(w, `[]`)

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

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") != "1" {
				fmt.Fprint(w, `[]`)

				return
			}
			fmt.Fprint(w, `[`+strings.Replace(forgejoIssue42, `"closed"`, `"open"`, 1)+`]`)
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

		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/user" {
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

		a := newMirrorAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "down", http.StatusInternalServerError)
		})
		if _, err := a.CurrentUser(t.Context()); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestAssignToMe(t *testing.T) {
	t.Parallel()

	t.Run("the token's user becomes the issue's assignee", func(t *testing.T) {
		t.Parallel()

		var sent struct{ Assignees []string }
		a := newMirrorAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
				fmt.Fprint(w, `{"login": "alice"}`)
			case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/repos/a/b/issues/57":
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

		a := newMirrorAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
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
			case strings.HasSuffix(r.URL.Path, "/issues") && r.URL.Query().Get("page") == "1":
				fmt.Fprint(w, "["+one+"]")
			case strings.HasSuffix(r.URL.Path, "/issues"):
				fmt.Fprint(w, "[]")
			default:
				fmt.Fprint(w, `{"login": "me"}`)
			}
		}
	}

	t.Run("listing reports author and assignees in order", func(t *testing.T) {
		t.Parallel()

		got, err := newMirrorAdapter(t, serve(assigned)).ListIssues(t.Context())
		if err != nil || len(got) != 1 || got[0].Author != "alice" || !slices.Equal(got[0].Assignees, []string{"bob", "carol"}) {
			t.Errorf("ListIssues = %+v, %v", got, err)
		}
	})
	t.Run("a single read reports them too", func(t *testing.T) {
		t.Parallel()

		got, err := newMirrorAdapter(t, serve(assigned)).GetIssue(t.Context(), "42")
		if err != nil || got.Author != "alice" || !slices.Equal(got.Assignees, []string{"bob", "carol"}) {
			t.Errorf("GetIssue = %+v, %v", got, err)
		}
	})
	t.Run("a deleted author is empty", func(t *testing.T) {
		t.Parallel()

		got, err := newMirrorAdapter(t, serve(`{"number": 42, "title": "T", "state": "open", "user": null}`)).GetIssue(t.Context(), "42")
		if err != nil || got.Author != "" || got.Assignees != nil {
			t.Errorf("GetIssue = %+v, %v", got, err)
		}
	})
}
