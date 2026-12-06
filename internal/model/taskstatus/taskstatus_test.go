package taskstatus

import "testing"

func TestCanChange(t *testing.T) {
	tests := []struct {
		current, next string
		want          bool
	}{
		{Created, Queued, true},
		{Created, Completed, false},
		{Stopped, Publishing, true},
		{Published, Created, false},
		{Completed, InProgress, true},
		{"unknown", Created, false},
	}
	for _, tt := range tests {
		if got := CanChange(tt.current, tt.next); got != tt.want {
			t.Errorf("CanChange(%s, %s) = %v, want %v", tt.current, tt.next, got, tt.want)
		}
	}
}

func TestNextIsACopy(t *testing.T) {
	next, ok := Next(Created)
	if !ok || len(next) != 2 {
		t.Fatalf("Next(created) = %v, %v", next, ok)
	}
	next[0] = "changed"
	if again, _ := Next(Created); again[0] != Queued {
		t.Fatal("Next must not expose the table")
	}
	if _, ok := Next("unknown"); ok {
		t.Fatal("unknown status must not be known")
	}
	if !Known(Published) || Known("unknown") {
		t.Fatal("Known mismatch")
	}
}
