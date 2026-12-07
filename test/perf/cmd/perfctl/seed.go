package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// manifest records the ids that load scenarios draw from.
type manifest struct {
	Projects    []string `json:"projects"`
	Tasks       []string `json:"tasks"`
	ScalarTasks []string `json:"scalar_tasks"`
	LogTasks    []string `json:"log_tasks"`
	Queues      []string `json:"queues"`
	Workers     []string `json:"workers"`
	IngestTask  string   `json:"ingest_task"`
}

type seedOptions struct {
	url, out                           string
	creds                              credentials
	tasks, projects, heavyTasks        int
	heavyIters, lightTasks, lightIters int
	logTasks, logLines, workers, conc  int
}

const (
	scalarMetrics  = 5
	scalarVariants = 2
	batchSize      = 2000
)

func runSeed(ctx context.Context, args []string) error {
	var o seedOptions
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.StringVar(&o.url, "url", "http://127.0.0.1:38008", "API server base URL")
	fs.StringVar(&o.out, "out", "manifest.json", "manifest output path")
	o.creds.register(fs)
	fs.IntVar(&o.tasks, "tasks", 10000, "number of tasks")
	fs.IntVar(&o.projects, "projects", 20, "number of projects")
	fs.IntVar(&o.heavyTasks, "heavy-tasks", 10, "tasks with many scalar iterations")
	fs.IntVar(&o.heavyIters, "heavy-iters", 4000, "iterations per heavy task (x10 metric/variant series)")
	fs.IntVar(&o.lightTasks, "light-tasks", 200, "tasks with few scalar iterations")
	fs.IntVar(&o.lightIters, "light-iters", 50, "iterations per light task (x10 series)")
	fs.IntVar(&o.logTasks, "log-tasks", 5, "tasks with console logs")
	fs.IntVar(&o.logLines, "log-lines", 20000, "log lines per log task")
	fs.IntVar(&o.workers, "workers", 50, "registered workers")
	fs.IntVar(&o.conc, "concurrency", 16, "parallel requests")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if o.tasks < 1400 || o.heavyTasks+o.lightTasks+o.logTasks >= o.tasks {
		return fmt.Errorf("-tasks must be at least 1400 and larger than heavy+light+log task counts")
	}
	c := newClient(o.url, o.conc)
	if err := c.login(ctx, o.creds); err != nil {
		return err
	}
	start := time.Now()
	m := &manifest{}
	if err := seedEntities(ctx, c, &o, m); err != nil {
		return err
	}
	if err := seedEvents(ctx, c, &o, m); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.WriteFile(o.out, raw, 0o600); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	fmt.Printf("seed done in %s: %d tasks, %d scalar events, %d log lines\n", time.Since(start).Round(time.Second), len(m.Tasks), scalarEventCount(&o), o.logTasks*o.logLines)
	return nil
}

func scalarEventCount(o *seedOptions) int {
	series := scalarMetrics * scalarVariants
	return o.heavyTasks*o.heavyIters*series + o.lightTasks*o.lightIters*series
}

// parallel runs fn for 0..n-1 on conc goroutines and returns the first error.
func parallel(ctx context.Context, n, conc int, fn func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	var once sync.Once
	var first error
	var wg sync.WaitGroup
	for range conc {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				if err := fn(ctx, i); err != nil {
					once.Do(func() { first = err; cancel() })
					return
				}
			}
		})
	}
	wg.Wait()
	return first
}

func idOf(data json.RawMessage) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("decode id: %w", err)
	}
	return out.ID, nil
}

