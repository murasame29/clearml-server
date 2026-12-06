package server

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProcSampler reads CPU and memory usage from /proc and reports min/max/avg since the previous call.
type ProcSampler struct {
	mu       sync.Mutex
	last     time.Time
	cpuTotal uint64
	cpuIdle  uint64
	min, max sample
	sum      sample
	count    int
}

type sample struct{ cpu, used, free float64 }

func NewProcSampler() *ProcSampler {
	p := &ProcSampler{last: time.Now()}
	p.cpuTotal, p.cpuIdle = readCPU()
	return p
}

func (p *ProcSampler) Stats() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	total, idle := readCPU()
	cpu := 0.0
	if dt := total - p.cpuTotal; total > p.cpuTotal && dt > 0 {
		cpu = 100 * float64(dt-(idle-p.cpuIdle)) / float64(dt)
	}
	used, free := readMemoryGB()
	cur := sample{cpu: cpu, used: used, free: free}
	p.add(cur)

	interval := now.Sub(p.last).Seconds()
	avg := sample{p.sum.cpu / float64(p.count), p.sum.used / float64(p.count), p.sum.free / float64(p.count)}
	result := map[string]any{
		"interval_sec": interval,
		"num_cores":    runtime.NumCPU(),
		"cpu_usage":    map[string]any{"min": p.min.cpu, "max": p.max.cpu, "avg": avg.cpu},
		"mem_used_gb":  map[string]any{"min": p.min.used, "max": p.max.used, "avg": avg.used},
		"mem_free_gb":  map[string]any{"min": p.min.free, "max": p.max.free, "avg": avg.free},
	}
	p.last, p.cpuTotal, p.cpuIdle = now, total, idle
	p.min, p.max, p.sum, p.count = sample{}, sample{}, sample{}, 0
	return result
}

func (p *ProcSampler) add(s sample) {
	if p.count == 0 {
		p.min, p.max = s, s
	} else {
		p.min = sample{min(p.min.cpu, s.cpu), min(p.min.used, s.used), min(p.min.free, s.free)}
		p.max = sample{max(p.max.cpu, s.cpu), max(p.max.used, s.used), max(p.max.free, s.free)}
	}
	p.sum = sample{p.sum.cpu + s.cpu, p.sum.used + s.used, p.sum.free + s.free}
	p.count++
}

func readCPU() (total, idle uint64) {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		return 0, 0
	}
	fields := strings.Fields(scanner.Text())
	for i, field := range fields[1:] {
		value, _ := strconv.ParseUint(field, 10, 64)
		total += value
		if i == 3 || i == 4 {
			idle += value
		}
	}
	return total, idle
}

func readMemoryGB() (used, free float64) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer file.Close()
	values := map[string]float64{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		name, rest, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		kb, _ := strconv.ParseFloat(fields[0], 64)
		values[name] = kb * 1024
	}
	const gb = 1024 * 1024 * 1024
	return (values["MemTotal"] - values["MemAvailable"]) / gb, values["MemFree"] / gb
}
