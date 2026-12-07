package database

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestMongoAWSProviderOverrideNeedsNoUsername(t *testing.T) {
	for uri, want := range map[string]bool{
		"mongodb://host/?authMechanism=MONGODB-AWS&authSource=%24external":             true,
		"mongodb://AKIA:secret@host/?authMechanism=MONGODB-AWS&authSource=%24external": false,
	} {
		if got := needsAWSProvider(options.Client().ApplyURI(uri)); got != want {
			t.Errorf("%s: got %v, want %v", uri, got, want)
		}
	}
}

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
