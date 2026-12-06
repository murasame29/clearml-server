package taskedit

import (
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

func TestStampUpdateFillsNowAndElapsed(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 15, 0, time.UTC)
	got := stampUpdate(domain.Update{
		Set:          map[string]any{"a": 1, "item": domain.NowStamp{}},
		Now:          []string{"last_change"},
		ElapsedSince: map[string]time.Time{"active_duration": at.Add(-10 * time.Second)},
	}, at)
	if got.Set["last_change"] != at || got.Set["item"] != at || got.Set["active_duration"] != int64(10) || got.Set["a"] != 1 {
		t.Fatalf("set = %v", got.Set)
	}
}
