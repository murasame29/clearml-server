//go:build integration

package compat

import (
	"context"
	"os"
	"testing"
)

func TestDifferential(t *testing.T) {
	ref, cand := os.Getenv("COMPAT_REFERENCE_URL"), os.Getenv("COMPAT_CANDIDATE_URL")
	if !ValidBaseURL(ref) || !ValidBaseURL(cand) {
		t.Fatal("set COMPAT_REFERENCE_URL and COMPAT_CANDIDATE_URL to absolute http(s) URLs")
	}
	r := NewRunner(Target{"python", ref}, Target{"go", cand})
	for _, c := range SeedCases() {
		t.Run(c.Name, func(t *testing.T) {
			ms, err := r.Run(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if len(ms) > 0 {
				t.Error(Report(ms))
			}
		})
	}
}
