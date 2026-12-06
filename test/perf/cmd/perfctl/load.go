package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// scenario builds one request body per call; auth.login uses Basic credentials instead of the token.
type scenario struct {
	name, endpoint, contentType string
	basicAuth                   bool
	build                       func(r *rand.Rand) []byte
}

// result is one scenario measured at one concurrency.
type result struct {
	Scenario    string  `json:"scenario"`
	Concurrency int     `json:"concurrency"`
	Requests    int     `json:"requests"`
	Errors      int     `json:"errors"`
	RPS         float64 `json:"rps"`
	P50ms       float64 `json:"p50_ms"`
	P95ms       float64 `json:"p95_ms"`
	P99ms       float64 `json:"p99_ms"`
	MaxMs       float64 `json:"max_ms"`
	AvgBytes    int     `json:"avg_response_bytes"`
	FirstError  string  `json:"first_error,omitempty"`
	StartMs     int64   `json:"start_unix_ms"`
	EndMs       int64   `json:"end_unix_ms"`
}

var taskFields = []string{"id", "name", "status", "type", "project.name", "created", "last_update", "last_iteration", "tags", "user.name", "hyperparams"}

func jsonBody(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("encode scenario body: %v", err))
	}
	return raw
}

func pick(r *rand.Rand, items []string) string { return items[r.IntN(len(items))] }

func scenarios(m *manifest) []scenario {
	var ingestIter atomic.Int64
	const jsonCT = "application/json"
	return []scenario{
		{name: "auth.login", endpoint: "auth.login", contentType: jsonCT, basicAuth: true, build: func(*rand.Rand) []byte { return []byte("{}") }},
		{name: "tasks.get_all_ex (status filter, sort -last_update, 100 rows)", endpoint: "tasks.get_all_ex", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"status": []string{"completed"}, "order_by": []string{"-last_update"}, "page": r.IntN(30), "page_size": 100, "only_fields": taskFields, "type": []string{"training"}})
		}},
		{name: "tasks.get_all_ex (name search, tags, sort name)", endpoint: "tasks.get_all_ex", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"_any_": map[string]any{"pattern": fmt.Sprintf("perf-task-0%d", r.IntN(10)), "fields": []string{"name", "id"}}, "tags": []string{"perf", fmt.Sprintf("group-%d", r.IntN(10))}, "order_by": []string{"name"}, "page": 0, "page_size": 100, "only_fields": taskFields})
		}},
		{name: "tasks.get_by_id_ex", endpoint: "tasks.get_by_id_ex", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"id": []string{pick(r, m.Tasks)}})
		}},
		{name: "events.add_batch (100 scalars)", endpoint: "events.add_batch", contentType: "application/json-lines", build: func(*rand.Rand) []byte {
			from := int(ingestIter.Add(10)) - 10
			return scalarBatchForLoad(m.IngestTask, from, from+10)
		}},
		{name: "events.scalar_metrics_iter_histogram (10 series x 4000 iters)", endpoint: "events.scalar_metrics_iter_histogram", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"task": pick(r, m.ScalarTasks), "samples": 6000, "key": "iter"})
		}},
		{name: "events.get_task_log (1000 lines)", endpoint: "events.get_task_log", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"task": pick(r, m.LogTasks), "batch_size": 1000})
		}},
		{name: "projects.get_all_ex (include_stats)", endpoint: "projects.get_all_ex", contentType: jsonCT, build: func(*rand.Rand) []byte {
			return jsonBody(map[string]any{"include_stats": true, "page": 0, "page_size": 100, "order_by": []string{"name"}})
		}},
		{name: "queues.get_all_ex", endpoint: "queues.get_all_ex", contentType: jsonCT, build: func(*rand.Rand) []byte {
			return jsonBody(map[string]any{"order_by": []string{"name"}, "max_task_entries": 20})
		}},
		{name: "workers.status_report", endpoint: "workers.status_report", contentType: jsonCT, build: func(r *rand.Rand) []byte {
			return jsonBody(map[string]any{"worker": pick(r, m.Workers), "timestamp": time.Now().UnixMilli()})
		}},
	}
}

func scalarBatchForLoad(task string, fromIter, toIter int) []byte {
	var b bytes.Buffer
	now := time.Now().UnixMilli()
	for it := fromIter; it < toIter; it++ {
		for m := range scalarMetrics {
			for v := range scalarVariants {
				fmt.Fprintf(&b, `{"type":"training_stats_scalar","task":%q,"iter":%d,"timestamp":%d,"metric":"load_%d","variant":"variant_%d","value":%d}`+"\n", task, it, now, m, v, it%100)
			}
		}
	}
	return b.Bytes()
}

type loadOptions struct {
	url, manifest, out, only, profileDir, pprofURL string
	duration, warmup                               time.Duration
	concurrency                                    []int
}

