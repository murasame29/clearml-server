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
	want := map[string]any{"id": "<ID#1>", "uuid": "<ID#2>", "created": "<TIME sep=\"T\" frac=ms zone=Z>", "last_update": "<TIME>", "access_token": "<TOKEN>", "name": "keep"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
	if got["list"].([]any)[0].(map[string]any)["id"] != "<ID#1>" {
		t.Error("repeated id must map to the same placeholder")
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

func TestRunnerContainsChecksIgnoredLists(t *testing.T) {
	with := server(`{"data":{"fw":["a","mine"]}}`, 200)
	without := server(`{"data":{"fw":["b"]}}`, 200)
	defer with.Close()
	defer without.Close()
	c := Case{Name: "c", Path: "/p", Body: map[string]any{}, IgnorePaths: []string{"data.fw"}, Contains: map[string]any{"data.fw": "mine"}}

	if ms, err := NewRunner(Target{"py", with.URL}, Target{"go", with.URL}).Run(context.Background(), c); err != nil || len(ms) != 0 {
		t.Fatalf("both contain: err=%v mismatches=%v", err, ms)
	}
	if ms, err := NewRunner(Target{"py", with.URL}, Target{"go", without.URL}).Run(context.Background(), c); err != nil || len(ms) != 1 {
		t.Fatalf("candidate missing: err=%v mismatches=%v", err, ms)
	}
	if _, err := NewRunner(Target{"py", without.URL}, Target{"go", with.URL}).Run(context.Background(), c); err == nil {
		t.Fatal("reference missing the value must fail the run")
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

const (
	idA = "0123456789abcdef0123456789abcdef"
	idB = "fedcba9876543210fedcba9876543210"
	idC = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func TestCompareDetectsWrongEntityID(t *testing.T) {
	ref := &Response{Status: 200, Body: map[string]any{"a": idA, "b": idB, "c": idA}}
	same := &Response{Status: 200, Body: map[string]any{"a": idC, "b": idA, "c": idC}}
	other := &Response{Status: 200, Body: map[string]any{"a": idC, "b": idA, "c": idB}}
	c := Case{Name: "c"}
	if ms := Compare(c, ref, same); len(ms) != 0 {
		t.Fatalf("consistent id mapping must match: %v", ms)
	}
	if ms := Compare(c, ref, other); len(ms) == 0 {
		t.Fatal("a different entity's id must be a mismatch")
	}
}

func TestRunnerKeepsIDMappingAcrossSteps(t *testing.T) {
	mk := func(first, second string) *httptest.Server {
		n := 0
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			ids := []string{first, second}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"id":"` + ids[n%2] + `"}}`))
			n++
		}))
	}
	ref, good, bad := mk(idA, idA), mk(idB, idB), mk(idB, idC)
	defer ref.Close()
	defer good.Close()
	defer bad.Close()
	c := Case{Name: "first", Path: "/p", Body: map[string]any{}, After: []Case{{Name: "second", Path: "/p", Body: map[string]any{}}}}
	if ms, err := NewRunner(Target{"py", ref.URL}, Target{"go", good.URL}).Run(context.Background(), c); err != nil || len(ms) != 0 {
		t.Fatalf("err=%v ms=%v", err, ms)
	}
	ref2 := mk(idA, idA)
	defer ref2.Close()
	if ms, err := NewRunner(Target{"py", ref2.URL}, Target{"go", bad.URL}).Run(context.Background(), c); err != nil || len(ms) == 0 {
		t.Fatalf("a second step returning another entity must differ: err=%v ms=%v", err, ms)
	}
}

func TestRunnerRequiresReferenceStatus(t *testing.T) {
	both := server(`{"meta":{"result_code":400},"data":{}}`, 400)
	defer both.Close()
	r := NewRunner(Target{"py", both.URL}, Target{"go", both.URL})
	c := Case{Name: "c", Path: "/p", Body: map[string]any{}}
	if _, err := r.Run(context.Background(), c); err != nil {
		t.Fatalf("no expectation must keep matching errors: %v", err)
	}
	c.ExpectStatus = 200
	if _, err := r.Run(context.Background(), c); err == nil {
		t.Fatal("reference 400 must fail a case expecting 200")
	}
	c.ExpectStatus = 400
	if _, err := r.Run(context.Background(), c); err != nil {
		t.Fatalf("declared 400 must pass: %v", err)
	}
	mismatch := server(`{"meta":{"result_code":500},"data":{}}`, 200)
	defer mismatch.Close()
	c.ExpectStatus = 200
	if _, err := NewRunner(Target{"py", mismatch.URL}, Target{"go", mismatch.URL}).Run(context.Background(), c); err == nil {
		t.Fatal("result_code disagreeing with status must fail")
	}
}

func TestRunnerFailsOnUnresolvedVariable(t *testing.T) {
	s := server(`{}`, 200)
	defer s.Close()
	r := NewRunner(Target{"py", s.URL}, Target{"go", s.URL})
	c := Case{Name: "c", Path: "/p", Body: map[string]any{"task": "{{tid}}"}}
	if _, err := r.Run(context.Background(), c); err == nil || !strings.Contains(err.Error(), "tid") {
		t.Fatalf("want unresolved variable error, got %v", err)
	}
	r.SetVar("py", "tid", "x")
	r.SetVar("go", "tid", "x")
	if _, err := r.Run(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func TestScenarioCasesExpectSuccess(t *testing.T) {
	var walk func(cs []Case)
	walk = func(cs []Case) {
		for _, c := range cs {
			if c.ExpectStatus == 0 {
				t.Errorf("scenario step %q has no expected status", c.Name)
			}
			walk(c.After)
		}
	}
	walk(ScenarioCases())
}

func TestCompareDetectsTimeLayoutDifference(t *testing.T) {
	mk := func(v string) *Response { return &Response{Status: 200, Body: map[string]any{"created": v}} }
	c := Case{Name: "c"}
	if ms := Compare(c, mk("2024-01-02T03:04:05.123000+00:00"), mk("2024-01-02T03:04:09+00:00")); len(ms) != 0 {
		t.Fatalf("omitted zero fraction must match: %v", ms)
	}
	for _, other := range []string{"2024-01-02T03:04:05.123Z", "2024-01-02T03:04:05.123000", "2024-01-02T03:04:05.123000Z"} {
		if ms := Compare(c, mk("2024-01-02T03:04:05.123000+00:00"), mk(other)); len(ms) == 0 {
			t.Errorf("layout %q must differ from +00:00", other)
		}
	}
}

func TestDiffURLRows(t *testing.T) {
	a := URLRow{URL: "{files}/a", Type: "file", StorageType: "fileserver"}
	b := URLRow{URL: "{files}/b", Type: "folder", StorageType: "fileserver"}
	if d := DiffURLRows([]URLRow{a, b}, []URLRow{b, a}); len(d) != 0 {
		t.Fatalf("same rows differ: %v", d)
	}
	if d := DiffURLRows([]URLRow{a}, []URLRow{a, a}); len(d) == 0 {
		t.Fatal("duplicate row not reported")
	}
	if d := DiffURLRows([]URLRow{a}, nil); len(d) != 2 {
		t.Fatalf("missing row: %v", d)
	}
	c := b
	c.Type = "file"
	if d := DiffURLRows([]URLRow{b}, []URLRow{c}); len(d) != 2 {
		t.Fatalf("type difference: %v", d)
	}
}
