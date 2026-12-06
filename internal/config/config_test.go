package config

import (
	"os"
	"testing"
)

func TestLoad_ServiceHostEnvOverridesHOCON(t *testing.T) {
	t.Setenv("CLEARML_MONGODB_SERVICE_HOST", "mongo")
	t.Setenv("CLEARML_MONGODB_BACKEND_URI", "")
	t.Setenv("CLEARML_MONGODB_AUTH_URI", "")
	t.Setenv("CLEARML_ELASTIC_SERVICE_HOST", "elasticsearch")
	t.Setenv("CLEARML_ELASTIC_EVENTS_URL", "")
	t.Setenv("CLEARML_ELASTIC_WORKERS_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Mongo.BackendURI != "mongodb://mongo:27017/backend" {
		t.Errorf("mongo uri = %q", cfg.Mongo.BackendURI)
	}
	if cfg.Elastic.EventsURL != "http://elasticsearch:9200" {
		t.Errorf("elastic url = %q", cfg.Elastic.EventsURL)
	}
}
func TestLoad_ReadsDefaultHOCON(t *testing.T) {
	t.Setenv("CLEARML_MONGODB_SERVICE_HOST", "")
	t.Setenv("CLEARML_MONGODB_BACKEND_URI", "")
	t.Setenv("CLEARML_MONGODB_AUTH_URI", "")
	t.Setenv("CLEARML_ELASTIC_SERVICE_HOST", "")
	t.Setenv("CLEARML_ELASTIC_EVENTS_URL", "")
	t.Setenv("CLEARML_ELASTIC_WORKERS_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.APIServer.ListenPort != 8008 {
		t.Errorf("api port = %d", cfg.APIServer.ListenPort)
	}
	if cfg.Fileserver.ListenPort != 8081 {
		t.Errorf("fileserver port = %d", cfg.Fileserver.ListenPort)
	}
	if cfg.Mongo.BackendURI != "mongodb://127.0.0.1:27017/backend" {
		t.Errorf("mongo uri = %q", cfg.Mongo.BackendURI)
	}
	if _, ok := os.LookupEnv("CLEARML__secure__auth__token_secret"); !ok {
		t.Error("expected secure.auth.token_secret to be exported from HOCON")
	}
}

func TestAsyncURLsDeletePrefixes(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
		nil_ bool
	}{
		{raw: "", nil_: true},
		{raw: "[]", want: []string{}},
		{raw: "[http://a:8081, \"http://b\"]", want: []string{"http://a:8081", "http://b"}},
		{raw: "http://a,http://b", want: []string{"http://a", "http://b"}},
	}
	for _, c := range cases {
		got := AsyncURLsDelete{FileserverURLPrefixes: c.raw}.FileserverPrefixes()
		if c.nil_ != (got == nil) || len(got) != len(c.want) {
			t.Fatalf("%q = %#v, want %#v", c.raw, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%q = %#v, want %#v", c.raw, got, c.want)
			}
		}
	}
}

func TestLoad_AsyncURLsDeleteEnabled(t *testing.T) {
	t.Setenv("CLEARML__services__async_urls_delete__enabled", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AsyncDel.Enabled {
		t.Fatal("services.async_urls_delete.enabled must default to true like Python")
	}
	t.Setenv("CLEARML__services__async_urls_delete__enabled", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AsyncDel.Enabled {
		t.Fatal("services.async_urls_delete.enabled=false was ignored")
	}
}
