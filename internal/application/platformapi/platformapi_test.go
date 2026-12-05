package platformapi

import (
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

func TestRegisterAddsEveryEndpointWithoutDatabases(t *testing.T) {
	reg := registry.New()
	if err := NewRegistration().Register(reg, model.Dependencies{}); err != nil {
		t.Fatalf("register: %v", err)
	}
	want := map[string][]string{
		"login.supported_modes": {"1.0"}, "login.logout": {"2.13"},
		"server.get_stats": {"1.0"}, "server.config": {"1.0"}, "server.endpoints": {"1.0"},
		"server.info":                {"1.0", "2.8", "2.12"},
		"server.report_stats_option": {"2.4"},
		"storage.get_settings":       {"1.0"}, "storage.set_settings": {"1.0"}, "storage.reset_settings": {"1.0"},
		"pipelines.delete_runs": {"1.0"}, "pipelines.start_pipeline": {"1.0"},
		"serving.register_container": {"1.0"}, "serving.unregister_container": {"1.0"}, "serving.container_status_report": {"1.0"},
		"serving.get_endpoints": {"1.0"}, "serving.get_loading_instances": {"1.0"}, "serving.get_endpoint_details": {"1.0"},
		"serving.get_endpoint_metrics_history": {"1.0"},
		"workers.get_all":                      {"2.4"}, "workers.get_count": {"1.0"}, "workers.register": {"2.4"}, "workers.unregister": {"2.4"},
		"workers.status_report": {"2.4"}, "workers.get_metric_keys": {"2.4"}, "workers.get_activity_report": {"2.4"}, "workers.get_stats": {"2.4"},
	}
	got := map[string][]string{}
	for _, endpoint := range reg.List() {
		got[endpoint.Name] = append(got[endpoint.Name], endpoint.MinVersion.String())
	}
	if len(got) != len(want) {
		t.Fatalf("registered %d endpoint names, want %d: %v", len(got), len(want), got)
	}
	for name, versions := range want {
		if len(got[name]) != len(versions) {
			t.Errorf("%s: versions %v, want %v", name, got[name], versions)
			continue
		}
		for i := range versions {
			if got[name][i] != versions[i] {
				t.Errorf("%s: versions %v, want %v", name, got[name], versions)
			}
		}
	}
}

func TestRegisterTwiceFails(t *testing.T) {
	reg := registry.New()
	if err := Register(reg, model.Dependencies{}); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg, model.Dependencies{}); err == nil {
		t.Fatal("registering the same endpoints twice must fail")
	}
}
