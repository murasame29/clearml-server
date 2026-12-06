package main

import (
	"testing"
	"time"
)

func TestPercentileNearestRank(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	for p, want := range map[float64]time.Duration{0.50: 50 * time.Millisecond, 0.95: 95 * time.Millisecond, 0.99: 99 * time.Millisecond} {
		if got := percentile(d, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
}

func TestSummarizeCountsErrors(t *testing.T) {
	s := []sample{{d: time.Millisecond, bytes: 10}, {err: errTest}, {d: 3 * time.Millisecond, bytes: 30}}
	res := summarize("x", 2, s, time.Second)
	if res.Requests != 3 || res.Errors != 1 || res.AvgBytes != 20 || res.FirstError == "" {
		t.Fatalf("unexpected result %+v", res)
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "boom" }
