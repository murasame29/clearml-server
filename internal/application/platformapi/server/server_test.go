package server

import (
	"context"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type fakeRepo struct {
	uuid        string
	experiments map[string]port.ExperimentStats
	requested   [][]string
}

func (f *fakeRepo) ServerUUID(context.Context) (string, error)        { return f.uuid, nil }
func (f *fakeRepo) QueueCount(context.Context, string) (int64, error) { return 3, nil }
func (f *fakeRepo) UserCount(context.Context, string) (int64, error)  { return 5, nil }

func (f *fakeRepo) ExperimentStats(_ context.Context, _ string, workers []string) (map[string]port.ExperimentStats, []string, error) {
	f.requested = append(f.requested, workers)
	if len(workers) == 0 {
		return map[string]port.ExperimentStats{"": f.experiments[""]}, []string{""}, nil
	}
	out := map[string]port.ExperimentStats{}
	var order []string
	for _, w := range workers {
		if stat, ok := f.experiments[w]; ok {
			out[w] = stat
			order = append(order, w)
		}
	}
	return out, order, nil
}

func (f *fakeRepo) StatsOption(context.Context, string) (port.StatsOption, error) {
	return port.StatsOption{}, nil
}

func (f *fakeRepo) SetStatsOption(_ context.Context, _ string, option port.StatsOption) (port.StatsOption, error) {
	stamped := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	option.EnabledTime = &stamped
	return option, nil
}

type fakeAgents struct {
	resources []port.AgentStats
	active    []port.AgentStats
	from, to  int64
}

func (f *fakeAgents) ResourceStats(context.Context, string, float64) ([]port.AgentStats, error) {
	return f.resources, nil
}

func (f *fakeAgents) ActiveWorkers(_ context.Context, _ string, from, to int64) ([]port.AgentStats, error) {
	f.from, f.to = from, to
	return f.active, nil
}

type fakeSampler struct{}

func (fakeSampler) Stats() map[string]any { return map[string]any{"num_cores": 4} }

func newHarness(t *testing.T) (*Service, model.Registry, *fakeRepo, *fakeAgents) {
	t.Helper()
	repo := &fakeRepo{uuid: "uuid-1", experiments: map[string]port.ExperimentStats{}}
	agents := &fakeAgents{}
	cfg := settings.Load(settings.APIServer{}, func(k string) string {
		return map[string]string{"CLEARML_SERVER_VERSION": "9.9.9-test", "CLEARML_SERVER_BUILD": "b1", "CLEARML_SERVER_COMMIT": "c1"}[k]
	})
	svc := &Service{Settings: cfg, Repo: repo, Agents: agents, Sampler: fakeSampler{}, Now: func() time.Time { return fixedNow }}
	return svc, testutil.NewRegistry(t, svc.Register), repo, agents
}

func call(t *testing.T, reg model.Registry, name string, version model.Version, data map[string]any) *model.Response {
	t.Helper()
	return testutil.Call(t, reg, name, version, &model.Request{Data: data})
}

func TestInfoVersions(t *testing.T) {
	_, reg, _, _ := newHarness(t)
	tests := []struct {
		version model.Version
		keys    []string
	}{
		{model.Version{Major: 2, Minor: 1}, []string{"version", "build", "commit"}},
		{model.Version{Major: 2, Minor: 8}, []string{"version", "build", "commit", "uid"}},
		{model.Version{Major: 2, Minor: 12}, []string{"version", "build", "commit", "api_version"}},
	}
	for _, tt := range tests {
		t.Run(tt.version.String(), func(t *testing.T) {
			data := testutil.Data(t, call(t, reg, "server.info", tt.version, nil))
			if len(data) != len(tt.keys) {
				t.Fatalf("data %v, want keys %v", data, tt.keys)
			}
			for _, key := range tt.keys {
				if _, ok := data[key]; !ok {
					t.Fatalf("missing %s in %v", key, data)
				}
			}
			if data["version"] != "9.9.9-test" || data["build"] != "b1" || data["commit"] != "c1" {
				t.Fatalf("data %v", data)
			}
		})
	}
	data := testutil.Data(t, call(t, reg, "server.info", model.Version{Major: 2, Minor: 12}, nil))
	if data["api_version"] != "2.12" {
		t.Fatalf("data %v", data)
	}
	if _, ok := data["uid"]; ok {
		t.Fatalf("2.12 must not include uid: %v", data)
	}
}

func TestInfoUIDIsNullWithoutServerUUID(t *testing.T) {
	_, reg, repo, _ := newHarness(t)
	repo.uuid = ""
	data := testutil.Data(t, call(t, reg, "server.info", model.Version{Major: 2, Minor: 8}, nil))
	if v, ok := data["uid"]; !ok || v != nil {
		t.Fatalf("uid must be present and null: %v", data)
	}
}

func TestEndpointsSummaryListsVersionsDescending(t *testing.T) {
	_, reg, _, _ := newHarness(t)
	data := testutil.Data(t, call(t, reg, "server.endpoints", model.Version{Major: 2, Minor: 1}, nil))
	if len(data["models"].(map[string]any)) != 0 {
		t.Fatalf("models %v", data["models"])
	}
	versions := data["endpoints"].(map[string]any)["server.info"].([]any)
	var got []string
	for _, v := range versions {
		item := v.(map[string]any)
		got = append(got, item["min_version"].(string))
		if _, ok := item["required_fields"]; !ok {
			t.Fatalf("missing required_fields: %v", item)
		}
	}
	if len(got) != 3 || got[0] != "2.12" || got[1] != "2.8" || got[2] != "1.0" {
		t.Fatalf("versions %v", got)
	}
}

func TestConfig(t *testing.T) {
	_, reg, _, _ := newHarness(t)
	all := testutil.Data(t, call(t, reg, "server.config", model.Version{Major: 2, Minor: 1}, nil))
	if _, ok := all["secure"]; ok {
		t.Fatal("secure section must not be exposed")
	}
	section := testutil.Data(t, call(t, reg, "server.config", model.Version{Major: 2, Minor: 1}, map[string]any{"path": "apiserver.workers"}))
	if section["auto_register"] != true || section["default_timeout"] != float64(600) {
		t.Fatalf("section %v", section)
	}
	tests := []struct {
		name string
		path string
	}{{"missing", "apiserver.nothing"}, {"not a dictionary", "apiserver.workers.auto_register"}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := call(t, reg, "server.config", model.Version{Major: 2, Minor: 1}, map[string]any{"path": tt.path})
			if resp.Code != 500 {
				t.Fatalf("code=%d", resp.Code)
			}
		})
	}
}