func seedEntities(ctx context.Context, c *client, o *seedOptions, m *manifest) error {
	m.Projects = make([]string, o.projects)
	err := parallel(ctx, o.projects, o.conc, func(ctx context.Context, i int) error {
		data, err := c.callJSON(ctx, "projects.create", map[string]any{"name": fmt.Sprintf("perf-project-%02d", i), "description": "perfctl seed"})
		if err != nil {
			return err
		}
		m.Projects[i], err = idOf(data)
		return err
	})
	if err != nil {
		return err
	}
	m.Tasks = make([]string, o.tasks)
	err = parallel(ctx, o.tasks, o.conc, func(ctx context.Context, i int) error {
		data, err := c.callJSON(ctx, "tasks.create", map[string]any{
			"name": fmt.Sprintf("perf-task-%05d", i), "type": "training", "project": m.Projects[i%o.projects],
			"tags": []string{"perf", fmt.Sprintf("group-%d", i%10)}, "comment": "perfctl seed",
			"hyperparams": map[string]any{"Args": map[string]any{
				"lr":         map[string]any{"section": "Args", "name": "lr", "value": fmt.Sprint(float64(i%100) / 1000)},
				"batch_size": map[string]any{"section": "Args", "name": "batch_size", "value": fmt.Sprint(16 << (i % 4))},
			}},
		})
		if err != nil {
			return err
		}
		m.Tasks[i], err = idOf(data)
		return err
	})
	if err != nil {
		return err
	}
	// A third of the tasks complete and every 11th stays in progress; the rest stay created.
	err = parallel(ctx, o.tasks, o.conc, func(ctx context.Context, i int) error {
		if i%3 != 0 && i%11 != 0 {
			return nil
		}
		body := map[string]any{"task": m.Tasks[i]}
		if _, err := c.callJSON(ctx, "tasks.started", body); err != nil {
			return err
		}
		if i%3 == 0 {
			_, err := c.callJSON(ctx, "tasks.completed", body)
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	return seedQueuesAndWorkers(ctx, c, o, m)
}

func seedQueuesAndWorkers(ctx context.Context, c *client, o *seedOptions, m *manifest) error {
	const queues, perQueue = 5, 20
	m.Queues = make([]string, queues)
	idx := 1000
	for i := range queues {
		data, err := c.callJSON(ctx, "queues.create", map[string]any{"name": fmt.Sprintf("perf-queue-%d", i)})
		if err != nil {
			return err
		}
		if m.Queues[i], err = idOf(data); err != nil {
			return err
		}
		for range perQueue {
			// Tasks that neither complete (i%3==0) nor start (i%11==0) are still in the created state.
			for idx%3 == 0 || idx%11 == 0 {
				idx++
			}
			if _, err := c.callJSON(ctx, "queues.add_task", map[string]any{"queue": m.Queues[i], "task": m.Tasks[idx]}); err != nil {
				return err
			}
			idx++
		}
	}
	m.Workers = make([]string, o.workers)
	return parallel(ctx, o.workers, o.conc, func(ctx context.Context, i int) error {
		m.Workers[i] = fmt.Sprintf("perf-worker-%03d", i)
		_, err := c.callJSON(ctx, "workers.register", map[string]any{"worker": m.Workers[i], "timeout": 600})
		return err
	})
}

func seedEvents(ctx context.Context, c *client, o *seedOptions, m *manifest) error {
	m.ScalarTasks = m.Tasks[:o.heavyTasks]
	light := m.Tasks[o.heavyTasks : o.heavyTasks+o.lightTasks]
	m.LogTasks = m.Tasks[o.heavyTasks+o.lightTasks : o.heavyTasks+o.lightTasks+o.logTasks]
	m.IngestTask = m.Tasks[len(m.Tasks)-1]
	base := time.Now().Add(-time.Hour).UnixMilli()

	type job struct {
		task  string
		iters int
	}
	var jobs []job
	for _, t := range m.ScalarTasks {
		jobs = append(jobs, job{t, o.heavyIters})
	}
	for _, t := range light {
		jobs = append(jobs, job{t, o.lightIters})
	}
	itersPerBatch := max(1, batchSize/(scalarMetrics*scalarVariants))
	var chunks []func() []byte
	for _, j := range jobs {
		for from := 0; from < j.iters; from += itersPerBatch {
			chunks = append(chunks, func() []byte { return scalarBatch(j.task, from, min(from+itersPerBatch, j.iters), base) })
		}
	}
	for _, t := range m.LogTasks {
		for from := 0; from < o.logLines; from += batchSize {
			chunks = append(chunks, func() []byte { return logBatch(t, from, min(from+batchSize, o.logLines), base) })
		}
	}
	return parallel(ctx, len(chunks), o.conc, func(ctx context.Context, i int) error {
		_, _, err := c.call(ctx, "events.add_batch", "application/json-lines", chunks[i]())
		return err
	})
}

func scalarBatch(task string, fromIter, toIter int, base int64) []byte {
	var b bytes.Buffer
	for it := fromIter; it < toIter; it++ {
		for m := range scalarMetrics {
			for v := range scalarVariants {
				value := float64((it*7+m*13+v*3)%1000) / 1000
				fmt.Fprintf(&b, `{"type":"training_stats_scalar","task":%q,"iter":%d,"timestamp":%d,"metric":"metric_%d","variant":"variant_%d","value":%g}`+"\n",
					task, it, base+int64(it), m, v, value)
			}
		}
	}
	return b.Bytes()
}

func logBatch(task string, from, to int, base int64) []byte {
	var b bytes.Buffer
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, `{"type":"log","task":%q,"timestamp":%d,"level":"info","worker":"perf-worker-000","msg":"epoch %d step %d loss=%.4f accuracy=%.4f"}`+"\n",
			task, base+int64(i), i/1000, i, float64(i%997)/997, float64(i%991)/991)
	}
	return b.Bytes()
}
