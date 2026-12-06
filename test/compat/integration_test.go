//go:build integration

package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func newTestRunner(t *testing.T) *Runner {
	t.Helper()
	ref, cand := os.Getenv("COMPAT_REFERENCE_URL"), os.Getenv("COMPAT_CANDIDATE_URL")
	if !ValidBaseURL(ref) || !ValidBaseURL(cand) {
		t.Fatal("set COMPAT_REFERENCE_URL and COMPAT_CANDIDATE_URL to absolute http(s) URLs")
	}
	r := NewRunner(Target{"python", ref}, Target{"go", cand})
	ak, sk := os.Getenv("COMPAT_ACCESS_KEY"), os.Getenv("COMPAT_SECRET_KEY")
	if ak == "" || sk == "" {
		t.Fatal("set COMPAT_ACCESS_KEY and COMPAT_SECRET_KEY for authenticated cases")
	}
	if err := r.Login(context.Background(), Credentials{AccessKey: ak, SecretKey: sk}); err != nil {
		t.Fatal(err)
	}
	return r
}

// CaseResult is the recorded outcome of one differential case.
type CaseResult struct {
	Case       string     `json:"case"`
	Mismatches []Mismatch `json:"mismatches,omitempty"`
	Error      string     `json:"error,omitempty"`
}

func runCases(t *testing.T, r *Runner, cases []Case, before func()) []CaseResult {
	t.Helper()
	results := make([]CaseResult, 0, len(cases))
	for _, c := range cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			if before != nil {
				before()
			}
			res := CaseResult{Case: c.Name}
			ms, err := r.Run(context.Background(), c)
			if err != nil {
				res.Error = err.Error()
				t.Error(err)
			} else {
				res.Mismatches = ms
				if len(ms) > 0 {
					t.Error(Report(ms))
				}
			}
			results = append(results, res)
		})
	}
	return results
}

func writeReport(t *testing.T, name string, results []CaseResult) {
	t.Helper()
	path := os.Getenv("COMPAT_REPORT")
	if path == "" {
		return
	}
	out := map[string]any{"suite": name, "results": results}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, r := range results {
		if len(r.Mismatches) > 0 || r.Error != "" {
			bad++
		}
	}
	fmt.Printf("compat report: %d/%d cases with differences -> %s\n", bad, len(results), path)
}

func TestDifferential(t *testing.T) {
	r := newTestRunner(t)
	results := runCases(t, r, SeedCases(), nil)
	writeReport(t, "seed", results)
}

func TestEndpointSweep(t *testing.T) {
	r := newTestRunner(t)
	endpoints, err := LoadEndpoints(DefaultEndpointsFile())
	if err != nil {
		t.Fatal(err)
	}
	// Some endpoints (auth.logout, auth.revoke_credentials) invalidate the
	// session they are called with, so open a fresh session per case.
	fresh := func() {
		if err := r.Login(context.Background(), Credentials{
			AccessKey: os.Getenv("COMPAT_ACCESS_KEY"),
			SecretKey: os.Getenv("COMPAT_SECRET_KEY"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	results := runCases(t, r, SweepCases(endpoints), fresh)
	writeReport(t, "sweep", results)
}

func TestScenarios(t *testing.T) {
	r := newTestRunner(t)
	run := os.Getenv("COMPAT_RUN_ID")
	if run == "" {
		run = fmt.Sprintf("%x", time.Now().UnixNano())
	}
	r.SetVar("python", "run", run)
	r.SetVar("go", "run", run)
	results := runCases(t, r, ScenarioCases(), nil)
	writeReport(t, "scenarios", results)
}

// TestDeletionSideEffects compares the url_to_delete rows left by delete and reset calls.
// It needs MongoDB access to both servers and the fileserver base URL each server has in url_prefixes.
func TestDeletionSideEffects(t *testing.T) {
	refMongo, candMongo := os.Getenv("COMPAT_REFERENCE_MONGO_URI"), os.Getenv("COMPAT_CANDIDATE_MONGO_URI")
	refFiles, candFiles := os.Getenv("COMPAT_REFERENCE_FILES_URL"), os.Getenv("COMPAT_CANDIDATE_FILES_URL")
	if refMongo == "" || candMongo == "" || refFiles == "" || candFiles == "" {
		t.Skip("set COMPAT_{REFERENCE,CANDIDATE}_{MONGO_URI,FILES_URL} to compare url_to_delete rows")
	}
	r := newTestRunner(t)
	run := fmt.Sprintf("%x", time.Now().UnixNano())
	for _, target := range []string{"python", "go"} {
		r.SetVar(target, "run", run)
	}
	r.SetVar("python", "files", refFiles)
	r.SetVar("go", "files", candFiles)
	runCases(t, r, DeletionCases(), nil)

	ctx := context.Background()
	ref, err := ReadURLRows(ctx, refMongo, run, refFiles)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := ReadURLRows(ctx, candMongo, run, candFiles)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range DiffURLRows(ref, cand) {
		t.Error("url_to_delete: " + d)
	}
}
