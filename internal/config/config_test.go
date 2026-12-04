package config

import (
	"os"
	"testing"
)

func TestLoad_ReadsDefaultHOCON(t *testing.T) {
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
