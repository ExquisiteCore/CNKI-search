package render

import "testing"

func TestTruncateUsesDisplayWidthForRunes(t *testing.T) {
	t.Parallel()
	if got := truncate("éx中", 3); got != "éx…" {
		t.Fatalf("truncate = %q, want %q", got, "éx…")
	}
	if got := displayWidth("é中"); got != 3 {
		t.Fatalf("displayWidth = %d, want 3", got)
	}
}
