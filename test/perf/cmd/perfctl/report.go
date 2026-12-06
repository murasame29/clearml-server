package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

func readResults(path string) (map[string]result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var list []result
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	out := make(map[string]result, len(list))
	for _, r := range list {
		out[fmt.Sprintf("%s|%d", r.Scenario, r.Concurrency)] = r
	}
	return out, nil
}

// runReport prints a Markdown table that puts the Go and Python results side by side.
func runReport(_ context.Context, args []string) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	goPath := fs.String("go", "", "Go results JSON")
	pyPath := fs.String("py", "", "Python results JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	goRes, err := readResults(*goPath)
	if err != nil {
		return err
	}
	pyRes, err := readResults(*pyPath)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("| シナリオ | 同時接続 | Go rps | Go p50 | Go p95 | Go p99 | Go err | Py rps | Py p50 | Py p95 | Py p99 | Py err | rps 比 |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range orderedKeys(*goPath, goRes) {
		g, p := goRes[r], pyRes[r]
		ratio := "-"
		if p.RPS > 0 {
			ratio = fmt.Sprintf("%.1fx", g.RPS/p.RPS)
		}
		fmt.Fprintf(&b, "| %s | %d | %.1f | %.2f | %.2f | %.2f | %d/%d | %.1f | %.2f | %.2f | %.2f | %d/%d | %s |\n",
			g.Scenario, g.Concurrency, g.RPS, g.P50ms, g.P95ms, g.P99ms, g.Errors, g.Requests,
			p.RPS, p.P50ms, p.P95ms, p.P99ms, p.Errors, p.Requests, ratio)
	}
	fmt.Print(b.String())
	return nil
}

// orderedKeys keeps the file order of the Go results.
func orderedKeys(path string, res map[string]result) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []result
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	keys := make([]string, 0, len(list))
	for _, r := range list {
		k := fmt.Sprintf("%s|%d", r.Scenario, r.Concurrency)
		if _, ok := res[k]; ok {
			keys = append(keys, k)
		}
	}
	return keys
}
