package migration

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type memState struct {
	empty    bool
	versions []Version
}

func (s *memState) IsEmpty(context.Context) (bool, error) { return s.empty, nil }
func (s *memState) LastVersion(context.Context) (Version, error) {
	var last Version
	for _, v := range s.versions {
		if v.Compare(last) > 0 {
			last = v
		}
	}
	return last, nil
}
func (s *memState) Record(_ context.Context, v Version, _ time.Time) error {
	s.versions = append(s.versions, v)
	return nil
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func recorder(calls *[]string, versions ...string) []Migration {
	var res []Migration
	for _, v := range versions {
		res = append(res, Migration{
			Version: v,
			Auth:    func(context.Context, Database) error { *calls = append(*calls, v+"/auth"); return nil },
			Backend: func(context.Context, Database, Database) error { *calls = append(*calls, v+"/backend"); return nil },
		})
	}
	return res
}

func TestVersionOrdering(t *testing.T) {
	var vs []Version
	for _, s := range []string{"1.10.0", "1.9.0", "0.16.2", "0.16.10", "1.0.2"} {
		v, err := ParseVersion(s)
		if err != nil {
			t.Fatal(err)
		}
		vs = append(vs, v)
	}
	slices.SortFunc(vs, Version.Compare)
	var got []string
	for _, v := range vs {
		got = append(got, v.String())
	}
	want := []string{"0.16.2", "0.16.10", "1.0.2", "1.9.0", "1.10.0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := ParseVersion("1.x"); err == nil {
		t.Fatal("invalid version must fail")
	}
}

func TestRunnerAppliesInVersionOrderAndIsIdempotent(t *testing.T) {
	var calls []string
	state := &memState{versions: []Version{{0, 15, 0}}}
	r := &Runner{State: state, Logger: testLogger(), Migrations: recorder(&calls, "1.9.0", "0.16.10", "0.15.0", "0.16.2", "1.0.0")}

	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"0.16.2/auth", "0.16.2/backend", "0.16.10/auth", "0.16.10/backend", "1.0.0/auth", "1.0.0/backend", "1.9.0/auth", "1.9.0/backend"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	if len(state.versions) != 5 {
		t.Fatalf("want 5 recorded versions, got %v", state.versions)
	}

	calls = nil
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 || len(state.versions) != 5 {
		t.Fatalf("second run must be a no-op, got calls=%v versions=%v", calls, state.versions)
	}
}

func TestRunnerEmptyDatabaseRecordsWithoutRunning(t *testing.T) {
	var calls []string
	state := &memState{empty: true}
	r := &Runner{State: state, Logger: testLogger(), Migrations: recorder(&calls, "0.12.1", "1.0.0")}
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("migrations must be skipped on empty databases, got %v", calls)
	}
	if len(state.versions) != 2 {
		t.Fatalf("versions must still be recorded, got %v", state.versions)
	}
}

