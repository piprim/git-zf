package tui

import (
	"context"
	"errors"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

// editHint is the line under the question that creates a branch or a
// worktree.
const editHint = "e edit the name"

// editConfirm is a yes/no question that `e` leaves too: huh's confirm has no
// key of its own, so the model catches it before the form, as FormRunner
// catches ctrl+g. It is not IssueConfirm, which also asks questions where `e`
// means nothing.
type editConfirm struct {
	form *huh.Form
	yes  bool
	edit bool
}

// newEditConfirm asks title, with yes as the default answer.
func newEditConfirm(title string, yes bool) *editConfirm {
	m := &editConfirm{yes: yes}
	m.form = Form(huh.NewGroup(huh.NewConfirm().Title(title).Value(&m.yes)))
	m.form.SubmitCmd = tea.Quit
	m.form.CancelCmd = tea.Quit

	return m
}

// branchConfirm defaults to Yes, worktreeConfirm to No.
func branchConfirm(title string) *editConfirm   { return newEditConfirm(title, true) }
func worktreeConfirm(title string) *editConfirm { return newEditConfirm(title, false) }

// confirmFormHeight is the height left to the form under a screen of height:
// the hint takes one line.
func confirmFormHeight(height int) int { return max(1, height-1) }

func (m *editConfirm) Init() tea.Cmd { return m.form.Init() }

func (m *editConfirm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch typed := msg.(type) {
	case tea.KeyMsg:
		// A key queued behind Enter or Esc must not turn the answer into an edit.
		if m.form.State == huh.StateNormal && typed.String() == "e" {
			m.edit = true

			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		// clampHeight has taken formMargin already; the hint takes one more.
		return m.updateForm(tea.WindowSizeMsg{Width: typed.Width, Height: confirmFormHeight(typed.Height)})
	}

	return m.updateForm(msg)
}

func (m *editConfirm) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f, cmd := m.form.Update(msg)
	if form, ok := f.(*huh.Form); ok {
		m.form = form
	}

	return m, cmd
}

// View is empty once the form is done or `e` was pressed: neither the hint
// nor the question stays drawn above what comes next.
func (m *editConfirm) View() string {
	view := m.form.View()
	if view == "" || m.edit {
		return ""
	}

	return view + "\n" + HintStyle.Render(editHint)
}

// EditConfirmBranch asks title with Yes as the default answer. edit is true
// when the user pressed `e` to change the name; Esc is huh.ErrUserAborted.
func EditConfirmBranch(ctx context.Context, title string) (confirmed, edit bool, err error) {
	return runEditConfirm(ctx, branchConfirm(title))
}

// EditConfirmWorktree is EditConfirmBranch with No as the default answer.
func EditConfirmWorktree(ctx context.Context, title string) (confirmed, edit bool, err error) {
	return runEditConfirm(ctx, worktreeConfirm(title))
}

func runEditConfirm(ctx context.Context, m *editConfirm) (confirmed, edit bool, err error) {
	_, runErr := tea.NewProgram(
		m, tea.WithOutput(os.Stderr), tea.WithContext(ctx), tea.WithFilter(clampHeight),
	).Run()

	return editConfirmResult(ctx, m, runErr)
}

// editConfirmResult reads what the program left. The order matters: the
// default answer of a branch is yes, so a done context or a program that
// failed must be an error before the model is looked at, and a question
// left unanswered is an abort.
func editConfirmResult(ctx context.Context, m *editConfirm, runErr error) (confirmed, edit bool, err error) {
	switch {
	case ctx.Err() != nil:
		return false, false, fmt.Errorf("confirm: %w", ctx.Err())
	case errors.Is(runErr, tea.ErrInterrupted):
		return false, false, huh.ErrUserAborted
	case runErr != nil:
		return false, false, fmt.Errorf("confirm: %w", runErr)
	case m.form.State == huh.StateAborted:
		return false, false, huh.ErrUserAborted
	case m.edit:
		return false, true, nil
	case m.form.State != huh.StateCompleted:
		// The program ended with the question unanswered (stdin closed).
		return false, false, huh.ErrUserAborted
	}

	return m.yes, false, nil
}
