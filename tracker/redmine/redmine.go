package redmine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/piprim/git-zf/config"
	"github.com/piprim/git-zf/internal/text"
	"github.com/piprim/git-zf/tracker"
)

const trackerType = "redmine"

type status struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	//nolint:tagliatelle // Redmine wire format
	IsClosed bool `json:"is_closed"`
}

type project struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Identifier string `json:"identifier"`
}

// journal is one entry of a Redmine issue's journals: a comment when Notes
// is not empty.
type journal struct {
	ID   int `json:"id"`
	User *struct {
		Name string `json:"name"`
	} `json:"user"`
	Notes string `json:"notes"`
	//nolint:tagliatelle // Redmine wire format
	CreatedOn time.Time `json:"created_on"`
}

type issue struct {
	ID          int      `json:"id"`
	Subject     string   `json:"subject"`
	Description string   `json:"description"`
	Status      *status  `json:"status"`
	Project     *project `json:"project"`
	//nolint:tagliatelle // Redmine wire format
	CreatedOn time.Time `json:"created_on"`
	//nolint:tagliatelle // Redmine wire format
	UpdatedOn time.Time `json:"updated_on"`
	Journals  []journal `json:"journals"`
	//nolint:tagliatelle // Redmine wire format
	AssignedTo *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"assigned_to"`
	Author *author `json:"author"`
}

// author is who opened an issue, as Redmine names its users.
type author struct {
	Name string `json:"name"`
}

type currentUserResponse struct {
	User struct {
		ID int `json:"id"`
	} `json:"user"`
}

type issuesResponse struct {
	Issues []issue `json:"issues"`
	//nolint:tagliatelle // Needed by redmine
	TotalCount int `json:"total_count"`
}

type redmineAdapter struct {
	cfg  config.IssueTrackerConfig
	http *http.Client
	// meID is the authenticated user's ID once me looked it up.
	meID int
}

// New creates a Redmine adapter from cfg.
func New(cfg config.IssueTrackerConfig) (tracker.Tracker, error) {
	if cfg.URL == "" {
		return nil, errors.New("redmine: URL is required")
	}
	if cfg.Token == "" {
		return nil, errors.New("redmine: Token is required")
	}

	return &redmineAdapter{cfg: cfg, http: &http.Client{}}, nil
}

// ListIssues fetches the open issues of each configured project (a slug or a
// numeric ID), whoever they are assigned to. Without projects, it fetches
// every open issue the authenticated user can see across the whole tracker.
func (a *redmineAdapter) ListIssues(ctx context.Context) ([]tracker.Issue, error) {
	if len(a.cfg.Projects) == 0 {
		return a.listPages(ctx, "/issues.json?status_id=open", "")
	}

	var out []tracker.Issue

	for _, p := range a.cfg.IDs() {
		issues, err := a.listPages(ctx, "/projects/"+url.PathEscape(p)+"/issues.json?status_id=open", p)
		if err != nil {
			return nil, fmt.Errorf("project %q: %w", p, err)
		}

		out = append(out, issues...)
	}

	return out, nil
}

// listPages GETs the issues of path, walking offset until total_count. Every
// issue is reported under project; when project is empty, the name comes
// from the issue itself.
func (a *redmineAdapter) listPages(ctx context.Context, path, project string) ([]tracker.Issue, error) {
	var out []tracker.Issue

	for offset := 0; ; offset += projectPageSize {
		var payload issuesResponse
		if _, err := a.getJSON(ctx, fmt.Sprintf("%s&limit=%d&offset=%d", path, projectPageSize, offset), &payload); err != nil {
			return nil, fmt.Errorf("fetch redmine issues: %w", err)
		}

		me, err := a.meFor(ctx, payload.Issues)
		if err != nil {
			return nil, err
		}
		out = append(out, toIssues(payload.Issues, project, me)...)

		if len(payload.Issues) == 0 || offset+len(payload.Issues) >= payload.TotalCount {
			break
		}
	}

	return out, nil
}

// meFor returns the authenticated user's ID when one of issues has an
// assignee, 0 otherwise: the lookup is made once, and only when it matters.
func (a *redmineAdapter) meFor(ctx context.Context, issues []issue) (int, error) {
	assigned := false
	for i := range issues {
		assigned = assigned || issues[i].AssignedTo != nil
	}
	if !assigned {
		return 0, nil
	}

	return a.me(ctx)
}

// me returns the authenticated user's ID, looked up once.
func (a *redmineAdapter) me(ctx context.Context) (int, error) {
	if a.meID == 0 {
		var payload currentUserResponse
		if _, err := a.getJSON(ctx, "/users/current.json", &payload); err != nil {
			return 0, fmt.Errorf("redmine: current user: %w", err)
		}
		a.meID = payload.User.ID
	}

	return a.meID, nil
}

// CurrentUser returns the authenticated user's name as Redmine writes it on
// an issue assigned to them. The format of a name is a setting of the
// instance, so it is read from such an issue, open or closed, in any project,
// and never built from the user's first and last names: "" when the user was
// never assigned one, which leaves nothing to tell theirs from.
func (a *redmineAdapter) CurrentUser(ctx context.Context) (string, error) {
	me, err := a.me(ctx)
	if err != nil {
		return "", err
	}

	// The numeric ID, not "me": that one also matches the user's groups.
	var payload issuesResponse
	path := "/issues.json?status_id=*&limit=1&assigned_to_id=" + strconv.Itoa(me)
	if _, err := a.getJSON(ctx, path, &payload); err != nil {
		return "", fmt.Errorf("redmine: current user's name: %w", err)
	}
	for i := range payload.Issues {
		if to := payload.Issues[i].AssignedTo; to != nil && to.ID == me {
			return text.Line(to.Name), nil
		}
	}

	return "", nil
}

// AssignToMe makes the authenticated user the issue's assignee.
func (a *redmineAdapter) AssignToMe(ctx context.Context, issueID string) error {
	me, err := a.me(ctx)
	if err != nil {
		return err
	}

	type fields struct {
		//nolint:tagliatelle // Redmine wire format
		AssignedToID int `json:"assigned_to_id"`
	}
	type body struct {
		Issue fields `json:"issue"`
	}

	return a.putIssue(ctx, issueID, "assignee", body{Issue: fields{AssignedToID: me}})
}

// toIssues converts Redmine issues. Every issue is reported under project;
// when project is empty, the name comes from the issue itself. me is the
// authenticated user's ID, 0 when unknown.
func toIssues(issues []issue, project string, me int) []tracker.Issue {
	result := make([]tracker.Issue, 0, len(issues))
	for _, iss := range issues {
		statusName, closed := "", false
		if iss.Status != nil {
			statusName, closed = iss.Status.Name, iss.Status.IsClosed
		}
		var labels []string
		if statusName != "" {
			labels = []string{statusName}
		}
		var author string
		if iss.Author != nil {
			author = iss.Author.Name
		}
		// Redmine assigns an issue to one user at most.
		var assignees []string
		if iss.AssignedTo != nil && iss.AssignedTo.Name != "" {
			assignees = []string{iss.AssignedTo.Name}
		}

		result = append(result, tracker.Issue{
			Author:       author,
			Assignees:    assignees,
			TrackerType:  trackerType,
			ID:           strconv.Itoa(iss.ID),
			Subject:      iss.Subject,
			Description:  iss.Description,
			Status:       statusName,
			Project:      cmp.Or(project, redmineProjectName(iss.Project)),
			Labels:       labels,
			CreatedAt:    iss.CreatedOn,
			UpdatedAt:    iss.UpdatedOn,
			Closed:       closed,
			AssignedToMe: me != 0 && iss.AssignedTo != nil && iss.AssignedTo.ID == me,
		}.Clean())
	}

	return result
}

// getJSON GETs path, relative to the tracker URL, and decodes a 200 response
// into dst. It returns the HTTP status (0 when the request did not complete)
// so a caller can tell a 404 apart.
func (a *redmineAdapter) getJSON(ctx context.Context, path string, dst any) (int, error) {
	endpoint := strings.TrimRight(a.cfg.URL, "/") + path

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("X-Redmine-API-Key", a.cfg.Token)

	resp, err := a.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return resp.StatusCode, fmt.Errorf("decode response: %w", err)
	}

	return resp.StatusCode, nil
}

// issueStatuses fetches every status from GET /issue_statuses.json.
func (a *redmineAdapter) issueStatuses(ctx context.Context) ([]status, error) {
	var payload struct {
		//nolint:tagliatelle // Redmine wire format
		Statuses []status `json:"issue_statuses"`
	}
	if _, err := a.getJSON(ctx, "/issue_statuses.json", &payload); err != nil {
		return nil, fmt.Errorf("fetch issue statuses: %w", err)
	}

	return payload.Statuses, nil
}

// ListStatuses returns every available status name.
func (a *redmineAdapter) ListStatuses(ctx context.Context) ([]string, error) {
	statuses, err := a.issueStatuses(ctx)
	if err != nil {
		return nil, err
	}

	names := make([]string, len(statuses))
	for i, s := range statuses {
		names[i] = s.Name
	}

	return names, nil
}

// UpdateIssueStatus resolves statusName via GET /issue_statuses.json then PUTs
// only the status_id: a minimal payload, because sending every issue field
// (category_id:0 among them) triggers Redmine validation errors on issues with
// no category assigned.
func (a *redmineAdapter) UpdateIssueStatus(ctx context.Context, issueID, statusNameOrID string) error {
	statuses, err := a.issueStatuses(ctx)
	if err != nil {
		return err
	}

	var statusID int
	found := false

	for _, s := range statuses {
		if !strings.EqualFold(s.Name, statusNameOrID) {
			continue
		}

		statusID = s.ID
		found = true

		break
	}

	if !found {
		statusID, err = strconv.Atoi(statusNameOrID)
		if err != nil {
			return fmt.Errorf("status %q not found in Redmine", statusNameOrID)
		}
	}

	return a.setStatusID(ctx, issueID, statusID)
}

// setStatusID PUTs only the status_id: a minimal payload, because sending
// every issue field (category_id:0 among them) triggers Redmine validation
// errors on issues with no category assigned.
func (a *redmineAdapter) setStatusID(ctx context.Context, issueID string, statusID int) error {
	type issueUpdate struct {
		//nolint:tagliatelle // Redmine need it
		StatusID int `json:"status_id"`
	}
	type body struct {
		Issue issueUpdate `json:"issue"`
	}

	return a.putIssue(ctx, issueID, "status", body{Issue: issueUpdate{StatusID: statusID}})
}

const projectPageSize = 100

// project returns the single configured project.
func (a *redmineAdapter) project() (string, error) {
	if len(a.cfg.Projects) != 1 {
		return "", fmt.Errorf("redmine: exactly one project must be configured (got %d)", len(a.cfg.Projects))
	}

	return a.cfg.Projects[0].ID, nil
}

// CreateIssue creates an issue in the configured project via POST /issues.json.
func (a *redmineAdapter) CreateIssue(ctx context.Context, title, description string) (tracker.Issue, error) {
	p, err := a.project()
	if err != nil {
		return tracker.Issue{}, err
	}

	type newIssue struct {
		//nolint:tagliatelle // Redmine wire format
		ProjectID   string `json:"project_id"`
		Subject     string `json:"subject"`
		Description string `json:"description"`
	}

	body := struct {
		Issue newIssue `json:"issue"`
	}{newIssue{ProjectID: p, Subject: title, Description: description}}

	resp, err := a.sendJSON(ctx, http.MethodPost, strings.TrimRight(a.cfg.URL, "/")+"/issues.json", body)
	if err != nil {
		return tracker.Issue{}, fmt.Errorf("redmine: create issue: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated {
		// A 422 is the common failure (a required custom field, no default
		// tracker): Redmine says why in the body.
		return tracker.Issue{}, fmt.Errorf("redmine: create issue: %w", unexpectedStatus(resp))
	}

	var payload struct {
		Issue issue `json:"issue"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return tracker.Issue{}, fmt.Errorf("redmine: decode created issue: %w", err)
	}

	return toIssues([]issue{payload.Issue}, p, 0)[0], nil
}

