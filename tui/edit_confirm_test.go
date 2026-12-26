package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/x/ansi"
)

// pump sends msg to m, then what the commands it returns answer, and reports
// whether one of them ended the program. A command that waits (the cursor's
// blink) is left behind.
func pump(m tea.Model, msg tea.Msg) (quit bool) {
	_, cmd := m.Update(msg)

	return pumpCmd(m, cmd)
}

func pumpCmd(m tea.Model, cmd tea.Cmd) (quit bool) {
	if cmd == nil {
		return false
	}
	answer := make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()

	select {
	case msg := <-answer:
		switch msg := msg.(type) {
		case tea.QuitMsg:
			return true
		case tea.BatchMsg:
			for _, c := range msg {
				quit = pumpCmd(m, c) || quit
			}

			return quit
		case nil:
			return false
		default:
			return pump(m, msg)
		}
	case <-time.After(100 * time.Millisecond):
		return false
	}
}

// started is m after Init, as a program would have it before the first key.
func started(m *editConfirm) *editConfirm {
	pumpCmd(m, m.Init())

	return m
}

func TestEditConfirm(t *testing.T) {
	t.Parallel()

	keyE := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}}

	t.Run("e reports edit with the focus on Yes", func(t *testing.T) {
		t.Parallel()

		m := started(branchConfirm("q"))
		quit := pump(m, keyE)

		if !m.edit {
			t.Error("edit = false after e")
		}
		if !quit {
			t.Error("e did not end the program")
		}
	})

	t.Run("e reports edit with the focus on No", func(t *testing.T) {
		t.Parallel()

		m := started(branchConfirm("q"))
		pump(m, tea.KeyMsg{Type: tea.KeyRight})
		if m.yes {
			t.Fatal("the focus did not move to No")
		}
		quit := pump(m, keyE)

		if !m.edit || !quit {
			t.Errorf("edit = %v, quit = %v after e on No, want both true", m.edit, quit)
		}
	})

	t.Run("the default is Yes for a branch", func(t *testing.T) {
		t.Parallel()

		m := started(branchConfirm("q"))
		quit := pump(m, tea.KeyMsg{Type: tea.KeyEnter})

		if !m.yes || m.edit || !quit {
			t.Errorf("yes = %v, edit = %v, quit = %v, want true, false, true", m.yes, m.edit, quit)
		}
	})

	t.Run("the default is No for a worktree", func(t *testing.T) {
		t.Parallel()

		m := started(worktreeConfirm("q"))
		quit := pump(m, tea.KeyMsg{Type: tea.KeyEnter})

		if m.yes || m.edit || !quit {
			t.Errorf("yes = %v, edit = %v, quit = %v, want false, false, true", m.yes, m.edit, quit)
		}
	})

	t.Run("Esc aborts the form", func(t *testing.T) {
		t.Parallel()

		m := started(branchConfirm("q"))
		quit := pump(m, tea.KeyMsg{Type: tea.KeyEsc})

		if m.form.State != huh.StateAborted {
			t.Errorf("form state = %v, want aborted", m.form.State)
		}
		if !quit {
			t.Error("Esc did not end the program")
		}
	})

	t.Run("the hint is under the question", func(t *testing.T) {
		t.Parallel()

		view := ansi.Strip(started(branchConfirm("the question")).View())
		lines := strings.Split(view, "\n")

		if !strings.Contains(view, "the question") {
			t.Errorf("the view does not hold the question:\n%s", view)
		}
		if last := lines[len(lines)-1]; !strings.Contains(last, editHint) {
			t.Errorf("last line = %q, want it to hold %q", last, editHint)
		}
	})

	t.Run("the view is empty once the form is done", func(t *testing.T) {
		t.Parallel()

		for name, key := range map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				m := started(branchConfirm("q"))
				pump(m, tea.KeyMsg{Type: key})

				if view := m.View(); view != "" {
					t.Errorf("View() = %q, want empty", view)
				}
			})
		}
	})

	t.Run("the view is empty once e is pressed", func(t *testing.T) {
		t.Parallel()

		m := started(branchConfirm("q"))
		pump(m, keyE)

		if view := m.View(); view != "" {
			t.Errorf("View() = %q, want empty", view)
		}
	})

	t.Run("the hint line is counted in the form's height", func(t *testing.T) {
		t.Parallel()

		// huh only fits a form that needs more than the height it is told.
		title := strings.Repeat("line\n", 19) + "line"
		twin := func(height int) string {
			f := newEditConfirm(title, true).form
			runCmd(f, f.Init())
			drive(f, tea.WindowSizeMsg{Width: 80, Height: height})

			return f.View()
		}
		if twin(12) == twin(11) {
			t.Fatal("a form told 12 lines draws as one told 11: the test would prove nothing")
		}

		m := started(newEditConfirm(title, true))
		pump(m, tea.WindowSizeMsg{Width: 80, Height: 12})

		if m.form.View() != twin(11) {
			t.Errorf("the form of a 12-line screen does not draw as a form told 11 lines:\n%s", m.form.View())
		}
	})
}

func TestConfirmFormHeight(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name         string
		height, want int
	}{
		{"one line goes to the hint", 12, 11},
		{"two lines leave one", 2, 1},
		{"one line is the floor", 1, 1},
		{"no height is the floor", 0, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := confirmFormHeight(tt.height); got != tt.want {
				t.Errorf("confirmFormHeight(%d) = %d, want %d", tt.height, got, tt.want)
			}
		})
	}
}

