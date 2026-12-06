package config

import (
	"os"
	"testing"
)

func unsetAfter(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	os.Unsetenv(key)
}

func TestFlattenHOCONEnvEncodesObjectLists(t *testing.T) {
	const usersKey = "CLEARML__apiserver__auth__fixed_users__users"
	const tagsKey = "CLEARML__apiserver__tags"
	unsetAfter(t, usersKey)
	unsetAfter(t, tagsKey)

	flattenHOCONEnv(map[string]any{"apiserver": map[string]any{
		"auth": map[string]any{"fixed_users": map[string]any{"users": []any{
			map[string]any{"username": "a", "password": "p", "name": "A"},
		}}},
		"tags": []any{"x", "y"},
	}}, nil)

	if got, want := os.Getenv(usersKey), `[{"name":"A","password":"p","username":"a"}]`; got != want {
		t.Fatalf("users = %q, want %q", got, want)
	}
	if got := os.Getenv(tagsKey); got != "x,y" {
		t.Fatalf("tags = %q, want x,y", got)
	}
}
