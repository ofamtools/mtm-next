package values

import (
	"fmt"
	"testing"
	"time"
)

func TestToastQueueBoundsAndDropsOldest(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	q := NewBoundedToastQueue(DefaultMaxToasts)
	for i := 1; i <= 8; i++ {
		q = q.PushAt(Toast{Message: fmt.Sprintf("toast-%d", i), Tone: "info"}, now)
	}
	if q.Len() != DefaultMaxToasts {
		t.Fatalf("Len() = %d, want %d", q.Len(), DefaultMaxToasts)
	}
	got := q.Active()
	for i, want := range []string{"toast-4", "toast-5", "toast-6", "toast-7", "toast-8"} {
		if got[i].Message != want {
			t.Errorf("toast[%d] = %q, want %q", i, got[i].Message, want)
		}
	}

	// Clear empties the queue while preserving the cap for future pushes.
	cleared := q.Clear()
	if !cleared.Empty() {
		t.Fatalf("Clear() left %d toasts", cleared.Len())
	}
	for i := 1; i <= 7; i++ {
		cleared = cleared.PushAt(Toast{Message: fmt.Sprintf("after-%d", i), Tone: "info"}, now)
	}
	if cleared.Len() != DefaultMaxToasts {
		t.Fatalf("after Clear() + 7 pushes, Len() = %d, want %d", cleared.Len(), DefaultMaxToasts)
	}
}

func TestToastQueueTTLPrune(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	q := NewBoundedToastQueue(DefaultMaxToasts)
	q = q.PushAt(Toast{Message: "saved", Tone: "success"}, t0)
	q = q.PushAt(Toast{Message: "note", Tone: "info"}, t0)
	q = q.PushAt(Toast{Message: "careful", Tone: "warning"}, t0)
	q = q.PushAt(Toast{Message: "failed", Tone: "error"}, t0)

	// At +4s all 4 remain active.
	if got := q.Prune(t0.Add(4 * time.Second)).Len(); got != 4 {
		t.Fatalf("at +4s Len() = %d, want 4", got)
	}
	// At +5s info/success expire, warning/error remain.
	mid := q.Prune(t0.Add(5 * time.Second))
	if mid.Len() != 2 {
		t.Fatalf("at +5s Len() = %d, want 2 (%+v)", mid.Len(), mid.Active())
	}
	if mid.Active()[0].Message != "careful" || mid.Active()[1].Message != "failed" {
		t.Fatalf("at +5s active = %+v, want warning + error", mid.Active())
	}
	// At +8s warning/error expire as well.
	if end := mid.Prune(t0.Add(8 * time.Second)); !end.Empty() {
		t.Fatalf("at +8s active = %+v, want empty", end.Active())
	}
}

func TestScreenNotifyBoundedAndPruned(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	screen := NewScreen(NewPage(PageSpec{ID: "home"}), "", Size{Width: 80, Height: 24})
	for i := 1; i <= 7; i++ {
		screen = screen.NotifyAt(Toast{Message: fmt.Sprintf("m%d", i), Tone: "info"}, t0)
	}
	if got := len(screen.Notifications()); got != DefaultMaxToasts {
		t.Fatalf("screen notifications = %d, want %d", got, DefaultMaxToasts)
	}
	if screen.Notifications()[0].Message != "m3" {
		t.Fatalf("oldest kept toast = %q, want m3", screen.Notifications()[0].Message)
	}
	pruned := screen.PruneToasts(t0.Add(6 * time.Second))
	if len(pruned.Notifications()) != 0 {
		t.Fatalf("PruneToasts left %+v", pruned.Notifications())
	}
}

func TestToastQueueDedupesConsecutiveIdenticalAndDismissesMessage(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	q := NewBoundedToastQueue(DefaultMaxToasts)
	q = q.PushAt(Toast{Message: "Invalid args", Tone: "error"}, t0)
	// Pushing the exact same (Message, Tone) again updates expiry in place without stacking.
	q = q.PushAt(Toast{Message: "Invalid args", Tone: "error"}, t0.Add(4*time.Second))
	if q.Len() != 1 {
		t.Fatalf("duplicate consecutive toast stacked: len=%d (%+v)", q.Len(), q.Active())
	}
	// Still alive at t0+9s because expiry was refreshed to t0+12s (4s + 8s TTL).
	if q.Prune(t0.Add(9*time.Second)).Len() != 1 {
		t.Fatal("refreshed duplicate toast expired at original deadline")
	}
	// Expires at t0+12s.
	if !q.Prune(t0.Add(12 * time.Second)).Empty() {
		t.Fatal("refreshed duplicate toast did not expire at updated deadline")
	}

	// Same message with a different tone does NOT collapse.
	diffTone := q.PushAt(Toast{Message: "Invalid args", Tone: "info"}, t0.Add(5*time.Second))
	if diffTone.Len() != 2 {
		t.Fatalf("different tone collapsed unexpectedly: %+v", diffTone.Active())
	}

	// Non-consecutive identical messages are kept separately.
	nonConsec := q.PushAt(Toast{Message: "Other", Tone: "info"}, t0.Add(5*time.Second)).
		PushAt(Toast{Message: "Invalid args", Tone: "error"}, t0.Add(6*time.Second))
	if nonConsec.Len() != 3 {
		t.Fatalf("non-consecutive identical toast collapsed: %+v", nonConsec.Active())
	}

	// DismissMessage removes matching toasts while keeping others intact.
	screen := NewScreen(NewPage(PageSpec{ID: "home"}), "", Size{Width: 80, Height: 24})
	screen = screen.NotifyAt(Toast{Message: "Other notice", Tone: "info"}, t0).
		NotifyAt(Toast{Message: `Archived "Alpha" · u to undo`, Tone: "info"}, t0)
	replaced := screen.DismissToastMessage(`Archived "Alpha" · u to undo`).
		NotifyAt(Toast{Message: `Restored "Alpha"`, Tone: "success"}, t0.Add(time.Second))
	got := replaced.Notifications()
	if len(got) != 2 || got[0].Message != "Other notice" || got[1].Message != `Restored "Alpha"` {
		t.Fatalf("DismissToastMessage + NotifyAt = %+v", got)
	}
}
