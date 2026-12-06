package clock

import (
	"testing"
	"time"
)

func TestNowFuncTruncatesInjectedTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("x", 9*3600))
	got := NowFunc(func() time.Time { return at }).Now()
	want := time.Date(2026, 1, 1, 18, 4, 5, 123000000, time.UTC)
	if !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("Now() = %v, want %v", got, want)
	}
}

func TestNowMicroKeepsMicroseconds(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	got := NowFunc(func() time.Time { return at }).NowMicro()
	if want := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC); !got.Equal(want) {
		t.Fatalf("NowMicro() = %v, want %v", got, want)
	}
}

func TestNilNowFuncUsesWallClock(t *testing.T) {
	var f NowFunc
	if before := time.Now().Add(-time.Second); f.Now().Before(before) {
		t.Fatal("wall clock not used")
	}
}
