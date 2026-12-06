package fileserver

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoin(t *testing.T) {
	s := Storage{Root: "/data"}
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"a/b.txt", "/data/a/b.txt", true},
		{"a/../b", "/data/b", true},
		{"../etc/passwd", "", false},
		{"..", "", false},
		{"/abs", "", false},
		{"a/../../x", "", false},
		{"a\x00b", "", false},
	}
	for _, tt := range tests {
		got, ok := s.SafeJoin(tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("SafeJoin(%q) = %q,%v want %q,%v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestUnquotePlus(t *testing.T) {
	if got := UnquotePlus("a+b%20c%2Fd%zz%"); got != "a b c/d%zz%" {
		t.Errorf("got %q", got)
	}
}

func TestDeleteMany(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("f.txt")
	write("dir/sub/g.txt")
	write("sp ace.txt")

	res := Storage{Root: root}.DeleteMany([]string{"f.txt", "dir", "sp+ace.txt", "missing", "/", "../x", "."})
	if len(res.Deleted) != 3 {
		t.Fatalf("deleted = %+v", res.Deleted)
	}
	if res.Deleted[2].Key != "sp+ace.txt" || res.Deleted[2].Value != "sp ace.txt" {
		t.Errorf("deleted[2] = %+v", res.Deleted[2])
	}
	got := map[string][]string{}
	for _, g := range res.Errors {
		got[g.Message] = g.Files
	}
	if len(got["Not found"]) != 2 || len(got["Empty path not allowed"]) != 2 {
		t.Errorf("errors = %+v", res.Errors)
	}
	for _, rel := range []string{"f.txt", "dir", "sp ace.txt"} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", rel)
		}
	}
}
