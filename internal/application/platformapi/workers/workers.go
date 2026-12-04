// Package workers implements the workers.* endpoints.
package workers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/elasticstats"
	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	redisstore "github.com/clearml/clearml-server/internal/infrastructure/redis/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration { return model.Registration{Register: Register} }

// Service holds the worker use cases.
type Service struct {
	Settings settings.Settings
	Store    port.WorkerStore
	Dir      port.WorkerDirectory
	Stats    port.WorkerStatsStore
	Logger   *slog.Logger
	Now      func() time.Time
}

func Register(registry model.Registry, deps model.Dependencies) error {
	svc := &Service{Settings: settings.Load(deps.Config, nil), Logger: deps.Logger, Now: deps.Now}
	if deps.WorkersRedis != nil {
		svc.Store = redisstore.NewWorkerStore(deps.WorkersRedis, deps.Now)
	}
	if deps.Mongo != nil {
		backend := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		authClient := deps.AuthMongo
		if authClient == nil {
			authClient = deps.Mongo
		}
		auth := authClient.Database(mongostore.DatabaseName(deps.Config.Mongo.AuthURI, "auth"))
		svc.Dir = mongostore.NewWorkerDirectory(backend, auth)
	}
	if deps.WorkersElastic != nil {
		svc.Stats = elasticstats.New(deps.WorkersElastic, elasticstats.Options{
			WorkersMinChartIntervalSec: svc.Settings.WorkersMinChartIntervalSec, Now: deps.Now,
		}).Workers()
	}
	return svc.Register(registry)
}

// Register adds the workers endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	v1, v24 := model.Version{Major: 1}, model.Version{Major: 2, Minor: 4}
	endpoints := []struct {
		name    string
		version model.Version
		handler httpx.Func
	}{
		{"workers.get_all", v24, s.getAll},
		{"workers.get_count", v1, s.getCount},
		{"workers.register", v24, s.register},
		{"workers.unregister", v24, s.unregister},
		{"workers.status_report", v24, s.statusReport},
		{"workers.get_metric_keys", v24, s.getMetricKeys},
		{"workers.get_activity_report", v24, s.getActivityReport},
		{"workers.get_stats", v24, s.getStats},
	}
	for _, e := range endpoints {
		err := registry.Register(model.Endpoint{Name: e.name, MinVersion: e.version, Authorize: true, Handler: httpx.Handle(e.handler)})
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

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) deps() error {
	if s.Store == nil || s.Dir == nil {
		return apierr.Internal("worker storage is not configured")
	}
	return nil
}

func (s *Service) stats() (port.WorkerStatsStore, error) {
	if s.Stats == nil {
		return nil, apierr.Internal("worker statistics storage is not configured")
	}
	return s.Stats, nil
}

// listRequest is the filter shared by workers.get_all and workers.get_count.
type listRequest struct {
	LastSeen      *int     `json:"last_seen"`
	Tags          []string `json:"tags"`
	SystemTags    []string `json:"system_tags"`
	WorkerPattern string   `json:"worker_pattern"`
}

// all returns the company workers, optionally limited to those active in the last lastSeen seconds.
func (s *Service) all(ctx context.Context, company string, lastSeen int, r listRequest) ([]*port.Worker, error) {
	keys, err := s.Store.Keys(ctx, port.WorkerFilter{CompanyID: company, Tags: r.Tags, SystemTags: r.SystemTags, Pattern: r.WorkerPattern})
	var workers []*port.Worker
	if err == nil {
		workers, err = s.Store.GetMany(ctx, keys)
	}
	if err != nil {
		return nil, apierr.DataError("failed loading worker entries", "err", err.Error())
	}
	if lastSeen > 0 {
		ref := s.now().Add(-time.Duration(max(1, lastSeen)) * time.Second)
		filtered := make([]*port.Worker, 0, len(workers))
		for _, w := range workers {
			if !w.LastActivityTime.Before(ref) {
				filtered = append(filtered, w)
			}
		}
		workers = filtered
	}
	return workers, nil
}

type currentTask struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	RunningTime   *int   `json:"running_time,omitempty"`
	LastIteration *int   `json:"last_iteration,omitempty"`
}

type queueEntry struct {
	ID          string       `json:"id"`
	Name        string       `json:"name,omitempty"`
	DisplayName string       `json:"display_name,omitempty"`
	NextTask    *port.IDName `json:"next_task,omitempty"`
	NumTasks    *int         `json:"num_tasks,omitempty"`
}

