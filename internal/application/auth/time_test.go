package auth

import (
	"testing"
	"time"
)

func TestTimeStringMatchesPythonNaiveIsoformat(t *testing.T) {
	whole := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	frac := time.Date(2024, 1, 2, 3, 4, 5, 197000000, time.UTC)
	if got := timeString(&whole); got != "2024-01-02T03:04:05" {
		t.Errorf("whole = %v", got)
	}
	if got := timeString(&frac); got != "2024-01-02T03:04:05.197000" {
		t.Errorf("frac = %v", got)
	}
	if timeString(nil) != nil {
		t.Error("nil must stay nil")
	}
}
