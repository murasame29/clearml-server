package identity_test

import (
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/identity"
)

func TestRevocationTimeCoversTokensOfTheSameSecond(t *testing.T) {
	sec := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		now  time.Time
		want time.Time
	}{
		{sec, sec},
		{sec.Add(time.Nanosecond), sec.Add(time.Second)},
		{sec.Add(999 * time.Millisecond), sec.Add(time.Second)},
	} {
		got := identity.RevocationTime(tc.now)
		if !got.Equal(tc.want) {
			t.Errorf("RevocationTime(%s) = %s, want %s", tc.now, got, tc.want)
		}
		// A token issued in the same second (iat = floor(now)) must be rejected unless now is on the second.
		if iat := tc.now.Unix(); tc.now.Equal(sec) != (iat >= got.Unix()) {
			t.Errorf("iat %d vs NotBefore %d at %s", iat, got.Unix(), tc.now)
		}
	}
}