type workerResponse struct {
	Key              string       `json:"key,omitempty"`
	ID               string       `json:"id"`
	User             *port.IDName `json:"user,omitempty"`
	Company          *port.IDName `json:"company,omitempty"`
	IP               string       `json:"ip,omitempty"`
	Task             *currentTask `json:"task,omitempty"`
	Project          *port.IDName `json:"project,omitempty"`
	Queue            *queueEntry  `json:"queue,omitempty"`
	Queues           []queueEntry `json:"queues"`
	RegisterTime     port.Time    `json:"register_time"`
	RegisterTimeout  int          `json:"register_timeout"`
	LastActivityTime port.Time    `json:"last_activity_time"`
	LastReportTime   *port.Time   `json:"last_report_time,omitempty"`
	Tags             []string     `json:"tags"`
	SystemTags       []string     `json:"system_tags"`
}

func (s *Service) getAll(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request listRequest
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	lastSeen := 3600
	if request.LastSeen != nil {
		lastSeen = *request.LastSeen
	}
	workers, err := s.all(ctx, identity.CompanyID, lastSeen, request)
	if err != nil {
		return nil, err
	}
	responses, err := s.project(ctx, workers)
	if err != nil {
		return nil, err
	}
	return map[string]any{"workers": responses}, nil
}

