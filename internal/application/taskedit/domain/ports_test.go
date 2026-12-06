package domain

import (
	"testing"
	"time"
)

func TestResolveNowReplacesNestedStampsWithoutMutating(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	in := map[string]any{"models": map[string]any{"input": []any{map[string]any{"updated": NowStamp{}}}}}
	out := ResolveNow(in, at).(map[string]any)
	got := out["models"].(map[string]any)["input"].([]any)[0].(map[string]any)["updated"]
	if got != at {
		t.Fatalf("resolved = %v, want %v", got, at)
	}
	if _, ok := in["models"].(map[string]any)["input"].([]any)[0].(map[string]any)["updated"].(NowStamp); !ok {
		t.Fatal("input was mutated")
	}
}
