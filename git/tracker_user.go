package git

import (
	"context"
	"fmt"
)

// trackerUserKey is the config key holding the name the tracker's assignees
// give the user. It lives in the clone's own config, as the issue of a plain
// branch does: every call passes --local.
const trackerUserKey = "zf.tracker-user"

// TrackerUser returns the name the tracker gives the user, as the last sync
// of the issue mirror stored it; "" when none is stored.
func (c *Client) TrackerUser(ctx context.Context) (string, error) {
	out, err := c.output(ctx, "config", "--local", "--get", trackerUserKey)
	if err != nil {
		if exitCode(err) == 1 {
			return "", nil
		}

		return "", fmt.Errorf("read the tracker's user: %w", err)
	}

	return out, nil
}

// SetTrackerUser stores name as the tracker's name of the user, in place of
// any value already there.
func (c *Client) SetTrackerUser(ctx context.Context, name string) error {
	if _, err := c.output(ctx, "config", "--local", "--replace-all", trackerUserKey, name); err != nil {
		return fmt.Errorf("store the tracker's user: %w", err)
	}

	return nil
}