// SetIssueOpen closes the issue with the tracker's first closed status, or
// reopens it with its first status that is not closed: Redmine has no fixed
// status names.
func (a *redmineAdapter) SetIssueOpen(ctx context.Context, issueID string, open bool) error {
	statuses, err := a.issueStatuses(ctx)
	if err != nil {
		return err
	}

	for _, s := range statuses {
		if s.IsClosed != open {
			return a.setStatusID(ctx, issueID, s.ID)
		}
	}

	return fmt.Errorf("redmine: no status with is_closed=%t to set on issue %s", !open, issueID)
}

// AddComment adds body as a journal note via PUT /issues/{id}.json with
// {"issue":{"notes": body}} — Redmine's comment mechanism.
func (a *redmineAdapter) AddComment(ctx context.Context, issueID, body string) (tracker.Comment, error) {
	type issueNotes struct {
		Notes string `json:"notes"`
	}
	type payload struct {
		Issue issueNotes `json:"issue"`
	}

	if err := a.putIssue(ctx, issueID, "comment", payload{Issue: issueNotes{Notes: body}}); err != nil {
		return tracker.Comment{}, err
	}

	comments, err := a.ListComments(ctx, issueID)
	if err != nil {
		return tracker.Comment{}, fmt.Errorf("redmine: read back comment on issue %s: %w", issueID, err)
	}
	for i := len(comments) - 1; i >= 0; i-- {
		if comments[i].Body == body {
			return comments[i], nil
		}
	}

	return tracker.Comment{}, fmt.Errorf("redmine: comment on issue %s posted but not found in its journals", issueID)
}

