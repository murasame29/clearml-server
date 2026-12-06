package main

import (
	"reflect"
	"testing"
)

func TestDBName(t *testing.T) {
	tests := map[string]string{
		"mongodb://h:27017/backend-db?x=1": "backend-db",
		"mongodb://h:27017":                "fallback",
		"mongodb://h:27017/":               "fallback",
	}
	for uri, want := range tests {
		if got := dbName(uri, "fallback"); got != want {
			t.Errorf("dbName(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestEnvList(t *testing.T) {
	tests := []struct {
		value string
		want  []string
	}{
		{"[https://a.example.com/, \"/data\"]", []string{"https://a.example.com/", "/data"}},
		{"[]", []string{}},
		{"", []string{}},
	}
	for _, tc := range tests {
		t.Setenv("TEST_LIST", tc.value)
		if got := envList("TEST_LIST"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("envList(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}
