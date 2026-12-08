package platformapi

import (
	"context"
	"testing"
)

func TestTokenRevoker(t *testing.T) {
	fake, client := newFakeRedis(t)
	fake.zsets["revoked_tokens"] = map[string]float64{"expired": 10, "valid": 5000}
	revoker := NewTokenRevoker(client)
	if err := revoker.Revoke(context.Background(), "s1", 9000, 100); err != nil {
		t.Fatal(err)
	}
	if fake.zsets["revoked_tokens"]["s1"] != 9000 || fake.zsets["revoked_tokens"]["valid"] != 5000 {
		t.Fatalf("zset %v", fake.zsets["revoked_tokens"])
	}
	if _, ok := fake.zsets["revoked_tokens"]["expired"]; ok {
		t.Fatal("tokens expired before now must be dropped")
	}
}