// project converts worker entries to response entries enriched with queue and task details.
func (s *Service) project(ctx context.Context, workers []*port.Worker) ([]workerResponse, error) {
	responses := make([]workerResponse, len(workers))
	taskIDs := map[string]struct{}{}
	queueIDs := map[string]struct{}{}
	var queueOrder []string
	for i, w := range workers {
		resp := workerResponse{
			Key: w.Key, ID: w.ID, User: w.User, Company: w.Company, IP: w.IP, Project: w.Project,
			RegisterTime: w.RegisterTime, RegisterTimeout: w.RegisterTimeout, LastActivityTime: w.LastActivityTime,
			LastReportTime: w.LastReportTime, Tags: nonNil(w.Tags), SystemTags: nonNil(w.SystemTags), Queues: []queueEntry{},
		}
		if w.Task != nil {
			resp.Task = &currentTask{ID: w.Task.ID, Name: w.Task.Name}
			taskIDs[w.Task.ID] = struct{}{}
		}
		seen := map[string]struct{}{}
		for _, id := range w.Queues {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			resp.Queues = append(resp.Queues, queueEntry{ID: id})
			if _, ok := queueIDs[id]; !ok {
				queueIDs[id] = struct{}{}
				queueOrder = append(queueOrder, id)
			}
		}
		if w.Queue != "" {
			for _, q := range resp.Queues {
				if q.ID == w.Queue {
					current := q
					resp.Queue = &current
					break
				}
			}
		}
		responses[i] = resp
	}

	queues := map[string]port.QueueInfo{}
	if len(queueOrder) > 0 {
		var err error
		if queues, err = s.Dir.Queues(ctx, queueOrder); err != nil {
			return nil, apierr.DataError(err.Error())
		}
		for _, info := range queues {
			if info.NextTaskID != "" {
				taskIDs[info.NextTaskID] = struct{}{}
			}
		}
	}
	tasks := map[string]port.TaskBrief{}
	if len(taskIDs) > 0 {
		ids := make([]string, 0, len(taskIDs))
		for id := range taskIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var err error
		if tasks, err = s.Dir.Tasks(ctx, ids); err != nil {
			return nil, apierr.DataError(err.Error())
		}
	}

	fill := func(entry *queueEntry) {
		info, ok := queues[entry.ID]
		if !ok {
			return
		}
		entry.Name, entry.DisplayName = info.Name, info.DisplayName
		numTasks := info.NumTasks
		entry.NumTasks = &numTasks
		if info.NextTaskID != "" {
			next := &port.IDName{ID: info.NextTaskID}
			if task, found := tasks[info.NextTaskID]; found {
				next.Name = task.Name
			}
			entry.NextTask = next
		}
	}
	for i := range responses {
		resp := &responses[i]
		if resp.Task != nil {
			if task, ok := tasks[resp.Task.ID]; ok {
				running, iteration := task.ActiveDuration*1000, task.LastIteration
				resp.Task.RunningTime, resp.Task.LastIteration = &running, &iteration
			}
		}
		if resp.Queue != nil {
			fill(resp.Queue)
		}
		for j := range resp.Queues {
			fill(&resp.Queues[j])
		}
	}
	return responses, nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (s *Service) getCount(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request listRequest
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	if request.LastSeen == nil || *request.LastSeen == 0 {
		keys, err := s.Store.Keys(ctx, port.WorkerFilter{
			CompanyID: identity.CompanyID, Tags: request.Tags, SystemTags: request.SystemTags, Pattern: request.WorkerPattern,
		})
		if err != nil {
			return nil, apierr.General(err.Error())
		}
		return map[string]any{"count": len(keys)}, nil
	}
	workers, err := s.all(ctx, identity.CompanyID, *request.LastSeen, request)
	if err != nil {
		return nil, err
	}
	return map[string]any{"count": len(workers)}, nil
}

type workerRequest struct {
	Worker     string   `json:"worker"`
	Tags       []string `json:"tags"`
	SystemTags []string `json:"system_tags"`
}

func (s *Service) register(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		workerRequest
		Timeout   *int     `json:"timeout"`
		Queues    []string `json:"queues"`
		Resources *struct {
			CPUUsage *float64 `json:"cpu_usage"`
			GPUUsage *float64 `json:"gpu_usage"`
		} `json:"resources"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.Worker == "" {
		return nil, apierr.Validation("field is required!")
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	timeout := s.Settings.WorkersDefaultTimeoutSec
	if request.Timeout != nil {
		timeout = *request.Timeout
	}
	if timeout == 0 {
		timeout = s.Settings.WorkersDefaultTimeout
	}
	if timeout <= 0 {
		return nil, apierr.WorkerRegistrationFailed("invalid timeout", "timeout", timeout, "worker", request.Worker)
	}
	var resources *port.WorkerResources
	if request.Resources != nil {
		resources = &port.WorkerResources{CPUUsage: request.Resources.CPUUsage, GPUUsage: request.Resources.GPUUsage}
	}
	_, err = s.registerWorker(ctx, identity, request.Worker, httpx.RealIP(req), request.Queues, timeout, request.Tags, request.SystemTags, resources)
	return nil, err
}

func (s *Service) registerWorker(ctx context.Context, identity *model.Identity, worker, ip string, queues []string, timeout int, tags, systemTags []string, resources *port.WorkerResources) (*port.Worker, error) {
	if timeout == 0 {
		timeout = s.Settings.WorkersDefaultTimeoutSec
	}
	company, userID := identity.CompanyID, identity.UserID
	user, err := s.Dir.User(ctx, company, userID)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	if user == nil {
		return nil, apierr.InvalidUserID("id", userID, "company", company)
	}
	comp, err := s.Dir.Company(ctx, company)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	if comp == nil {
		return nil, apierr.InvalidID("invalid company", "company", company)
	}
	if len(queues) > 0 {
		existing, err := s.Dir.ExistingQueueIDs(ctx, company, queues)
		if err != nil {
			return nil, apierr.DataError(err.Error())
		}
		if len(existing) < len(queues) {
			return nil, apierr.InvalidQueueID("ids", missing(queues, existing))
		}
		if resources != nil {
			if err := s.Dir.SetQueueResources(ctx, company, queues, *resources); err != nil {
				return nil, apierr.DataError(err.Error())
			}
		}
	}
	now := port.NewTime(s.now())
	entry := &port.Worker{
		Key: redisstore.WorkerKey(company, userID, worker), ID: worker, User: user, Company: comp, IP: ip,
		Queues: nonNil(queues), RegisterTime: now, RegisterTimeout: timeout, LastActivityTime: now,
		Tags: nonNil(tags), SystemTags: nonNil(systemTags),
	}
	if err := s.Store.Save(ctx, entry, comp.ID); err != nil {
		return nil, apierr.DataError(err.Error())
	}
	return entry, nil
}

func missing(requested, existing []string) []string {
	have := map[string]struct{}{}
	for _, id := range existing {
		have[id] = struct{}{}
	}
	seen := map[string]struct{}{}
	var out []string
	for _, id := range requested {
		if _, ok := have[id]; ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *Service) unregister(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request workerRequest
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.Worker == "" {
		return nil, apierr.Validation("field is required!")
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	deleted, err := s.Store.Delete(ctx, redisstore.WorkerKey(identity.CompanyID, identity.UserID, request.Worker))
	if err != nil {
		return nil, apierr.General(err.Error())
	}
	if !deleted && !s.Settings.WorkersAutoUnregister {
		return nil, apierr.WorkerNotRegistered("worker", request.Worker)
	}
	return nil, nil
}

// worker loads the registered worker, auto-registering it when allowed.
func (s *Service) worker(ctx context.Context, identity *model.Identity, workerID string) (*port.Worker, error) {
	key := redisstore.WorkerKey(identity.CompanyID, identity.UserID, workerID)
	entry, err := s.Store.Get(ctx, key)
	if err != nil {
		s.logger().Error("failed parsing worker entry", "error", err)
		return nil, apierr.DataError("Failed parsing worker entry", "err", err.Error())
	}
	if entry != nil {
		if entry.Key == "" {
			entry.Key = key
			s.save(ctx, entry, identity.CompanyID)
		}
		return entry, nil
	}
	if s.Settings.WorkersAutoRegister {
		registered, err := s.registerWorker(ctx, identity, workerID, "", nil, 0, nil, nil, nil)
		if err == nil {
			return registered, nil
		}
		s.logger().Error("failed auto registration", "worker", workerID, "company", identity.CompanyID)
	}
	return nil, apierr.InvalidWorkerID("worker", workerID)
}

func (s *Service) save(ctx context.Context, entry *port.Worker, company string) {
	if err := s.Store.Save(ctx, entry, company); err != nil {
		s.logger().Error("failed saving worker entry", "error", err)
	}
}

func (s *Service) statusReport(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		workerRequest
		Task         string             `json:"task"`
		Queue        string             `json:"queue"`
		Queues       []string           `json:"queues"`
		Timestamp    *int64             `json:"timestamp"`
		MachineStats *port.MachineStats `json:"machine_stats"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.Worker == "" || request.Timestamp == nil {
		return nil, apierr.Validation("field is required!")
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	entry, err := s.worker(ctx, identity, request.Worker)
	if err != nil {
		return nil, err
	}
	defer s.save(ctx, entry, identity.CompanyID)

	if err := s.applyReport(ctx, identity, entry, httpx.RealIP(req), request.Tags, request.SystemTags, request.Task, request.Queue, request.Queues, *request.Timestamp, request.MachineStats); err != nil {
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) {
			return nil, err
		}
		s.logger().Error("failed processing worker status report", "error", err)
		return nil, apierr.DataError("Failed processing worker status report", "err", err.Error())
	}
	return nil, nil
}

func (s *Service) applyReport(ctx context.Context, identity *model.Identity, entry *port.Worker, ip string, tags, systemTags []string, task, queue string, queues []string, timestamp int64, stats *port.MachineStats) error {
	entry.IP = ip
	if tags != nil {
		entry.Tags = tags
	}
	if systemTags != nil {
		entry.SystemTags = systemTags
	}
	if stats != nil {
		store, err := s.stats()
		if err != nil {
			return err
		}
		if _, err := store.LogStats(ctx, identity.CompanyID, entry.ID, timestamp, task, *stats); err != nil {
			return err
		}
	}
	now := s.now()
	entry.LastActivityTime = port.NewTime(now)
	entry.Queue = queue
	if len(queues) > 0 {
		entry.Queues = queues
	}
	if task == "" {
		entry.Task, entry.Project = nil, nil
	} else {
		brief, err := s.Dir.TouchTask(ctx, identity.CompanyID, task, entry.ID, identity.UserID, now)
		if err != nil {
			return err
		}
		if brief == nil {
			return apierr.InvalidTaskID("id", task, "company", identity.CompanyID)
		}
		entry.Task = &port.IDName{ID: brief.ID, Name: brief.Name}
		entry.Project = nil
		if brief.Project != "" {
			project, err := s.Dir.ProjectName(ctx, brief.Project)
			if err != nil {
				return err
			}
			entry.Project = project
		}
	}
	reported := port.NewTime(now)
	entry.LastReportTime = &reported
	return nil
}

func (s *Service) getMetricKeys(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		WorkerIDs []string `json:"worker_ids"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	store, err := s.stats()
	if err != nil {
		return nil, err
	}
	categories, err := store.MetricKeys(ctx, identity.CompanyID, request.WorkerIDs)
	if err != nil {
		return nil, wrapStats(err)
	}
	if categories == nil {
		categories = []port.MetricCategory{}
	}
	return map[string]any{"categories": categories}, nil
}

// wrapStats keeps API errors and reports other statistics failures as general server errors.
func wrapStats(err error) error {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		return err
	}
	return apierr.General(err.Error())
}

type statsRange struct {
	WorkerIDs []string `json:"worker_ids"`
	FromDate  *float64 `json:"from_date"`
	ToDate    *float64 `json:"to_date"`
	Interval  *int     `json:"interval"`
}

func (r statsRange) validate() error {
	if r.FromDate == nil || r.ToDate == nil || r.Interval == nil {
		return apierr.Validation("field is required!")
	}
	if *r.FromDate < 0 || *r.ToDate < 0 {
		return apierr.Validation("value is too low, minimum is '0'")
	}
	if *r.Interval < 1 {
		return apierr.Validation(fmt.Sprintf("value '%d' is too low, minimum is '1'", *r.Interval))
	}
	if *r.FromDate >= *r.ToDate {
		return apierr.FieldsValue("from_date must be less than to_date")
	}
	return nil
}

type activitySeries struct {
	Dates  []int64 `json:"dates"`
	Counts []int   `json:"counts"`
}

func (s *Service) getActivityReport(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request statsRange
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	store, err := s.stats()
	if err != nil {
		return nil, err
	}
	interval := max(*request.Interval, s.Settings.WorkersMinChartIntervalSec)
	series := func(activeOnly bool) (activitySeries, error) {
		points, err := store.ActivityReport(ctx, identity.CompanyID, *request.FromDate, *request.ToDate, interval, activeOnly)
		if err != nil {
			return activitySeries{}, wrapStats(err)
		}
		out := activitySeries{Dates: []int64{}, Counts: []int{}}
		for _, p := range points {
			out.Dates, out.Counts = append(out.Dates, p.Date), append(out.Counts, p.Count)
		}
		return out, nil
	}
	total, err := series(false)
	if err != nil {
		return nil, err
	}
	active, err := series(true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"total": total, "active": active}, nil
}

type aggregationStats struct {
	Aggregation    string                `json:"aggregation"`
	Dates          []int64               `json:"dates"`
	Values         []float64             `json:"values"`
	ResourceSeries []port.ResourceSeries `json:"resource_series"`
}

type metricStats struct {
	Metric string             `json:"metric"`
	Stats  []aggregationStats `json:"stats"`
}

type workerStatistics struct {
	Worker  string        `json:"worker"`
	Metrics []metricStats `json:"metrics"`
}

func (s *Service) getStats(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		statsRange
		Items []struct {
			Key         string `json:"key"`
			Aggregation string `json:"aggregation"`
		} `json:"items"`
		SplitByResource bool `json:"split_by_resource"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if len(request.Items) == 0 {
		return nil, apierr.Validation("items: length must be at least 1")
	}
	items := make([]port.StatItem, len(request.Items))
	for i, item := range request.Items {
		if item.Key == "" {
			return nil, apierr.Validation("field is required!")
		}
		switch item.Aggregation {
		case "":
			item.Aggregation = "avg"
		case "avg", "min", "max":
		default:
			return nil, apierr.Validation(fmt.Sprintf("value '%s' is wrong, expected to be one of: avg, min, max", item.Aggregation))
		}
		items[i] = port.StatItem{Key: item.Key, Aggregation: item.Aggregation}
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	store, err := s.stats()
	if err != nil {
		return nil, err
	}
	statsReq := port.StatsRequest{
		WorkerIDs: request.WorkerIDs, FromDate: *request.FromDate, ToDate: *request.ToDate,
		Interval: max(*request.Interval, s.Settings.WorkersMinChartIntervalSec), SplitByResource: request.SplitByResource,
	}

	results := make([][]port.WorkerItemStats, len(items))
	errs := make([]error, len(items))
	limit := max(1, s.Settings.WorkersMaxMetricsConcurrency)
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i], errs[i] = store.ItemStats(ctx, identity.CompanyID, statsReq, items[i])
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, wrapStats(err)
		}
	}
	return map[string]any{"workers": mergeStats(results)}, nil
}

