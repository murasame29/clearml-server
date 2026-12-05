package report

import (
	"errors"
	"reflect"
	"testing"

	org "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
)

func TestValidateProjectName(t *testing.T) {
	tests := []struct {
		in, name, location string
		wantErr            bool
	}{
		{"a/b/c", "a/b/c", "a/b", false},
		{"/a//b/", "a/b", "a", false},
		{" a / b ", "a/b", "a", false},
		{"single", "single", "", false},
		{"///", "", "", true},
		{"", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			name, loc, err := validateProjectName(tt.in, true)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				var apiErr *org.APIError
				if !errors.As(err, &apiErr) || apiErr.Code != 400 || apiErr.Subcode != 407 {
					t.Fatalf("want invalid project name error, got %v", err)
				}
				return
			}
			if name != tt.name || loc != tt.location {
				t.Fatalf("got %q,%q want %q,%q", name, loc, tt.name, tt.location)
			}
		})
	}
	name, loc, err := validateProjectName("", false)
	if err != nil || name != "" || loc != "" {
		t.Fatalf("empty allowed: %q %q %v", name, loc, err)
	}
}

func TestProjectDepthAndBasename(t *testing.T) {
	if got := projectDepth("/a//b/c/"); got != 3 {
		t.Fatalf("depth = %d", got)
	}
	if base, err := basenameOf("a/.reports"); err != nil || base != ".reports" {
		t.Fatalf("basename = %q, %v", base, err)
	}
	_, err := basenameOf("a/ab")
	var apiErr *org.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 400 || apiErr.Subcode != 12 {
		t.Fatalf("want validation error for short name, got %v", err)
	}
}

func TestHelpers(t *testing.T) {
	if got := toArray([]string{"a", "b"}); !reflect.DeepEqual([]any(got), []any{"a", "b"}) {
		t.Fatalf("toArray = %#v", got)
	}
	for _, v := range []any{nil, false, "", []any{}, 0.0} {
		if truthy(v) {
			t.Fatalf("%#v must be falsy", v)
		}
	}
	if !truthy("x") || !truthy(true) || !truthy(map[string]any{}) {
		t.Fatal("expected truthy values")
	}
}
