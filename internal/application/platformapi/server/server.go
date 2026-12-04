// Package server implements the server.get_stats, server.config, server.endpoints and server.info endpoints.
package server

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/elasticstats"
	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration { return model.Registration{Register: Register} }

// ResourceSampler reports the server resource usage since the previous call.
type ResourceSampler interface {
	Stats() map[string]any
}

// Service holds the server use cases.
type Service struct {
	Settings settings.Settings
	Repo     port.ServerRepository
	Agents   port.AgentStatsStore
	Sampler  ResourceSampler
	Now      func() time.Time

	registry model.Registry
}

func Register(registry model.Registry, deps model.Dependencies) error {
	svc := &Service{Settings: settings.Load(deps.Config, nil), Now: deps.Now, Sampler: NewProcSampler()}
	if deps.Mongo != nil {
		backend := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		authClient := deps.AuthMongo
		if authClient == nil {
			authClient = deps.Mongo
		}
		auth := authClient.Database(mongostore.DatabaseName(deps.Config.Mongo.AuthURI, "auth"))
		svc.Repo = mongostore.NewServerRepository(backend, auth)
	}
	if deps.WorkersElastic != nil {
		svc.Agents = elasticstats.New(deps.WorkersElastic, elasticstats.Options{Now: deps.Now}).Agents()
	}
	return svc.Register(registry)
}

// Register adds the server endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	s.registry = registry
	internal := func(name string, handler httpx.Func, roles []string) model.Endpoint {
		return model.Endpoint{
			Name: name, MinVersion: model.Version{Major: 1}, Authorize: true, Internal: true,
			AllowedRoles: roles, Handler: httpx.Handle(handler),
		}
	}
	system := []string{"root", "system"}
	endpoints := []model.Endpoint{
		internal("server.get_stats", s.getStats, system),
		internal("server.config", s.getConfig, system),
		internal("server.endpoints", s.getEndpoints, system),
		internal("server.info", s.info, nil),
	}
	info28 := internal("server.info", s.info28, nil)
	info28.MinVersion = model.Version{Major: 2, Minor: 8}
	info212 := internal("server.info", s.info212, nil)
	info212.MinVersion = model.Version{Major: 2, Minor: 12}
	statsOption := model.Endpoint{
		Name: "server.report_stats_option", MinVersion: model.Version{Major: 2, Minor: 4},
		Authorize: true, Handler: httpx.Handle(s.reportStatsOption),
	}
	endpoints = append(endpoints, info28, info212, statsOption)
	for _, endpoint := range endpoints {
		if err := registry.Register(endpoint); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) getStats(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	if s.Repo == nil || s.Agents == nil {
		return nil, apierr.Internal("statistics storage is not configured")
	}
	company := identity.CompanyID
	queues, err := s.Repo.QueueCount(ctx, company)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	users, err := s.Repo.UserCount(ctx, company)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	uuid, err := s.Repo.ServerUUID(ctx)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	overall, order, err := s.Repo.ExperimentStats(ctx, company, nil)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	experiments := map[string]any{}
	if len(order) > 0 {
		experiments = experimentsDict(overall[order[0]])
	}
	agents, err := s.agents(ctx, company)
	if err != nil {
		return nil, err
	}
	var serverUUID any
	if uuid != "" {
		serverUUID = uuid
	}
	return map[string]any{
		"time":       port.NewTime(s.now()),
		"company_id": company,
		"server": map[string]any{
			"version":     s.Settings.Version,
			"deployment":  s.Settings.DeploymentType,
			"uuid":        serverUUID,
			"queues":      map[string]any{"count": queues},
			"users":       map[string]any{"count": users},
			"resources":   s.sample(),
			"experiments": experiments,
		},
		"agents": agents,
	}, nil
}

func (s *Service) sample() map[string]any {
	if s.Sampler == nil {
		return map[string]any{}
	}
	return s.Sampler.Stats()
}

func experimentsDict(stats port.ExperimentStats) map[string]any {
	return map[string]any{
		"count":            stats.Count,
		"avg_run_time_sec": stats.AvgRunTimeSec,
		"avg_iterations":   stats.AvgIterations,
	}
}

// agents merges the resource statistics with the experiment statistics of the recently active workers.
func (s *Service) agents(ctx context.Context, company string) ([]map[string]any, error) {
	interval := s.Settings.ReportInterval().Seconds()
	resources, err := s.Agents.ResourceStats(ctx, company, interval)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	byAgent := map[string]map[string]any{}
	var order []string
	for _, agent := range resources {
		byAgent[agent.ID] = map[string]any{"resources": agent.Data}
		order = append(order, agent.ID)
	}

	now := s.now().Unix()
	threshold := int64(time.Duration(s.Settings.AgentRelevantThresholdDays) * 24 * time.Hour / time.Second)
	active, err := s.Agents.ActiveWorkers(ctx, company, now-threshold, now)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	if len(active) > 0 {
		ids := make([]string, len(active))
		for i, worker := range active {
			ids[i] = worker.ID
		}
		stats, _, err := s.Repo.ExperimentStats(ctx, company, ids)
		if err != nil {
			return nil, apierr.DataError(err.Error())
		}
		for _, worker := range active {
			stat, ok := stats[worker.ID]
			if !ok {
				continue
			}
			experiments := map[string]any{}
			for key, value := range worker.Data {
				experiments[key] = value
			}
			for key, value := range experimentsDict(stat) {
				experiments[key] = value
			}
			if _, exists := byAgent[worker.ID]; !exists {
				byAgent[worker.ID] = map[string]any{}
				order = append(order, worker.ID)
			}
			byAgent[worker.ID]["experiments"] = experiments
		}
	}

	result := make([]map[string]any, 0, len(order))
	for _, id := range order {
		entry := map[string]any{"uuid": id}
		for key, value := range byAgent[id] {
			entry[key] = value
		}
		result = append(result, entry)
	}
	return result, nil
}

