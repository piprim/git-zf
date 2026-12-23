package git

import "testing"

func TestTrackerUser(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, c *Client) string {
		t.Helper()
		name, err := c.TrackerUser(t.Context())
		if err != nil {
			t.Fatalf("TrackerUser: %v", err)
		}

		return name
	}

	t.Run("not set", func(t *testing.T) {
		t.Parallel()
		c, _ := newTestClient(t)

		if name := read(t, c); name != "" {
			t.Fatalf("TrackerUser = %q, want empty", name)
		}
	})

	t.Run("set, read back, replaced", func(t *testing.T) {
		t.Parallel()
		c, _ := newTestClient(t)

		if err := c.SetTrackerUser(t.Context(), "alice"); err != nil {
			t.Fatalf("SetTrackerUser: %v", err)
		}
		if name := read(t, c); name != "alice" {
			t.Fatalf("TrackerUser = %q, want alice", name)
		}
		if err := c.SetTrackerUser(t.Context(), "Alice Martin"); err != nil {
			t.Fatalf("SetTrackerUser again: %v", err)
		}
		if name := read(t, c); name != "Alice Martin" {
			t.Fatalf("TrackerUser = %q, want Alice Martin", name)
		}
	})

}