func TestGetStats(t *testing.T) {
	_, reg, repo, agents := newHarness(t)
	avgRun, avgIter := 120.0, 30.0
	repo.experiments = map[string]port.ExperimentStats{
		"":   {Count: 10, AvgRunTimeSec: &avgRun, AvgIterations: &avgIter},
		"w1": {Count: 4, AvgRunTimeSec: &avgRun},
		"w2": {Count: 1},
	}
	agents.resources = []port.AgentStats{{ID: "w1", Data: map[string]any{"num_cores": 8}}, {ID: "w3", Data: map[string]any{"num_cores": 2}}}
	agents.active = []port.AgentStats{{ID: "w1", Data: map[string]any{"last_activity_time": 1700000000}}, {ID: "w2", Data: map[string]any{"last_activity_time": 1}}}

	resp := call(t, reg, "server.get_stats", model.Version{Major: 2, Minor: 1}, nil)
	if resp.Code != 200 {
		t.Fatalf("code=%d msg=%q", resp.Code, resp.Message)
	}
	data := testutil.Data(t, resp)
	srv := data["server"].(map[string]any)
	experiments := srv["experiments"].(map[string]any)
	if data["company_id"] != "company-1" || data["time"] != "2024-05-06T07:08:09+00:00" || srv["version"] != "9.9.9-test" || srv["uuid"] != "uuid-1" {
		t.Fatalf("data %v", data)
	}
	if srv["queues"].(map[string]any)["count"] != float64(3) || srv["users"].(map[string]any)["count"] != float64(5) || srv["resources"].(map[string]any)["num_cores"] != float64(4) {
		t.Fatalf("server %v", srv)
	}
	if experiments["count"] != float64(10) || experiments["avg_run_time_sec"] != 120.0 || experiments["avg_iterations"] != 30.0 {
		t.Fatalf("experiments %v", experiments)
	}

	list := data["agents"].([]any)
	byID := map[string]map[string]any{}
	var order []string
	for _, a := range list {
		agent := a.(map[string]any)
		id := agent["uuid"].(string)
		byID[id] = agent
		order = append(order, id)
	}
	if len(order) != 3 || order[0] != "w1" || order[1] != "w3" || order[2] != "w2" {
		t.Fatalf("agent order %v", order)
	}
	w1 := byID["w1"]["experiments"].(map[string]any)
	if byID["w1"]["resources"] == nil || w1["count"] != float64(4) || w1["last_activity_time"] != float64(1700000000) {
		t.Fatalf("w1 %v", byID["w1"])
	}
	if byID["w3"]["experiments"] != nil || byID["w2"]["resources"] != nil || byID["w2"]["experiments"] == nil {
		t.Fatalf("w2/w3 %v %v", byID["w2"], byID["w3"])
	}
	if want := int64(30 * 24 * 3600); agents.to-agents.from != want || agents.to != fixedNow.Unix() {
		t.Fatalf("active worker window %d..%d", agents.from, agents.to)
	}
}

