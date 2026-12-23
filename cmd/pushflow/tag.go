package pushflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/piprim/git-zf/git"
	"github.com/piprim/git-zf/tui"
)

// Tagger is the slice of *git.Client the tag question needs.
type Tagger interface {
	// DefaultBaseBranch is the one branch whose push offers a tag.
	DefaultBaseBranch() (string, error)
	// VersionTags reads the version tags of branch and what may follow.
	VersionTags(ctx context.Context, branch string) (git.VersionTags, error)
	// TagNameCheck returns the check of a typed name.
	TagNameCheck(ctx context.Context) (func(name string) error, error)
	// PushBranchAndTag tags the tip of branch and pushes both, or neither.
	PushBranchAndTag(ctx context.Context, branch, tag string) error
	// PushTagAlone tags the tip of branch and pushes the tag.
	PushTagAlone(ctx context.Context, branch, tag string) error
}

// Compile-time check that the production client satisfies the role.
var _ Tagger = (*git.Client)(nil)

// TagForms are the two forms of the question. Production uses NewHuhTagForms;
// the zero value asks nothing.
type TagForms struct {
	// Pick returns the picked version, "" for no tag, or other for "Other…".
	Pick func(ctx context.Context, last string, next []git.NextVersion) (tag string, other bool, err error)
	// Name returns the typed name; check gives the reason one is refused.
	Name func(ctx context.Context, check func(string) error) (string, error)
}

// TagOffer, set on Opts, offers a version tag when the branch pushed is the
// base branch: the picked tag goes with it, or neither does.
type TagOffer struct {
	Client Tagger
	Forms  TagForms
	Alone  bool // nothing left to push: the tag may still go, alone
}

// NewTagOffer returns the offer asked with forms, nil when they are not set.
func NewTagOffer(c Tagger, forms TagForms, alone bool) *TagOffer {
	if forms.Pick == nil || forms.Name == nil {
		return nil
	}

	return &TagOffer{Client: c, Forms: forms, Alone: alone}
}

// ask returns the tag to give the tip of branch, "" for none. It asks nothing
// when branch is not the base branch, when its history holds no version tag,
// and when its tip has one.
func (o *TagOffer) ask(ctx context.Context, c Pusher, branch, remote string) (string, error) {
	if o == nil {
		return "", nil
	}
	if base, err := o.Client.DefaultBaseBranch(); err != nil || base != branch {
		return "", nil //nolint:nilerr // no base to compare with: the push goes on as it is
	}

	tags, err := o.Client.VersionTags(ctx, branch)
	if err != nil {
		fmt.Fprintf(c.IO().Err, "warning: version tags: %v\n", err)

		return "", nil
	}
	if tags.Last == "" || tags.Tagged {
		return "", nil
	}

	var check func(string) error // read once: it asks the remote
	for {
		tag, other, err := o.Forms.Pick(ctx, tags.Last, tags.Next)
		if err != nil {
			return "", fmt.Errorf("version tag: %w", err)
		}
		if !other {
			return tag, nil
		}

		if check == nil {
			stop := c.IO().Spin("Reading the branches of " + remote)
			check, err = o.Client.TagNameCheck(ctx)
			stop()
			if err != nil {
				return "", fmt.Errorf("version tag: %w", err)
			}
		}
		name, err := o.askName(ctx, check)
		if err != nil {
			return "", fmt.Errorf("version tag: %w", err)
		}
		if name != "" {
			return name, nil
		}
	}
}

// askName asks for a name without its surrounding spaces, "" to go back to
// the list.
func (o *TagOffer) askName(ctx context.Context, check func(string) error) (string, error) {
	name, err := o.Forms.Name(ctx, func(typed string) error {
		name := strings.TrimSpace(typed)
		if name == "" {
			return nil
		}

		return check(name)
	})

	return strings.TrimSpace(name), err
}

// push pushes tag, with branch or alone. Ctrl+C cancels the push and not the
// process: the client then deletes the tag it created.
func (o *TagOffer) push(ctx context.Context, branch, tag string, alone bool) error {
	pushCtx, release := tui.InterruptContext(ctx)
	defer release()

	if alone {
		return o.Client.PushTagAlone(pushCtx, branch, tag) //nolint:wrapcheck // pushAndSay wraps
	}

	return o.Client.PushBranchAndTag(pushCtx, branch, tag) //nolint:wrapcheck // pushAndSay wraps
}