// putIssue JSON-encodes payload and PUTs it to /issues/{id}.json. what names
// the operation in error messages ("status", "comment").
func (a *redmineAdapter) putIssue(ctx context.Context, issueID, what string, payload any) error {
	endpoint := fmt.Sprintf("%s/issues/%s.json", strings.TrimRight(a.cfg.URL, "/"), issueID)

	resp, err := a.sendJSON(ctx, http.MethodPut, endpoint, payload)
	if err != nil {
		return fmt.Errorf("update issue %s %s: %w", issueID, what, err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("update issue %s %s: %w", issueID, what, unexpectedStatus(resp))
	}

	return nil
}

// sendJSON JSON-encodes payload and sends it to endpoint with the API key.
// The caller closes the response body.
func (a *redmineAdapter) sendJSON(ctx context.Context, method, endpoint string, payload any) (*http.Response, error) {
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Redmine-API-Key", a.cfg.Token)

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}

	return resp, nil
}

// unexpectedStatus describes a response Redmine was not expected to give,
// with its body: that is where Redmine explains a rejection.
func unexpectedStatus(resp *http.Response) error {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		body = []byte("unreachable content")
	}

	//nolint:err113 // one-off text
	return fmt.Errorf(`unexpected HTTP %d with content: "%s"`, resp.StatusCode, string(body))
}

