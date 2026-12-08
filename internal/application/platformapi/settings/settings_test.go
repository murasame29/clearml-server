package settings

import (
	"testing"
)

func TestDefaultsMatchPythonConfig(t *testing.T) {
	s := Defaults(APIServer{})
	checks := map[string]bool{
		"statistics":           s.StatisticsSupported && s.StatisticsReportHours == 24,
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
		"CLEARML_SERVER_VERSION":                                "1.2.3",
		"CLEARML__apiserver__auth__fixed_users__enabled":        "1",
		"CLEARML__services__auth__fixed_users__guest__enabled":  "true",
		"CLEARML__services__auth__fixed_users__guest__username": "visitor",
	}
	s := Load(APIServer{SessionCookieName: "custom"}, func(k string) string { return env[k] })
	if s.Version != "1.2.3" || s.SessionCookieName != "custom" || !s.FixedUsersEnabled || !s.Guest.Enabled || s.Guest.Username != "visitor" {
		t.Fatalf("settings %+v", s)
	}
}

func TestConfigTreeHasNoSecureSection(t *testing.T) {
	tree := Defaults(APIServer{}).ConfigTree()
	if _, ok := tree["secure"]; ok {
		t.Fatal("secure section must not be exposed")
	}
	statistics := tree["apiserver"].(map[string]any)["statistics"].(map[string]any)
	if statistics["report_interval_hours"] != 24 {
		t.Fatalf("statistics %v", statistics)
	}
}