func (s *Service) getConfig(_ context.Context, req *model.Request) (any, error) {
	var request struct {
		Path string `json:"path"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	tree := s.Settings.ConfigTree()
	delete(tree, "secure")
	if request.Path == "" {
		return tree, nil
	}
	var current any = tree
	for _, part := range strings.Split(request.Path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, apierr.General(fmt.Sprintf("Unable to find value for key '%s'", request.Path))
		}
		current, ok = m[part]
		if !ok {
			return nil, apierr.General(fmt.Sprintf("Unable to find value for key '%s'", request.Path))
		}
	}
	section, ok := current.(map[string]any)
	if !ok {
		return nil, apierr.General(fmt.Sprintf("Value for key '%s' is not a dictionary", request.Path))
	}
	return section, nil
}

type endpointSummary struct {
	MinVersion        string `json:"min_version"`
	RequiredFields    any    `json:"required_fields"`
	RequestDataModel  any    `json:"request_data_model"`
	ResponseDataModel any    `json:"response_data_model"`
}

func (s *Service) getEndpoints(_ context.Context, _ *model.Request) (any, error) {
	summary := map[string][]endpointSummary{}
	for _, endpoint := range s.registry.List() {
		summary[endpoint.Name] = append(summary[endpoint.Name], endpointSummary{MinVersion: endpoint.MinVersion.String()})
	}
	// The Python reference registers most endpoints at min_version 1.0 even
	// when their schema file carries a newer version. Report the reference
	// registration table so clients see the same version negotiation.
	if provider, ok := s.registry.(interface {
		CompatEndpoints() map[string][]model.Version
	}); ok {
		for name, versions := range provider.CompatEndpoints() {
			list := make([]endpointSummary, 0, len(versions))
			for _, v := range versions {
				list = append(list, endpointSummary{MinVersion: v.String()})
			}
			summary[name] = list
		}
	}
	for name := range summary {
		list := summary[name]
		sort.SliceStable(list, func(i, j int) bool { return versionLess(list[j].MinVersion, list[i].MinVersion) })
	}
	return map[string]any{"endpoints": summary, "models": map[string]any{}}, nil
}

func versionLess(a, b string) bool {
	va, errA := model.ParseVersion(a)
	vb, errB := model.ParseVersion(b)
	if errA != nil || errB != nil {
		return a < b
	}
	return va.Compare(vb) < 0
}

func (s *Service) baseInfo() map[string]any {
	return map[string]any{"version": s.Settings.Version, "build": s.Settings.Build, "commit": s.Settings.Commit}
}

func (s *Service) info(_ context.Context, _ *model.Request) (any, error) {
	return s.baseInfo(), nil
}

func (s *Service) info28(ctx context.Context, _ *model.Request) (any, error) {
	data := s.baseInfo()
	data["uid"] = nil
	if s.Repo != nil {
		uuid, err := s.Repo.ServerUUID(ctx)
		if err != nil {
			return nil, apierr.DataError(err.Error())
		}
		if uuid != "" {
			data["uid"] = uuid
		}
	}
	return data, nil
}

func (s *Service) info212(ctx context.Context, req *model.Request) (any, error) {
	res, err := s.info(ctx, req)
	if err != nil {
		return nil, err
	}
	data := res.(map[string]any)
	data["api_version"] = s.maxEndpointVersion().String()
	return data, nil
}

func (s *Service) maxEndpointVersion() model.Version {
	if configured, err := model.ParseVersion(s.Settings.Config.APIServer.MaxVersion); err == nil {
		return configured
	}
	var highest model.Version
	for _, endpoint := range s.registry.List() {
		if endpoint.MinVersion.Compare(highest) > 0 {
			highest = endpoint.MinVersion
		}
	}
	return highest
}
func (s *Service) reportStatsOption(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	if !s.Settings.StatisticsSupported {
		return map[string]any{"supported": false}, nil
	}
	if s.Repo == nil {
		return nil, apierr.Internal("statistics storage is not configured")
	}
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	option := port.StatsOption{}
	if request.Enabled == nil {
		option, err = s.Repo.StatsOption(ctx, identity.CompanyID)
		if err != nil {
			return nil, apierr.DataError(err.Error())
		}
	} else {
		now := s.now()
		option = port.StatsOption{
			Enabled:        *request.Enabled,
			EnabledTime:    &now,
			EnabledVersion: s.Settings.Version,
			EnabledUser:    identity.UserID,
		}
		if err := s.Repo.SetStatsOption(ctx, identity.CompanyID, option); err != nil {
			return nil, apierr.Internal(fmt.Sprintf("Failed setting report_stats to %v", *request.Enabled))
		}
	}
	var enabledTime any
	if option.EnabledTime != nil {
		enabledTime = port.NewTime(*option.EnabledTime)
	}
	var enabledVersion any
	if option.EnabledVersion != "" {
		enabledVersion = option.EnabledVersion
	}
	var enabledUser any
	if option.EnabledUser != "" {
		enabledUser = option.EnabledUser
	}
	out := map[string]any{
		"supported":       true,
		"enabled":         option.Enabled,
		"current_version": s.Settings.Version,
	}
	if enabledTime != nil {
		out["enabled_time"] = enabledTime
	}
	if enabledVersion != nil {
		out["enabled_version"] = enabledVersion
	}
	if enabledUser != nil {
		out["enabled_user"] = enabledUser
	}
	return out, nil
}
