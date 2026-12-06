package main

import (
	"reflect"
	"testing"
)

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