// getIssue reads one issue; query is appended to the path ("?include=journals").
func (a *redmineAdapter) getIssue(ctx context.Context, issueID, query string) (issue, error) {
	var payload struct {
		Issue issue `json:"issue"`
	}
	code, err := a.getJSON(ctx, "/issues/"+url.PathEscape(issueID)+".json"+query, &payload)
	if code == http.StatusNotFound {
		return issue{}, tracker.ErrIssueNotFound
	}
	if err != nil {
		return issue{}, fmt.Errorf("redmine: get issue %s: %w", issueID, err)
	}

	return payload.Issue, nil
}

// GetIssue reads one issue. HTTP 404 → tracker.ErrIssueNotFound.
func (a *redmineAdapter) GetIssue(ctx context.Context, issueID string) (tracker.Issue, error) {
	iss, err := a.getIssue(ctx, issueID, "")
	if err != nil {
		return tracker.Issue{}, err
	}
	p, _ := a.project()

	return toIssues([]issue{iss}, p, 0)[0], nil
}

// IsIssueClosed asks Redmine for the issue and reads status.is_closed.
func (a *redmineAdapter) IsIssueClosed(ctx context.Context, issueID string) (bool, error) {
	iss, err := a.GetIssue(ctx, issueID)
	if err != nil {
		return false, err
	}

	return iss.Closed, nil
}

