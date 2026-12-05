package settings

import (
	"testing"

	"github.com/clearml/clearml-server/internal/config"
)

func TestDefaultsMatchPythonConfig(t *testing.T) {
	s := Defaults(config.Config{})
	checks := map[string]bool{
		"auto_register":        s.WorkersAutoRegister,
		"auto_unregister":      s.WorkersAutoUnregister,
		"timeout 600":          s.WorkersDefaultTimeout == 600 && s.WorkersDefaultTimeoutSec == 600,
		"chart interval 40":    s.WorkersMinChartIntervalSec == 40 && s.ServingMinChartInterval == 40,
		"concurrency 4":        s.WorkersMaxMetricsConcurrency == 4,
		"serving defaults":     s.ServingDefaultTimeoutSec == 600 && s.ServingAutoRegister && s.ServingAutoUnregister,
		"statistics":           s.StatisticsSupported && s.StatisticsReportHours == 24 && s.AgentRelevantThresholdDays == 30,
		"fixed users disabled": !s.FixedUsersEnabled && !s.Guest.Enabled,
		"cookie name":          s.SessionCookieName == "clearml_token_basic",
		"expiration":           s.DefaultExpirationSec == 2592000,
		"version":              s.Version == "2.4.0" && s.DeploymentType == "manual",
	}
	for name, ok := range checks {
		if !ok {
			t.Errorf("default check %q failed: %+v", name, s)
		}
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	env := map[string]string{
		"CLEARML__apiserver__workers__auto_register":            "false",
		"TRAINS__apiserver__workers__default_timeout":           "120",
		"CLEARML__services__serving__container_auto_unregister": "no",
		"CLEARML__services__workers__min_chart_interval_sec":    "not-a-number",
		"CLEARML__services__storage_credentials__aws__s3__key":  "from-config",
		"AWS_ACCESS_KEY_ID":                                                "from-env",
		"CLEARML_SERVER_VERSION":                                           "1.2.3",
		"CLEARML__apiserver__auth__fixed_users__enabled":                   "1",
		"CLEARML__services__auth__fixed_users__guest__enabled":             "true",
		"CLEARML__services__auth__fixed_users__guest__username":            "visitor",
		"CLEARML__services__storage_credentials__google__storage__project": "gp",
	}
	s := Load(config.Config{APIServer: config.APIServer{SessionCookieName: "custom"}}, func(k string) string { return env[k] })
	if s.WorkersAutoRegister || s.WorkersDefaultTimeout != 120 || s.ServingAutoUnregister {
		t.Fatalf("overrides not applied: %+v", s)
	}
	if s.WorkersMinChartIntervalSec != 40 {
		t.Fatalf("invalid number must fall back to the default, got %d", s.WorkersMinChartIntervalSec)
	}
	if s.Storage.AWSKey != "from-config" || s.Storage.GoogleProject != "gp" {
		t.Fatalf("storage %+v", s.Storage)
	}
	if s.Version != "1.2.3" || s.SessionCookieName != "custom" || !s.FixedUsersEnabled || !s.Guest.Enabled || s.Guest.Username != "visitor" {
		t.Fatalf("settings %+v", s)
	}
}

func TestConfigTreeHasNoSecureSection(t *testing.T) {
	tree := Defaults(config.Config{}).ConfigTree()
	if _, ok := tree["secure"]; ok {
		t.Fatal("secure section must not be exposed")
	}
	workers := tree["apiserver"].(map[string]any)["workers"].(map[string]any)
	if workers["default_timeout"] != 600 {
		t.Fatalf("workers %v", workers)
	}
}