func TestEditConfirmResult(t *testing.T) {
	t.Parallel()

	keyE := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}}
	after := func(m *editConfirm, msgs ...tea.Msg) *editConfirm {
		started(m)
		for _, msg := range msgs {
			pump(m, msg)
		}

		return m
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	errNoTTY := errors.New("no tty")

	t.Run("a done context wins over an interrupt", func(t *testing.T) {
		t.Parallel()

		confirmed, edit, err := editConfirmResult(cancelled, after(branchConfirm("q")), tea.ErrInterrupted)

		if !errors.Is(err, context.Canceled) || errors.Is(err, huh.ErrUserAborted) {
			t.Errorf("err = %v, want the context's and not an abort", err)
		}
		if confirmed || edit {
			t.Errorf("confirmed = %v, edit = %v, want both false", confirmed, edit)
		}
	})

	t.Run("a done context wins over an aborted form", func(t *testing.T) {
		t.Parallel()

		m := after(branchConfirm("q"), tea.KeyMsg{Type: tea.KeyEsc})
		confirmed, edit, err := editConfirmResult(cancelled, m, nil)

		if !errors.Is(err, context.Canceled) || errors.Is(err, huh.ErrUserAborted) {
			t.Errorf("err = %v, want the context's and not an abort", err)
		}
		if confirmed || edit {
			t.Errorf("confirmed = %v, edit = %v, want both false", confirmed, edit)
		}
	})

	t.Run("a done context wins over a yes", func(t *testing.T) {
		t.Parallel()

		m := after(branchConfirm("q"), tea.KeyMsg{Type: tea.KeyEnter})
		confirmed, _, err := editConfirmResult(cancelled, m, nil)

		if !errors.Is(err, context.Canceled) || confirmed {
			t.Errorf("confirmed = %v, err = %v, want false and the context's error", confirmed, err)
		}
	})

	t.Run("an interrupt is an abort", func(t *testing.T) {
		t.Parallel()

		confirmed, edit, err := editConfirmResult(t.Context(), after(branchConfirm("q")), tea.ErrInterrupted)

		if !errors.Is(err, huh.ErrUserAborted) || confirmed || edit {
			t.Errorf("got (%v, %v, %v), want (false, false, huh.ErrUserAborted)", confirmed, edit, err)
		}
	})

	t.Run("a failed program is an error, never a yes", func(t *testing.T) {
		t.Parallel()

		confirmed, edit, err := editConfirmResult(t.Context(), after(branchConfirm("q")), errNoTTY)

		if !errors.Is(err, errNoTTY) || confirmed || edit {
			t.Errorf("got (%v, %v, %v), want (false, false, an error wrapping %v)", confirmed, edit, err, errNoTTY)
		}
	})

	t.Run("Esc on the question is huh.ErrUserAborted", func(t *testing.T) {
		t.Parallel()

		m := after(branchConfirm("q"), tea.KeyMsg{Type: tea.KeyEsc})
		confirmed, edit, err := editConfirmResult(t.Context(), m, nil)

		if !errors.Is(err, huh.ErrUserAborted) || confirmed || edit {
			t.Errorf("got (%v, %v, %v), want (false, false, huh.ErrUserAborted)", confirmed, edit, err)
		}
	})

	t.Run("a program that ended with no answer is an abort, never the default yes", func(t *testing.T) {
		t.Parallel()

		confirmed, edit, err := editConfirmResult(t.Context(), after(branchConfirm("q")), nil)

		if !errors.Is(err, huh.ErrUserAborted) || confirmed || edit {
			t.Errorf("got (%v, %v, %v), want (false, false, huh.ErrUserAborted)", confirmed, edit, err)
		}
	})

	t.Run("e after Enter is still yes", func(t *testing.T) {
		t.Parallel()

		m := after(branchConfirm("q"), tea.KeyMsg{Type: tea.KeyEnter}, keyE)
		confirmed, edit, err := editConfirmResult(t.Context(), m, nil)

		if !confirmed || edit || err != nil {
			t.Errorf("got (%v, %v, %v), want (true, false, nil)", confirmed, edit, err)
		}
	})

	t.Run("e is edit", func(t *testing.T) {
		t.Parallel()

		confirmed, edit, err := editConfirmResult(t.Context(), after(branchConfirm("q"), keyE), nil)

		if confirmed || !edit || err != nil {
			t.Errorf("got (%v, %v, %v), want (false, true, nil)", confirmed, edit, err)
		}
	})

	t.Run("Enter on Yes is yes", func(t *testing.T) {
		t.Parallel()

		m := after(branchConfirm("q"), tea.KeyMsg{Type: tea.KeyEnter})
		confirmed, edit, err := editConfirmResult(t.Context(), m, nil)

		if !confirmed || edit || err != nil {
			t.Errorf("got (%v, %v, %v), want (true, false, nil)", confirmed, edit, err)
		}
	})

	t.Run("Enter on No is no", func(t *testing.T) {
		t.Parallel()

		m := after(worktreeConfirm("q"), tea.KeyMsg{Type: tea.KeyEnter})
		confirmed, edit, err := editConfirmResult(t.Context(), m, nil)

		if confirmed || edit || err != nil {
			t.Errorf("got (%v, %v, %v), want (false, false, nil)", confirmed, edit, err)
		}
	})
}
