package tui

import (
	"fmt"
	"unicode/utf8"

	"github.com/charmbracelet/huh"

	"github.com/piprim/git-zf/git"
)

// TagOther is the value of the entry "Other…" of TagSelect: no tag can have
// that name.
const TagOther = "-"

// TagSelect asks for the version tag of the commit about to be pushed: none
// (the default, ""), one of next, or TagOther for a name to type.
func TagSelect(last string, next []git.NextVersion, picked *string) *huh.Group {
	const other = "Other…"

	width := utf8.RuneCountInString(other)
	for _, v := range next {
		width = max(width, len(v.Name))
	}

	options := []huh.Option[string]{huh.NewOption("No tag", "")}
	for _, v := range next {
		options = append(options, huh.NewOption(fmt.Sprintf("%-*s   %s", width, v.Name, v.Level), v.Name))
	}
	options = append(options, huh.NewOption(fmt.Sprintf("%-*s   type a name", width, other), TagOther))

	return huh.NewGroup(
		huh.NewSelect[string]().
			Title(fmt.Sprintf("Tag this commit? (last version: %s)", last)).
			Options(options...).
			Value(picked),
	)
}

// TagName asks for the name of a tag. The field stays open with the reason
// while check refuses the name.
func TagName(name *string, check func(string) error) *huh.Group {
	return huh.NewGroup(
		huh.NewInput().
			Title("Tag name (empty: back to the list)").
			Validate(check).
			Value(name),
	)
}

// PushConfirm asks whether to push a branch to the remote. summary is the
// preview line (e.g. `Push "feat-x" to origin?`). The caller seeds *confirmed
// to set the default selection.
func PushConfirm(summary string, confirmed *bool) *huh.Group {
	return huh.NewGroup(
		huh.NewConfirm().
			Title(summary).
			Affirmative("Push").
			Negative("Skip").
			Value(confirmed),
	)
}