// UpdateIssue PUTs subject and description only, the way setStatusID sends
// only the status: a fuller payload trips Redmine's validation.
func (a *redmineAdapter) UpdateIssue(ctx context.Context, issueID, title, description string) error {
	type fields struct {
		Subject     string `json:"subject"`
		Description string `json:"description"`
	}
	type body struct {
		Issue fields `json:"issue"`
	}

	return a.putIssue(ctx, issueID, "content", body{Issue: fields{Subject: title, Description: description}})
}

// SingleLabel reports that a Redmine issue has one label: its status.
func (*redmineAdapter) SingleLabel() bool { return true }

// ListLabels returns the status names: on Redmine the status is the label.
func (a *redmineAdapter) ListLabels(ctx context.Context) ([]string, error) {
	return a.ListStatuses(ctx)
}

// SetLabels sets the status named by the one label. Zero or several names,
// or a name that is not a status, break the rule: tracker.ErrLabelRule.
func (a *redmineAdapter) SetLabels(ctx context.Context, issueID string, labels []string) error {
	if len(labels) != 1 {
		return fmt.Errorf("%w: redmine wants exactly one label, the status, got %d", tracker.ErrLabelRule, len(labels))
	}

	statuses, err := a.issueStatuses(ctx)
	if err != nil {
		return err
	}
	for _, s := range statuses {
		if strings.EqualFold(s.Name, labels[0]) {
			return a.setStatusID(ctx, issueID, s.ID)
		}
	}

	return fmt.Errorf("%w: %q is not a redmine status", tracker.ErrLabelRule, labels[0])
}

// ListComments returns the issue's journals that carry notes, oldest first.
func (a *redmineAdapter) ListComments(ctx context.Context, issueID string) ([]tracker.Comment, error) {
	iss, err := a.getIssue(ctx, issueID, "?include=journals")
	if err != nil {
		return nil, err
	}

	var out []tracker.Comment
	for _, j := range iss.Journals {
		if j.Notes == "" {
			continue
		}
		author := ""
		if j.User != nil {
			author = j.User.Name
		}
		out = append(out, tracker.Comment{ID: strconv.Itoa(j.ID), Author: author, Body: j.Notes, CreatedAt: j.CreatedOn}.Clean())
	}
	slices.SortStableFunc(out, func(x, y tracker.Comment) int { return x.CreatedAt.Compare(y.CreatedAt) })

	return out, nil
}

// redmineProjectName picks the slug, then the display name, then the numeric
// ID as a last resort; returns "" when the project is omitted from the response.
func redmineProjectName(p *project) string {
	if p == nil {
		return ""
	}
	if p.Identifier != "" {
		return p.Identifier
	}
	if p.Name != "" {
		return p.Name
	}

	return strconv.Itoa(p.ID)
}
