package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type target struct{ id, service string }

// composeTargets lists the running containers of a compose project with their service names.
func composeTargets(ctx context.Context, project string) ([]target, error) {
	out, err := exec.CommandContext(ctx, "docker", "ps", "--filter", "label=com.docker.compose.project="+project,
		"--format", `{{.ID}} {{.Label "com.docker.compose.service"}}`).Output()
	if err != nil {
		return nil, fmt.Errorf("docker ps: %w", err)
	}
	var ts []target
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			full, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.Id}}", f[0]).Output()
			if err != nil {
				return nil, fmt.Errorf("docker inspect %s: %w", f[0], err)
			}
			ts = append(ts, target{strings.TrimSpace(string(full)), f[1]})
		}
	}
	return ts, nil
}

func cgroupDir(id string) string {
	return filepath.Join("/sys/fs/cgroup/system.slice", "docker-"+id+".scope")
}

// readKV returns "key value" lines of a cgroup file as a map.
func readKV(path string) (map[string]int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	m := map[string]int64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), " "); ok {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				m[k] = n
			}
		}
	}
	return m, nil
}

// runResources either samples container CPU/memory from cgroup v2 into a CSV or summarizes a CSV.
func runResources(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("resources", flag.ContinueOnError)
	project := fs.String("project", "", "compose project to sample")
	out := fs.String("out", "resources.csv", "CSV output (sampling)")
	dur := fs.Duration("duration", 30*time.Second, "sampling time")
	interval := fs.Duration("interval", time.Second, "sampling interval")
	summary := fs.String("summary", "", "CSV to summarize instead of sampling")
	results := fs.String("results", "", "load results JSON; summarize per scenario window")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if *summary != "" {
		return summarizeResources(*summary, *results)
	}
	return sampleResources(ctx, *project, *out, *dur, *interval)
}

func sampleResources(ctx context.Context, project, outPath string, dur, interval time.Duration) error {
	ts, err := composeTargets(ctx, project)
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		return fmt.Errorf("no running containers for compose project %q", project)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("create csv: %w", err)
	}
	defer func() { _ = f.Close() }()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"unix_ms", "service", "cpu_cores", "anon_bytes", "file_bytes"})
	prevUsage := map[string]int64{}
	prevAt := map[string]time.Time{}
	for _, t := range ts {
		if _, err := os.Stat(cgroupDir(t.id)); err != nil {
			return fmt.Errorf("cgroup v2 directory for %s not found (%w); sampling needs a Linux host with Docker's systemd cgroup driver, see test/perf/README.md", t.service, err)
		}
	}
	deadline := time.Now().Add(dur)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			w.Flush()
			return nil
		case <-tick.C:
		}
		now := time.Now()
		for _, t := range ts {
			dir := cgroupDir(t.id)
			cpu, err := readKV(filepath.Join(dir, "cpu.stat"))
			if err != nil {
				return err
			}
			mem, err := readKV(filepath.Join(dir, "memory.stat"))
			if err != nil {
				return err
			}
			cores := 0.0
			if p, ok := prevAt[t.id]; ok {
				cores = float64(cpu["usage_usec"]-prevUsage[t.id]) / float64(now.Sub(p).Microseconds())
			}
			prevUsage[t.id], prevAt[t.id] = cpu["usage_usec"], now
			_ = w.Write([]string{strconv.FormatInt(now.UnixMilli(), 10), t.service, fmt.Sprintf("%.3f", cores), strconv.FormatInt(mem["anon"], 10), strconv.FormatInt(mem["file"], 10)})
		}
		w.Flush()
	}
	w.Flush()
	return w.Error()
}

type rsample struct {
	ms        int64
	service   string
	cores     float64
	anon, fil int64
}

func readSamples(path string) ([]rsample, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open csv: %w", err)
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read csv: %w", err)
	}
	var out []rsample
	for _, r := range rows[1:] {
		ms, _ := strconv.ParseInt(r[0], 10, 64)
		cores, _ := strconv.ParseFloat(r[2], 64)
		anon, _ := strconv.ParseInt(r[3], 10, 64)
		fl, _ := strconv.ParseInt(r[4], 10, 64)
		out = append(out, rsample{ms, r[1], cores, anon, fl})
	}
	return out, nil
}

func mib(b int64) float64 { return float64(b) / (1 << 20) }

// stats prints mean/peak CPU cores and mean/peak anonymous memory per service for the window [from,to).
func stats(samples []rsample, from, to int64) map[string]string {
	type acc struct {
		n                        int
		cpuSum, cpuMax           float64
		anonSum, anonMax, fileMx int64
	}
	byService := map[string]*acc{}
	for _, s := range samples {
		if s.ms < from || s.ms >= to {
			continue
		}
		a := byService[s.service]
		if a == nil {
			a = &acc{}
			byService[s.service] = a
		}
		a.n++
		a.cpuSum += s.cores
		a.cpuMax = max(a.cpuMax, s.cores)
		a.anonSum += s.anon
		a.anonMax = max(a.anonMax, s.anon)
		a.fileMx = max(a.fileMx, s.fil)
	}
	res := map[string]string{}
	for svc, a := range byService {
		res[svc] = fmt.Sprintf("%.2f / %.2f | %.0f / %.0f", a.cpuSum/float64(a.n), a.cpuMax, mib(a.anonSum/int64(a.n)), mib(a.anonMax))
	}
	return res
}

func summarizeResources(csvPath, resultsPath string) error {
	samples, err := readSamples(csvPath)
	if err != nil {
		return err
	}
	type window struct {
		name     string
		from, to int64
	}
	windows := []window{{"全期間", 0, 1 << 62}}
	if resultsPath != "" {
		raw, err := os.ReadFile(resultsPath)
		if err != nil {
			return fmt.Errorf("read results: %w", err)
		}
		var list []result
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("decode results: %w", err)
		}
		windows = nil
		for _, r := range list {
			windows = append(windows, window{fmt.Sprintf("%s (c=%d)", r.Scenario, r.Concurrency), r.StartMs, r.EndMs})
		}
	}
	for _, w := range windows {
		st := stats(samples, w.from, w.to)
		names := make([]string, 0, len(st))
		for n := range st {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			fmt.Printf("| %s | %s | %s |\n", w.name, n, st[n])
		}
	}
	return nil
}
