package port

type IDName struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// WorkerFilter selects worker keys of a company.
type WorkerFilter struct {
	CompanyID  string
	User       string
	Tags       []string
	SystemTags []string
	Pattern    string
}

// MachineStats mirrors the worker machine statistics report.
type MachineStats struct {
	CPUUsage       []float64 `json:"cpu_usage,omitempty"`
	CPUTemperature []float64 `json:"cpu_temperature,omitempty"`
	GPUUsage       []float64 `json:"gpu_usage,omitempty"`
	GPUTemperature []float64 `json:"gpu_temperature,omitempty"`
	GPUMemoryFree  []float64 `json:"gpu_memory_free,omitempty"`
	GPUMemoryUsed  []float64 `json:"gpu_memory_used,omitempty"`
	MemoryUsed     *float64  `json:"memory_used,omitempty"`
	MemoryFree     *float64  `json:"memory_free,omitempty"`
	NetworkTX      *float64  `json:"network_tx,omitempty"`
	NetworkRX      *float64  `json:"network_rx,omitempty"`
	DiskFreeHome   *float64  `json:"disk_free_home,omitempty"`
	DiskFreeTemp   *float64  `json:"disk_free_temp,omitempty"`
	DiskRead       *float64  `json:"disk_read,omitempty"`
	DiskWrite      *float64  `json:"disk_write,omitempty"`
}

type StatItem struct {
	Key         string `json:"key"`
	Aggregation string `json:"aggregation"`
}

type StatsRequest struct {
	WorkerIDs       []string
	FromDate        float64
	ToDate          float64
	Interval        int
	SplitByResource bool
}

type ResourceSeries struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

type MetricCategory struct {
	Name       string   `json:"name"`
	MetricKeys []string `json:"metric_keys"`
}
