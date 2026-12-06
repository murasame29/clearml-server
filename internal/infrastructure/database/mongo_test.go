package database

import "testing"

func TestName(t *testing.T) {
	tests := []struct {
		uri, fallback, want string
	}{
		{"mongodb://host:27017/backend", "x", "backend"},
		{"mongodb://host:27017/custom?x=1", "backend", "custom"},
		{"mongodb://user:pw@host:27017/auth?authSource=admin", "x", "auth"},
		{"mongodb://host:27017", "backend", "backend"},
		{"mongodb://host:27017/", "backend", "backend"},
		{"://bad", "fallback", "fallback"},
	}
	for _, tt := range tests {
		if got := Name(tt.uri, tt.fallback); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.uri, got, tt.want)
		}
	}
}
