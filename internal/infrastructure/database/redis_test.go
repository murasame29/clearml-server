package database

import (
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/config"
)

func TestRedisOptionsConnMaxLifetime(t *testing.T) {
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIASYNTHETIC0000000")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "synthetic")
	for name, tt := range map[string]struct {
		d       time.Duration
		want    time.Duration
		wantErr bool
	}{
		"zero defaults": {0, 11 * time.Hour, false},
		"negative":      {-time.Second, 0, true},
		"too long":      {12 * time.Hour, 0, true},
		"explicit":      {time.Hour, time.Hour, false},
	} {
		cfg := config.Redis{Host: "h", Port: 6379, IAM: true, IAMUser: "u", IAMCacheName: "c", IAMRegion: "ap-northeast-1", ConnMaxLifetime: tt.d}
		opts, err := RedisOptions(t.Context(), cfg, 3)
		if (err != nil) != tt.wantErr {
			t.Fatalf("%s: err=%v", name, err)
		}
		if err == nil && (opts.ConnMaxLifetime != tt.want || opts.DB != 3 || opts.TLSConfig == nil || opts.CredentialsProviderContext == nil) {
			t.Errorf("%s: unexpected options %+v", name, opts)
		}
	}
}

func TestRedisOptionsPlain(t *testing.T) {
	opts, err := RedisOptions(t.Context(), config.Redis{Host: "h", Port: 1}, 0)
	if err != nil || opts.TLSConfig != nil || opts.CredentialsProviderContext != nil || opts.Addr != "h:1" {
		t.Fatalf("plain config must stay plain: %+v %v", opts, err)
	}
}
