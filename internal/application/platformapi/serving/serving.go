// Package serving implements the serving.* endpoints.
package serving

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/elasticstats"
	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	redisstore "github.com/clearml/clearml-server/internal/infrastructure/redis/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration { return model.Registration{Register: Register} }

// Service holds the serving container use cases.
type Service struct {
	Settings settings.Settings
	Store    port.ServingStore
	Stats    port.ServingStatsStore
	Now      func() time.Time
}

func Register(registry model.Registry, deps model.Dependencies) error {
	svc := &Service{Settings: settings.Load(deps.Config, nil), Now: deps.Now}
	if deps.WorkersRedis != nil {
		svc.Store = redisstore.NewServingStore(deps.WorkersRedis, deps.Now, deps.Logger)
	}
	if deps.WorkersElastic != nil {
		svc.Stats = elasticstats.New(deps.WorkersElastic, elasticstats.Options{
			ServingMinChartIntervalSec: svc.Settings.ServingMinChartInterval, Now: deps.Now,
		}).Serving()
	}
	return svc.Register(registry)
}

// Register adds the serving endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	for name, handler := range map[string]httpx.Func{
		"serving.register_container":           s.registerContainer,
		"serving.unregister_container":         s.unregisterContainer,
		"serving.container_status_report":      s.statusReport,
		"serving.get_endpoints":                s.getEndpoints,
		"serving.get_loading_instances":        s.getLoadingInstances,
		"serving.get_endpoint_details":         s.getEndpointDetails,
		"serving.get_endpoint_metrics_history": s.getMetricsHistory,
	} {
		err := registry.Register(model.Endpoint{
			Name: name, MinVersion: model.Version{Major: 1}, Authorize: true, Handler: httpx.Handle(handler),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) store() (port.ServingStore, error) {
	if s.Store == nil {
		return nil, apierr.Internal("serving store is not configured")
	}
	return s.Store, nil
}

type servingModel struct {
	ContainerID        string               `json:"container_id"`
	EndpointName       string               `json:"endpoint_name"`
	EndpointURL        *string              `json:"endpoint_url"`
	ModelName          string               `json:"model_name"`
	ModelSource        *string              `json:"model_source"`
	ModelVersion       *string              `json:"model_version"`
	PreprocessArtifact *string              `json:"preprocess_artifact"`
	InputType          *string              `json:"input_type"`
	InputSize          *port.FlexString     `json:"input_size"`
	Tags               []string             `json:"tags"`
	SystemTags         []string             `json:"system_tags"`
	Reference          []port.ReferenceItem `json:"reference"`
}

func (m servingModel) validate() error {
	if m.ContainerID == "" || m.EndpointName == "" || m.ModelName == "" {
		return apierr.Validation("field is required!")
	}
	for _, ref := range m.Reference {
		switch ref.Type {
		case "app_id", "app_instance", "model", "task", "url":
		default:
			return apierr.Validation(fmt.Sprintf("value '%s' is wrong, expected to be one of: app_id, app_instance, model, task, url", ref.Type))
		}
		if ref.Value == "" {
			return apierr.Validation("field is required!")
		}
	}
	return nil
}

func (m servingModel) entry(key, companyID, ip string) *port.ServingContainer {
	entry := &port.ServingContainer{
		ContainerID: m.ContainerID, EndpointName: m.EndpointName, EndpointURL: m.EndpointURL, ModelName: m.ModelName,
		ModelSource: m.ModelSource, ModelVersion: m.ModelVersion, PreprocessArtifact: m.PreprocessArtifact,
		InputType: m.InputType, InputSize: m.InputSize, Tags: m.Tags, SystemTags: m.SystemTags, Reference: m.Reference,
		Key: key, CompanyID: companyID, IP: ip,
	}
	if entry.Tags == nil {
		entry.Tags = []string{}
	}
	if entry.SystemTags == nil {
		entry.SystemTags = []string{}
	}
	if entry.Reference == nil {
		entry.Reference = []port.ReferenceItem{}
	}
	return entry
}

func (s *Service) registerContainer(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		servingModel
		Timeout *int `json:"timeout"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	timeout := s.Settings.ServingDefaultTimeoutSec
	if request.Timeout != nil {
		timeout = *request.Timeout
	}
	if timeout < 1 {
		return nil, apierr.Validation(fmt.Sprintf("value '%d' is too low, minimum is '1'", timeout))
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	now := s.now()
	entry := request.entry(containerKey(identity.CompanyID, request.ContainerID), identity.CompanyID, httpx.RealIP(req))
	entry.RegisterTime, entry.RegisterTimeout, entry.LastActivityTime = port.NewTime(now), timeout, port.NewTime(now)
	if err := store.Save(ctx, entry); err != nil {
		return nil, apierr.General(err.Error())
	}
	return nil, nil
}

func containerKey(company, containerID string) string {
	return redisstore.ContainerKey(company, containerID)
}

func (s *Service) unregisterContainer(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		ContainerID string `json:"container_id"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.ContainerID == "" {
		return nil, apierr.Validation("field is required!")
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	key := containerKey(identity.CompanyID, request.ContainerID)
	entry, err := store.Get(ctx, key)
	if err != nil {
		entry = nil
	}
	if entry != nil {
		if err := store.RemoveFromURL(ctx, entry.CompanyID, entry.EndpointURL, entry.Key); err != nil {
			return nil, apierr.General(err.Error())
		}
	}
	deleted, err := store.Delete(ctx, key)
	if err != nil {
		return nil, apierr.General(err.Error())
	}
	if deleted {
		return nil, nil
	}
	if !s.Settings.ServingAutoUnregister {
		return nil, apierr.ContainerNotRegistered("container", request.ContainerID)
	}
	return nil, nil
}

func (s *Service) statusReport(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		servingModel
		UptimeSec    *int               `json:"uptime_sec"`
		RequestsNum  *int               `json:"requests_num"`
		RequestsMin  *float64           `json:"requests_min"`
		LatencyMs    *int               `json:"latency_ms"`
		MachineStats *port.MachineStats `json:"machine_stats"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	if request.EndpointURL == nil || *request.EndpointURL == "" {
		return nil, apierr.Validation("Missing required field 'endpoint_url'")
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	key := containerKey(identity.CompanyID, request.ContainerID)
	now := s.now()
	ip := httpx.RealIP(req)
	existing, err := store.Get(ctx, key)
	if err != nil {
		existing = nil
	}
	registerTime, timeout := port.NewTime(now), s.Settings.ServingDefaultTimeoutSec
	if existing != nil {
		if ip == "" {
			ip = existing.IP
		}
		registerTime, timeout = existing.RegisterTime, existing.RegisterTimeout
	} else if !s.Settings.ServingAutoRegister {
		return nil, apierr.ContainerNotRegistered("container", request.ContainerID)
	}

	entry := request.entry(key, identity.CompanyID, ip)
	entry.UptimeSec, entry.RequestsNum, entry.RequestsMin = request.UptimeSec, request.RequestsNum, request.RequestsMin
	entry.LatencyMs, entry.MachineStats = request.LatencyMs, request.MachineStats
	entry.RegisterTime, entry.RegisterTimeout, entry.LastActivityTime = registerTime, timeout, port.NewTime(now)
	if err := store.Save(ctx, entry); err != nil {
		return nil, apierr.General(err.Error())
	}
	if s.Stats == nil {
		return nil, apierr.Internal("serving statistics storage is not configured")
	}
	if err := s.Stats.LogStats(ctx, entry); err != nil {
		return nil, apierr.General(err.Error())
	}
	return nil, nil
}

func (s *Service) getEndpoints(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	entries, err := store.All(ctx, identity.CompanyID)
	if err != nil {
		return nil, apierr.General(err.Error())
	}
	var urls []string
	groups := map[string][]*port.ServingContainer{}
	for _, entry := range entries {
		if entry.EndpointURL == nil {
			continue
		}
		url := *entry.EndpointURL
		if _, ok := groups[url]; !ok {
			urls = append(urls, url)
		}
		groups[url] = append(groups[url], entry)
	}
	endpoints := make([]map[string]any, 0, len(urls))
	for _, url := range urls {
		endpoints = append(endpoints, summary(groups[url]))
	}
	return map[string]any{"endpoints": endpoints}, nil
}

func summary(entries []*port.ServingContainer) map[string]any {
	var (
		uptime            *int
		requests          int
		reqMinSum, reqMin float64
		reqMinCount       int
		latencySum        float64
		latencyCount      int
		lastUpdate        *port.Time
	)
	for _, e := range entries {
		if e.UptimeSec != nil && (uptime == nil || *e.UptimeSec > *uptime) {
			value := *e.UptimeSec
			uptime = &value
		}
		if e.RequestsNum != nil {
			requests += *e.RequestsNum
		}
		if e.RequestsMin != nil {
			reqMinSum += *e.RequestsMin
			reqMinCount++
		}
		if e.LatencyMs != nil {
			latencySum += float64(*e.LatencyMs)
			latencyCount++
		}
		if lastUpdate == nil || e.LastActivityTime.After(lastUpdate.Time) {
			value := e.LastActivityTime
			lastUpdate = &value
		}
	}
	var requestsMin, latency any
	if reqMinCount > 0 {
		reqMin = math.RoundToEven(reqMinSum/float64(reqMinCount)*100) / 100
		requestsMin = reqMin
	}
	if latencyCount > 0 {
		latency = int(math.RoundToEven(latencySum / float64(latencyCount)))
	}
	first := entries[0]
	return map[string]any{
		"endpoint": first.EndpointName, "model": first.ModelName, "url": first.EndpointURL, "instances": len(entries),
		"uptime_sec": uptime, "requests": requests, "requests_min": requestsMin, "latency_ms": latency,
		"last_update": lastUpdate,
	}
}

func (s *Service) getLoadingInstances(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	entries, err := store.ForURL(ctx, identity.CompanyID, nil)
	if err != nil {
		return nil, apierr.General(err.Error())
	}
	now := s.now()
	instances := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		instances = append(instances, map[string]any{
			"id": e.ContainerID, "endpoint": e.EndpointName, "url": e.EndpointURL, "model": e.ModelName,
			"model_source": e.ModelSource, "model_version": e.ModelVersion, "preprocess_artifact": e.PreprocessArtifact,
			"input_type": e.InputType, "input_size": e.InputSize, "uptime_sec": e.UptimeSec,
			"age_sec": int(now.Sub(e.RegisterTime.Time).Seconds()), "last_update": e.LastActivityTime,
		})
	}
	return map[string]any{"instances": instances}, nil
}

func (s *Service) getEndpointDetails(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		EndpointURL string `json:"endpoint_url"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.EndpointURL == "" {
		return nil, apierr.Validation("field is required!")
	}
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	entries, err := store.ForURL(ctx, identity.CompanyID, &request.EndpointURL)
	if err != nil {
		return nil, apierr.General(err.Error())
	}
	if len(entries) == 0 {
		return nil, apierr.NoContainersForURL("url", request.EndpointURL)
	}
	var uptime *int
	lastUpdate := entries[0].LastActivityTime
	instances := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.UptimeSec != nil && (uptime == nil || *e.UptimeSec > *uptime) {
			value := *e.UptimeSec
			uptime = &value
		}
		if e.LastActivityTime.After(lastUpdate.Time) {
			lastUpdate = e.LastActivityTime
		}
		cpuCount, gpuCount := 0, 0
		if e.MachineStats != nil {
			cpuCount, gpuCount = len(e.MachineStats.CPUUsage), len(e.MachineStats.GPUUsage)
		}
		reference := e.Reference
		if reference == nil {
			reference = []port.ReferenceItem{}
		}
		instances = append(instances, map[string]any{
			"id": e.ContainerID, "uptime_sec": e.UptimeSec, "requests": e.RequestsNum, "requests_min": e.RequestsMin,
			"latency_ms": e.LatencyMs, "last_update": e.LastActivityTime, "reference": reference,
			"cpu_count": cpuCount, "gpu_count": gpuCount,
		})
	}
	first := entries[0]
	return map[string]any{
		"endpoint": first.EndpointName, "model": first.ModelName, "url": first.EndpointURL,
		"preprocess_artifact": first.PreprocessArtifact, "input_type": first.InputType, "input_size": first.InputSize,
		"model_source": first.ModelSource, "model_version": first.ModelVersion,
		"uptime_sec": uptime, "last_update": lastUpdate, "instances": instances,
	}, nil
}

var metricTypes = []string{
	"requests", "requests_min", "latency_ms", "cpu_count", "gpu_count", "cpu_util", "gpu_util", "ram_total",
	"ram_used", "ram_free", "gpu_ram_total", "gpu_ram_used", "gpu_ram_free", "network_rx", "network_tx",
}

func (s *Service) getMetricsHistory(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		FromDate       *float64 `json:"from_date"`
		ToDate         *float64 `json:"to_date"`
		Interval       *int     `json:"interval"`
		EndpointURL    string   `json:"endpoint_url"`
		MetricType     string   `json:"metric_type"`
		InstanceCharts *bool    `json:"instance_charts"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.FromDate == nil || request.ToDate == nil || request.Interval == nil || request.EndpointURL == "" {
		return nil, apierr.Validation("field is required!")
	}
	if *request.FromDate < 0 || *request.ToDate < 0 {
		return nil, apierr.Validation("value is too low, minimum is '0'")
	}
	if *request.Interval < 1 {
		return nil, apierr.Validation(fmt.Sprintf("value '%d' is too low, minimum is '1'", *request.Interval))
	}
	metric := request.MetricType
	if metric == "" {
		metric = "requests"
	}
	valid := false
	for _, candidate := range metricTypes {
		valid = valid || candidate == metric
	}
	if !valid {
		return nil, apierr.Validation(fmt.Sprintf("value '%s' is wrong, expected to be one of: %v", metric, metricTypes))
	}
	charts := request.InstanceCharts == nil || *request.InstanceCharts
	if s.Stats == nil {
		return nil, apierr.Internal("serving statistics storage is not configured")
	}
	result, err := s.Stats.EndpointMetrics(ctx, identity.CompanyID, port.MetricsHistoryRequest{
		FromDate: *request.FromDate, ToDate: *request.ToDate, Interval: *request.Interval,
		EndpointURL: request.EndpointURL, MetricType: metric, InstanceCharts: charts,
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
