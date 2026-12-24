package pushflow

import (
	"context"
	"fmt"

	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tui"
)

// formFunc builds a form: tui.NewForm (Esc does nothing) or tui.Form (Esc
// aborts).
type formFunc func(groups ...*huh.Group) *huh.Form

// NewHuhTagForms returns the production TagForms. As in the push question,
// Ctrl+C aborts and Esc does nothing.
func NewHuhTagForms() TagForms { return tagForms(tui.NewForm) }

// NewEscTagForms is NewHuhTagForms for a push that nothing preceded (git zf
// push): Esc aborts too, with huh.ErrUserAborted.
func NewEscTagForms() TagForms { return tagForms(tui.Form) }

func tagForms(form formFunc) TagForms {
	return TagForms{
		Pick: func(ctx context.Context, last string, next []git.NextVersion) (string, bool, error) {
			var picked string // default: no tag
			if err := form(tui.TagSelect(last, next, &picked)).RunWithContext(ctx); err != nil {
				return "", false, fmt.Errorf("tag form: %w", err)
			}
			if picked == tui.TagOther {
				return "", true, nil
			}

			return picked, false, nil
		},
		Name: func(ctx context.Context, check func(string) error) (string, error) {
			var name string
			if err := form(tui.TagName(&name, check)).RunWithContext(ctx); err != nil {
				return "", fmt.Errorf("tag name form: %w", err)
			}

			return name, nil
		},
	}
}

// NewHuhConfirm returns the production ConfirmFunc: a huh confirm whose default
// selection is Yes (the push is the expected outcome of an opt-in flow).
func NewHuhConfirm() ConfirmFunc { return confirmWith(tui.NewForm) }

// NewEscConfirm is NewHuhConfirm for a push that nothing preceded (git zf
// push): Esc aborts too, with huh.ErrUserAborted.
func NewEscConfirm() ConfirmFunc { return confirmWith(tui.Form) }

func confirmWith(form formFunc) ConfirmFunc {
	return func(ctx context.Context, summary string) (bool, error) {
		confirmed := true // default Yes
		if err := form(tui.PushConfirm(summary, &confirmed)).RunWithContext(ctx); err != nil {
			return false, fmt.Errorf("push confirm form: %w", err)
		}

		return confirmed, nil
	}
}
