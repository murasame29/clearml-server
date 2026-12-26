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

func TestCheckInternalSecret(t *testing.T) {
	if err := checkInternalSecret(true, ""); err == nil {
		t.Error("auth on with no secret must fail")
	}
	if err := checkInternalSecret(true, "short"); err == nil {
		t.Error("short secret must fail")
	}
	if err := checkInternalSecret(true, "0123456789abcdef0123456789abcdef0123"); err != nil {
		t.Errorf("valid secret: %v", err)
	}
	if err := checkInternalSecret(false, ""); err != nil {
		t.Errorf("auth off needs no secret: %v", err)
	}
}
