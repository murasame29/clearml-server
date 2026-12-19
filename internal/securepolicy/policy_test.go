package securepolicy

import (
	"strings"
	"testing"
)

func TestCheckSecret(t *testing.T) {
	cases := map[string]struct {
		in      string
		wantErr bool
	}{
		"empty":   {"", true},
		"short":   {"short", true},
		"known":   {"Rq8FW84sSqVgq7WvBB_4EzNl9y8z8IGiDXX3C345_a5AZfcwZcwCIA", true},
		"strong":  {strings.Repeat("x", MinSecretLen), false},
		"too-low": {strings.Repeat("x", MinSecretLen-1), true},
	}
	for name, c := range cases {
		if err := CheckSecret("s", c.in); (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", name, err, c.wantErr)
		}
	}
}

func TestCheckKeyRejectsKnown(t *testing.T) {
	if CheckKey("k", "EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP") == nil {
		t.Error("known key accepted")
	}
	if CheckKey("k", "fresh-key") != nil {
		t.Error("fresh key rejected")
	}
}
