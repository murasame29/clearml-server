package contract

import (
	"testing"
	"time"
)

func TestBackendUserMapCreatedLayout(t *testing.T) {
	created := time.Date(2024, 1, 2, 3, 4, 5, 623000000, time.UTC)
	m := BackendUserMap(&BackendUser{ID: "u", Created: &created}, false)
	if m["created"] != "2024-01-02T03:04:05.623000+00:00" {
		t.Fatalf("created = %v", m["created"])
	}
}
