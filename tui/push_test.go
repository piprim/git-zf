package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/git"
)

// drive sends msg to f, then what the commands it returns answer. A command
// that waits (the cursor's blink) is left behind.
func drive(f *huh.Form, msg tea.Msg) {
	_, cmd := f.Update(msg)
	runCmd(f, cmd)
}

func runCmd(f *huh.Form, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	answer := make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()

	select {
	case msg := <-answer:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				runCmd(f, c)
			}

			return
		}
		if msg != nil {
			drive(f, msg)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func press(f *huh.Form, keys ...tea.KeyType) {
	for _, k := range keys {
		drive(f, tea.KeyMsg{Type: k})
	}
}

func typeInto(f *huh.Form, text string) {
	for _, r := range text {
		drive(f, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestTagSelect(t *testing.T) {
	t.Parallel()

	next := []git.NextVersion{
		{Name: "v0.21.5", Level: "patch"}, {Name: "v0.22.0", Level: "minor"}, {Name: "v1.0.0", Level: "major"},
	}
	open := func(next []git.NextVersion) (*huh.Form, *string) {
		picked := new(string)
		f := NewForm(TagSelect("v0.21.4", next, picked))
		f.Init()

		return f, picked
	}

	t.Run("Enter on the default is no tag", func(t *testing.T) {
		t.Parallel()
		f, picked := open(next)
		press(f, tea.KeyEnter)
		if f.State != huh.StateCompleted || *picked != "" {
			t.Errorf("state %v, picked %q; want completed with no tag", f.State, *picked)
		}
	})

	t.Run("down then Enter is the first proposal", func(t *testing.T) {
		t.Parallel()
		f, picked := open(next)
		press(f, tea.KeyDown, tea.KeyEnter)
		if f.State != huh.StateCompleted || *picked != "v0.21.5" {
			t.Errorf("state %v, picked %q; want v0.21.5", f.State, *picked)
		}
	})

	t.Run("the last entry is Other…", func(t *testing.T) {
		t.Parallel()
		f, picked := open(next)
		press(f, tea.KeyDown, tea.KeyDown, tea.KeyDown, tea.KeyDown, tea.KeyEnter)
		if f.State != huh.StateCompleted || *picked != TagOther {
			t.Errorf("state %v, picked %q; want %q", f.State, *picked, TagOther)
		}
	})

	t.Run("the list shows the last version, the names and their levels", func(t *testing.T) {
		t.Parallel()
		f, _ := open(next)
		view := f.View()
		for _, want := range []string{
			"Tag this commit? (last version: v0.21.4)", "No tag",
			"v0.21.5   patch", "v0.22.0   minor", "v1.0.0    major", "Other…    type a name",
		} {
			if !strings.Contains(view, want) {
				t.Errorf("the view lacks %q:\n%s", want, view)
			}
		}
	})

	t.Run("no proposal left", func(t *testing.T) {
		t.Parallel()
		f, picked := open(nil)
		if view := f.View(); !strings.Contains(view, "No tag") || !strings.Contains(view, "Other…") {
			t.Errorf("the view lacks an entry:\n%s", view)
		}
		press(f, tea.KeyDown, tea.KeyEnter)
		if *picked != TagOther {
			t.Errorf("the second entry is %q, want %q", *picked, TagOther)
		}
	})

	t.Run("Esc does nothing, Ctrl+C aborts", func(t *testing.T) {
		t.Parallel()
		f, _ := open(next)
		press(f, tea.KeyEsc)
		if f.State != huh.StateNormal {
			t.Errorf("state after esc = %v, want normal", f.State)
		}
		press(f, tea.KeyCtrlC)
		if f.State != huh.StateAborted {
			t.Errorf("state after ctrl+c = %v, want aborted", f.State)
		}
	})
}

func TestTagName(t *testing.T) {
	t.Parallel()

	open := func() (*huh.Form, *string) {
		name := new(string)
		f := NewForm(TagName(name, func(s string) error {
			if s == "bad" {
				return errors.New("no such name")
			}

			return nil
		}))
		f.Init()

		return f, name
	}

	t.Run("a name is returned", func(t *testing.T) {
		t.Parallel()
		f, name := open()
		if !strings.Contains(f.View(), "Tag name (empty: back to the list)") {
			t.Errorf("the view lacks the title:\n%s", f.View())
		}
		typeInto(f, "beta")
		press(f, tea.KeyEnter)
		if f.State != huh.StateCompleted || *name != "beta" {
			t.Errorf("state %v, name %q; want beta", f.State, *name)
		}
	})

	t.Run("a refused name keeps the field open with the reason", func(t *testing.T) {
		t.Parallel()
		f, _ := open()
		typeInto(f, "bad")
		press(f, tea.KeyEnter)
		if f.State != huh.StateNormal {
			t.Errorf("state = %v, want the form still open", f.State)
		}
		if !strings.Contains(f.View(), "no such name") {
			t.Errorf("the view lacks the reason:\n%s", f.View())
		}
	})

	t.Run("Esc does nothing, Ctrl+C aborts", func(t *testing.T) {
		t.Parallel()
		f, _ := open()
		press(f, tea.KeyEsc)
		if f.State != huh.StateNormal {
			t.Errorf("state after esc = %v, want normal", f.State)
		}
		press(f, tea.KeyCtrlC)
		if f.State != huh.StateAborted {
			t.Errorf("state after ctrl+c = %v, want aborted", f.State)
		}
	})
}