func TestEndpointsAreInternalWithRoles(t *testing.T) {
	_, reg, _, _ := newHarness(t)
	for _, name := range []string{"server.get_stats", "server.config", "server.endpoints"} {
		endpoint, ok := reg.Resolve(name, testutil.Latest)
		if !ok || !endpoint.Internal || !endpoint.Authorize || len(endpoint.AllowedRoles) != 2 {
			t.Errorf("%s: %+v", name, endpoint)
		}
	}
	info, _ := reg.Resolve("server.info", testutil.Latest)
	if len(info.AllowedRoles) != 0 || !info.Internal {
		t.Errorf("server.info: %+v", info)
	}
}

func TestRegisterWithoutDependencies(t *testing.T) {
	reg := registry.New()
	if err := (&Service{Settings: settings.Defaults(settings.APIServer{}), Sampler: NewProcSampler()}).Register(reg); err != nil {
		t.Fatal(err)
	}
	resp := testutil.Call(t, reg, "server.get_stats", testutil.Latest, nil)
	if resp.Code != 500 || resp.Subcode != 1 {
		t.Fatalf("got (%d,%d)", resp.Code, resp.Subcode)
	}
	if info := testutil.Data(t, testutil.Call(t, reg, "server.info", model.Version{Major: 2, Minor: 1}, nil)); info["version"] == "" {
		t.Fatalf("info %v", info)
	}
}

func TestProcSamplerReportsCoresAndUsage(t *testing.T) {
	sampler := NewProcSampler()
	stats := sampler.Stats()
	if stats["num_cores"].(int) < 1 {
		t.Fatalf("stats %v", stats)
	}
	for _, key := range []string{"cpu_usage", "mem_used_gb", "mem_free_gb"} {
		series := stats[key].(map[string]any)
		if series["min"].(float64) > series["max"].(float64) {
			t.Fatalf("%s min > max: %v", key, series)
		}
	}
}

func TestNaiveISO(t *testing.T) {
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{name: "マイクロ秒あり", at: time.Date(2026, 12, 6, 13, 52, 1, 834970000, time.UTC), want: "2026-12-06T13:52:01.834970"},
		{name: "マイクロ秒なし", at: time.Date(2026, 12, 6, 13, 52, 1, 0, time.UTC), want: "2026-12-06T13:52:01"},
		{name: "UTC に直す", at: time.Date(2026, 12, 6, 22, 52, 1, 0, time.FixedZone("JST", 9*3600)), want: "2026-12-06T13:52:01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := naiveISO(tt.at); got != tt.want {
				t.Fatalf("naiveISO() = %q, want %q", got, tt.want)
			}
		})
	}
}