// mergeStats groups the per item series by worker, metric and aggregation keeping first-seen order.
func mergeStats(results [][]port.WorkerItemStats) []workerStatistics {
	workers := []workerStatistics{}
	workerIdx := map[string]int{}
	for _, item := range results {
		for _, series := range item {
			wi, ok := workerIdx[series.Worker]
			if !ok {
				wi = len(workers)
				workerIdx[series.Worker] = wi
				workers = append(workers, workerStatistics{Worker: series.Worker, Metrics: []metricStats{}})
			}
			worker := &workers[wi]
			mi := -1
			for i, m := range worker.Metrics {
				if m.Metric == series.Metric {
					mi = i
				}
			}
			if mi < 0 {
				mi = len(worker.Metrics)
				worker.Metrics = append(worker.Metrics, metricStats{Metric: series.Metric, Stats: []aggregationStats{}})
			}
			metric := &worker.Metrics[mi]
			agg := aggregationStats{
				Aggregation: series.Aggregation, Dates: series.Dates, Values: series.Values, ResourceSeries: series.ResourceSeries,
			}
			if agg.ResourceSeries == nil {
				agg.ResourceSeries = []port.ResourceSeries{}
			}
			replaced := false
			for i := range metric.Stats {
				if metric.Stats[i].Aggregation == series.Aggregation {
					metric.Stats[i], replaced = agg, true
				}
			}
			if !replaced {
				metric.Stats = append(metric.Stats, agg)
			}
		}
	}
	return workers
}
