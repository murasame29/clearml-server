package compat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	in := map[string]any{
		"id":           "0123456789abcdef0123456789abcdef",
		"uuid":         "123e4567-e89b-12d3-a456-426614174000",
		"created":      "2024-01-02T03:04:05.123Z",
		"last_update":  float64(1700000000000),
		"access_token": "abc",
		"name":         "keep",
		"list":         []any{map[string]any{"id": "0123456789abcdef0123456789abcdef"}},
	}
	got := Normalize(in).(map[string]any)
	want := map[string]any{"id": "<ID>", "uuid": "<ID>", "created": "<TIME>", "last_update": "<TIME>", "access_token": "<TOKEN>", "name": "keep"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
	if got["list"].([]any)[0].(map[string]any)["id"] != "<ID>" {
		t.Error("nested id not normalized")
	}
}

func TestParseBodyJSONLines(t *testing.T) {
	v, ok := ParseBody([]byte("{\"a\":1}\n{\"a\":2}\n")).([]any)
	if !ok || len(v) != 2 {
		t.Fatalf("got %#v", v)
	}
	if s, ok := ParseBody([]byte("plain")).(string); !ok || s != "plain" {
		t.Fatalf("text fallback failed: %#v", s)
	}
}

func server(body string, status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestRunnerEqualAndMismatch(t *testing.T) {
	ref := server(`{"meta":{"id":"0123456789abcdef0123456789abcdef"},"data":{"x":1}}`, 200)
	same := server(`{"meta":{"id":"fedcba9876543210fedcba9876543210"},"data":{"x":1}}`, 200)
	diff := server(`{"meta":{"id":"fedcba9876543210fedcba9876543210"},"data":{"x":2,"y":true}}`, 404)
	defer ref.Close()
	defer same.Close()
	defer diff.Close()
	c := Case{Name: "c", Path: "/p", Body: map[string]any{}}

	ms, err := NewRunner(Target{"py", ref.URL}, Target{"go", same.URL}).Run(context.Background(), c)
	if err != nil || len(ms) != 0 {
		t.Fatalf("err=%v mismatches=%v", err, ms)
	}
	ms, err = NewRunner(Target{"py", ref.URL}, Target{"go", diff.URL}).Run(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	rep := Report(ms)
	for _, s := range []string{"status", "body.data.x", "body.data.y"} {
		if !strings.Contains(rep, s) {
			t.Errorf("report missing %q:\n%s", s, rep)
		}
	}
	c.IgnorePaths = []string{"data.x", "data.y"}
	ms, _ = NewRunner(Target{"py", ref.URL}, Target{"go", diff.URL}).Run(context.Background(), c)
	if len(ms) != 1 || ms[0].Path != "status" {
		t.Fatalf("ignore paths not honored: %v", ms)
	}
}

func TestSeedCasesUniqueNames(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range SeedCases() {
		if seen[c.Name] {
			t.Errorf("duplicate case %q", c.Name)
		}
		seen[c.Name] = true
	}
}
