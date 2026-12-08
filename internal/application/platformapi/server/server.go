// Package server implements the server.get_stats, server.config, server.endpoints and server.info endpoints.
package server

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// ResourceSampler reports the server resource usage since the previous call.
type ResourceSampler interface {
	Stats() map[string]any
}

// Service holds the server use cases.
type Service struct {
	Settings settings.Settings
	Repo     port.ServerRepository
	Sampler  ResourceSampler
	Now      func() time.Time

	registry model.Registry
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
	if s.Repo == nil {
		return nil, apierr.InternalError.New("statistics storage is not configured")
	}
	company := identity.CompanyID
	users, err := s.Repo.UserCount(ctx, company)
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	uuid, err := s.Repo.ServerUUID(ctx)
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	stats, found, err := s.Repo.ExperimentStats(ctx, company)
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	experiments := map[string]any{}
	if found {
		experiments = experimentsDict(stats)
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
			"users":       map[string]any{"count": users},
			"resources":   s.sample(),
			"experiments": experiments,
		},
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
	for part := range strings.SplitSeq(request.Path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, apierr.GeneralError.New(fmt.Sprintf("Unable to find value for key '%s'", request.Path))
		}
		current, ok = m[part]
		if !ok {
			return nil, apierr.GeneralError.New(fmt.Sprintf("Unable to find value for key '%s'", request.Path))
		}
	}
	section, ok := current.(map[string]any)
	if !ok {
		return nil, apierr.GeneralError.New(fmt.Sprintf("Value for key '%s' is not a dictionary", request.Path))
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
			return nil, apierr.DataError.New(err.Error())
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
	if configured, err := model.ParseVersion(s.Settings.APIServer.MaxVersion); err == nil {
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
		return nil, apierr.InternalError.New("statistics storage is not configured")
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
			return nil, apierr.DataError.New(err.Error())
		}
	} else {
		option, err = s.Repo.SetStatsOption(ctx, identity.CompanyID, port.StatsOption{
			Enabled:        *request.Enabled,
			EnabledVersion: s.Settings.Version,
			EnabledUser:    identity.UserID,
		})
		if err != nil {
			return nil, apierr.InternalError.New(fmt.Sprintf("Failed setting report_stats to %v", *request.Enabled))
		}
	}
	var enabledTime any
	if option.EnabledTime != nil {
		enabledTime = naiveISO(*option.EnabledTime)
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

// naiveISO renders the time like Python's isoformat() of the naive datetime that to_mongo() returns.
func naiveISO(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05")
	}
	return t.Format("2006-01-02T15:04:05.000000")
}
