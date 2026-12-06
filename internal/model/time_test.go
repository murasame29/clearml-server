package model

import (
	"testing"
	"time"
)

func TestFormatTimeMatchesPythonIsoformat(t *testing.T) {
	cases := map[time.Time]string{
		time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC):         "2020-01-02T03:04:05+00:00",
		time.Date(2020, 1, 2, 3, 4, 5, 1000, time.UTC):      "2020-01-02T03:04:05.000001+00:00",
		time.Date(2020, 1, 2, 3, 4, 5, 123000000, time.UTC): "2020-01-02T03:04:05.123000+00:00",
	}
	for in, want := range cases {
		if got := FormatTime(in); got != want {
			t.Errorf("FormatTime(%v) = %q, want %q", in, got, want)
		}
	}
}