func TestRunnerStopsOnFailureWithoutRecording(t *testing.T) {
	var calls []string
	migrations := recorder(&calls, "1.0.0", "1.1.0", "1.2.0")
	migrations[1].Backend = func(context.Context, Database, Database) error { return errors.New("boom") }
	state := &memState{}
	r := &Runner{State: state, Logger: testLogger(), Migrations: migrations}

	if err := r.Run(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if len(state.versions) != 1 || state.versions[0] != (Version{1, 0, 0}) {
		t.Fatalf("only the successful migration must be recorded, got %v", state.versions)
	}
	if slices.Contains(calls, "1.2.0/backend") {
		t.Fatal("later migrations must not run after a failure")
	}

	// A retry resumes from the failed version.
	migrations[1].Backend = func(context.Context, Database, Database) error {
		calls = append(calls, "1.1.0/backend-retry")
		return nil
	}
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(state.versions) != 3 {
		t.Fatalf("want 3 versions after retry, got %v", state.versions)
	}
}

func TestMigrationsListIsCompleteAndParsable(t *testing.T) {
	want := []string{"0.12.1", "0.13.0", "0.14.0", "0.15.0", "0.16.0", "0.16.1", "0.16.2", "0.17.0", "1.0.0", "1.0.2", "1.3.0", "1.6.0", "1.7.0", "1.9.0"}
	var got []string
	for _, m := range Migrations(StepOptions{}) {
		if _, err := ParseVersion(m.Version); err != nil {
			t.Fatal(err)
		}
		got = append(got, m.Version)
		if m.Auth == nil && m.Backend == nil {
			t.Errorf("%s has no steps", m.Version)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPartitionTags(t *testing.T) {
	tests := []struct {
		name, entity string
		tags, system []string
		wantU, wantS []string
	}{
		{"task system names", "task", []string{"mine", "archived", "-active", "Annotated"}, nil, []string{"mine"}, []string{"-active", "Annotated", "archived"}},
		{"project keeps given system tags", "project", []string{"a", "public"}, []string{"x"}, []string{"a"}, []string{"public", "x"}},
		{"model no prefixes", "model", []string{"annotated"}, nil, []string{"annotated"}, []string{}},
		{"dedup", "queue", []string{"a", "a", "default"}, nil, []string{"a"}, []string{"default"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u, s := partitionTags(tc.entity, tc.tags, tc.system)
			if !reflect.DeepEqual(u, tc.wantU) || !reflect.DeepEqual(s, tc.wantS) {
				t.Fatalf("got (%v, %v), want (%v, %v)", u, s, tc.wantU, tc.wantS)
			}
			u2, s2 := partitionTags(tc.entity, append(slices.Clone(u), s...), s)
			if !reflect.DeepEqual(u2, u) || !reflect.DeepEqual(s2, s) {
				t.Fatal("partitioning must be idempotent")
			}
		})
	}
}

func TestEscapeKey(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{"a.b", "a%2Eb", false},
		{"$x", "%24x", false},
		{"50%", "50%%", false},
		{"a__b", "a%_%_b", false},
		{"_hidden", "%_hidden", false},
		{" padded ", "padded", false},
		{"  ", "", true},
	}
	for _, tc := range tests {
		got, err := escapeKey(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("escapeKey(%q) = (%q, %v), want (%q, err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestSplitParamName(t *testing.T) {
	args := "Args"
	sec, name, err := splitParamName("lr", &args)
	if err != nil || *sec != "Args" || name != "lr" {
		t.Fatalf("got %v %q %v", sec, name, err)
	}
	sec, name, err = splitParamName("TF_DEFINE/batch", &args)
	if err != nil || *sec != "TF_DEFINE" || name != "batch" {
		t.Fatalf("got %v %q %v", sec, name, err)
	}
	if _, _, err = splitParamName("TF_DEFINE/", &args); err == nil {
		t.Fatal("empty TF_DEFINE name must fail")
	}
	sec, name, _ = splitParamName("a/b", nil)
	if sec != nil || name != "a/b" {
		t.Fatalf("no default section: got %v %q", sec, name)
	}
}

func TestArtifactID(t *testing.T) {
	// md5("key") = 3c6e0b8a9c15224a8228b9a98ca1531d
	id, err := artifactID(map[string]any{"key": "key", "mode": "input"})
	if err != nil || id != "3c6e0b8a9c15224a8228b9a98ca1531d_input" {
		t.Fatalf("got %q %v", id, err)
	}
	id, _ = artifactID(map[string]any{"key": "key"})
	if id != "3c6e0b8a9c15224a8228b9a98ca1531d_output" {
		t.Fatalf("default mode must be output, got %q", id)
	}
	if _, err := artifactID(map[string]any{}); err == nil {
		t.Fatal("missing key must fail")
	}
}

func TestActiveDuration(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	done := start.Add(90 * time.Second)
	now := start.Add(10 * time.Second)
	if d := activeDuration(now, start, &done, true); d == nil || *d != 10 {
		t.Fatalf("running: got %v", d)
	}
	if d := activeDuration(now, start, &done, false); d == nil || *d != 90 {
		t.Fatalf("completed: got %v", d)
	}
	if d := activeDuration(now, start, nil, false); d != nil {
		t.Fatalf("unknown: got %v", *d)
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := basename("a/b/c"); got != "c" {
		t.Errorf("basename = %q", got)
	}
	if got := basename("plain"); got != "plain" {
		t.Errorf("basename = %q", got)
	}
	img, args := splitDockerCmd("nvidia/cuda:11 --gpus all")
	if img != "nvidia/cuda:11" || args != "--gpus all" {
		t.Errorf("docker split = %q %q", img, args)
	}
	for in, want := range map[any]string{nil: "None", true: "True", int32(3): "3", 2.0: "2.0", 0.5: "0.5", "s": "s"} {
		if got := pyStr(in); got != want {
			t.Errorf("pyStr(%v) = %q, want %q", in, got, want)
		}
	}
	d := upsertE(bson.D{{Key: "a", Value: 1}}, "a", 2)
	d = upsertE(d, "b", 3)
	if len(d) != 2 || d[0].Value != 2 || d[1].Key != "b" {
		t.Errorf("upsertE = %v", d)
	}
}

func TestJSONDumpsKeepsOrder(t *testing.T) {
	got, err := jsonDumps(bson.D{{Key: "z", Value: 1}, {Key: "a", Value: bson.A{"x", bson.D{{Key: "k", Value: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"z": 1, "a": ["x", {"k": true}]}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestFixedUserIDsAndGuard(t *testing.T) {
	if fixedUserIDs(nil) != nil {
		t.Fatal("no fixed users must yield no mapping")
	}
	ids := fixedUserIDs([]FixedUser{{Username: "u", Password: "p", ID: "id1"}})
	if len(ids) != 1 || ids["c23f67b65d6550777a4469461ecfb51e"] != "id1" {
		t.Fatalf("unexpected mapping %v", ids)
	}
}

func TestFixedAccountID(t *testing.T) {
	a := FixedAccount{Username: "user", Company: "comp"}
	if a.ID() != "9b7fbf22a99214b6f4efb7c435c02733" {
		t.Fatalf("unexpected id %q", a.ID())
	}
	if len(a.ID()) != 32 || a.email() != a.ID()+"@example.com" || a.role() != "user" {
		t.Fatalf("unexpected account %q %q %q", a.ID(), a.email(), a.role())
	}
	if (FixedAccount{IsGuest: true}).role() != "guest" {
		t.Fatal("guest role expected")
	}
}

func TestCredentialsFromEnviron(t *testing.T) {
	got := CredentialsFromEnviron([]string{
		"PATH=/bin",
		"CLEARML__secure__credentials__tests__role=user",
		"CLEARML__secure__credentials__tests__user_key=k",
		"CLEARML__secure__credentials__tests__user_secret=s",
		"CLEARML__secure__credentials__tests__display_name=Default User",
		"CLEARML__secure__credentials__tests__revoke_in_fixed_mode=true",
		"CLEARML__secure__credentials__services_agent__role=admin",
		"CLEARML__secure__credentials__extra__role=system",
		"CLEARML__secure__credentials__norole__user_key=x",
	})
	want := []Credential{
		{Name: "extra", Role: "system"},
		{Name: "services_agent", Role: "admin"},
		{Name: "tests", Role: "user", DisplayName: "Default User", Key: "k", Secret: "s", RevokeInFixed: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("credentials = %+v, want %+v", got, want)
	}
}