func runLoad(ctx context.Context, args []string) error {
	var o loadOptions
	var conc string
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	fs.StringVar(&o.url, "url", "http://127.0.0.1:38008", "API server base URL")
	fs.StringVar(&o.manifest, "manifest", "manifest.json", "manifest written by seed")
	fs.StringVar(&o.out, "out", "load.json", "result JSON path")
	fs.StringVar(&o.only, "only", "", "comma separated substrings selecting scenarios")
	fs.StringVar(&o.profileDir, "profile-dir", "", "directory for pprof files (needs -pprof-url)")
	fs.StringVar(&o.pprofURL, "pprof-url", "", "pprof base URL, e.g. http://127.0.0.1:38060")
	fs.DurationVar(&o.duration, "duration", 20*time.Second, "measured time per scenario and concurrency")
	fs.DurationVar(&o.warmup, "warmup", 3*time.Second, "unmeasured warm-up per scenario and concurrency")
	fs.StringVar(&conc, "concurrency", "1,16", "comma separated closed-loop client counts")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	for part := range strings.SplitSeq(conc, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 {
			return fmt.Errorf("invalid concurrency %q", part)
		}
		o.concurrency = append(o.concurrency, n)
	}
	var m manifest
	raw, err := os.ReadFile(o.manifest)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("decode manifest: %w", err)
	}
	c := newClient(o.url, slices.Max(o.concurrency))
	if err := c.login(ctx, defaultAccessKey, defaultSecretKey); err != nil {
		return err
	}
	var results []result
	for _, sc := range scenarios(&m) {
		if !selected(sc.name, o.only) {
			continue
		}
		for i, n := range o.concurrency {
			profile := o.profileDir != "" && o.pprofURL != "" && i == len(o.concurrency)-1
			res := measure(ctx, c, sc, n, &o, profile)
			fmt.Printf("%-70s c=%-3d %9.1f rps  p50 %8.2f  p95 %8.2f  p99 %8.2f ms  err %d/%d\n", sc.name, n, res.RPS, res.P50ms, res.P95ms, res.P99ms, res.Errors, res.Requests)
			results = append(results, res)
		}
	}
	out, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return fmt.Errorf("encode results: %w", err)
	}
	if err := os.WriteFile(o.out, out, 0o600); err != nil {
		return fmt.Errorf("write results: %w", err)
	}
	return nil
}

func selected(name, only string) bool {
	if only == "" {
		return true
	}
	for part := range strings.SplitSeq(only, ",") {
		if strings.Contains(name, strings.TrimSpace(part)) {
			return true
		}
	}
	return false
}

type sample struct {
	d     time.Duration
	bytes int
	err   error
}

func measure(ctx context.Context, c *client, sc scenario, conc int, o *loadOptions, profile bool) result {
	run := func(d time.Duration) ([]sample, time.Duration) {
		deadline := time.Now().Add(d)
		var mu sync.Mutex
		var all []sample
		var wg sync.WaitGroup
		start := time.Now()
		for w := range conc {
			wg.Go(func() {
				r := rand.New(rand.NewPCG(uint64(w), uint64(start.UnixNano())))
				var local []sample
				for time.Now().Before(deadline) && ctx.Err() == nil {
					body := sc.build(r)
					t0 := time.Now()
					n, err := doScenario(ctx, c, sc, body)
					local = append(local, sample{time.Since(t0), n, err})
				}
				mu.Lock()
				all = append(all, local...)
				mu.Unlock()
			})
		}
		wg.Wait()
		return all, time.Since(start)
	}
	run(o.warmup)
	var profWG sync.WaitGroup
	if profile {
		profWG.Go(func() { captureProfiles(ctx, o, sc.name, conc) })
	}
	started := time.Now()
	samples, elapsed := run(o.duration)
	profWG.Wait()
	res := summarize(sc.name, conc, samples, elapsed)
	res.StartMs, res.EndMs = started.UnixMilli(), started.Add(elapsed).UnixMilli()
	return res
}

func doScenario(ctx context.Context, c *client, sc scenario, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/"+sc.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", sc.contentType)
	if sc.basicAuth {
		req.SetBasicAuth(defaultAccessKey, defaultSecretKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	_, n, err := c.send(req)
	return n, err
}

func summarize(name string, conc int, samples []sample, elapsed time.Duration) result {
	res := result{Scenario: name, Concurrency: conc, Requests: len(samples), RPS: float64(len(samples)) / elapsed.Seconds()}
	var ok []time.Duration
	var total int
	for _, s := range samples {
		if s.err != nil {
			res.Errors++
			if res.FirstError == "" {
				res.FirstError = s.err.Error()
			}
			continue
		}
		ok = append(ok, s.d)
		total += s.bytes
	}
	if len(ok) == 0 {
		return res
	}
	slices.Sort(ok)
	res.P50ms, res.P95ms, res.P99ms = ms(percentile(ok, 0.50)), ms(percentile(ok, 0.95)), ms(percentile(ok, 0.99))
	res.MaxMs = ms(ok[len(ok)-1])
	res.AvgBytes = total / len(ok)
	return res
}

// percentile expects sorted input and uses the nearest-rank method.
func percentile(sorted []time.Duration, p float64) time.Duration {
	idx := int(float64(len(sorted))*p+0.9999999) - 1
	return sorted[min(max(idx, 0), len(sorted)-1)]
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// captureProfiles saves a CPU profile covering the measured window, then heap and allocs.
func captureProfiles(ctx context.Context, o *loadOptions, name string, conc int) {
	if err := os.MkdirAll(o.profileDir, 0o750); err != nil {
		fmt.Fprintln(os.Stderr, "profile dir:", err)
		return
	}
	prefix := filepath.Join(o.profileDir, fmt.Sprintf("%s-c%d", slug(name), conc))
	seconds := max(1, int(o.duration.Seconds())-1)
	fetch := func(kind, query string) {
		u := o.pprofURL + "/debug/pprof/" + kind + query
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pprof:", err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			fmt.Fprintln(os.Stderr, "pprof:", u, resp.Status, err)
			return
		}
		if err := os.WriteFile(prefix+"."+kind+".pb.gz", data, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "pprof write:", err)
		}
	}
	fetch("profile", "?seconds="+url.QueryEscape(strconv.Itoa(seconds)))
	fetch("heap", "?gc=1")
	fetch("allocs", "")
}

var nonSlug = regexp.MustCompile(`[^A-Za-z0-9._]+`)

// slug makes a scenario name usable as a file name.
func slug(name string) string {
	return strings.Trim(nonSlug.ReplaceAllString(name, "_"), "_")
}
