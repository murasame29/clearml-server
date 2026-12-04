package asyncjob

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	app "github.com/clearml/clearml-server/internal/application/asyncjob"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestFilter(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	q := app.Query{Now: now, MaxRetries: 3, RetryTimeout: time.Minute, StorageTypes: []string{"fileserver"}}

	f := Filter(q)
	if got := f["storage_type"]; got.(bson.M)["$in"].([]string)[0] != "fileserver" {
		t.Fatalf("unexpected storage_type filter: %v", got)
	}
	if _, ok := f["company"]; ok {
		t.Fatal("company must not be filtered when looking up the next url")
	}
	or := f["$or"].(bson.A)
	cutoff := or[1].(bson.M)["last_failure_time"].(bson.M)["$lt"].(time.Time)
	if !cutoff.Equal(now.Add(-time.Minute)) {
		t.Fatalf("unexpected retry cutoff %v", cutoff)
	}

	q.Company, q.StorageType = "c1", "fileserver"
	f = Filter(q)
	if f["company"] != "c1" || f["storage_type"] != "fileserver" {
		t.Fatalf("company batch filter wrong: %v", f)
	}
}

func TestSignHS256(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	issuer := &TokenIssuer{UserID: "__apiserver__", CompanyID: "c", Secret: "s3cret", APIVersion: "2.35", ServerVersion: "2.4.0", Env: "prod", Now: func() time.Time { return now }}
	token, err := issuer.sign("system", "apiserver", "clearml", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("want 3 parts, got %d", len(parts))
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)); parts[2] != want {
		t.Fatal("signature mismatch")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	identity := c["identity"].(map[string]any)
	if identity["user"] != "__apiserver__" || identity["role"] != "system" || c["auth_type"] != "bearer_token" {
		t.Fatalf("unexpected claims: %v", c)
	}
	if int64(c["exp"].(float64)) != now.Add(10*time.Minute).Unix() {
		t.Fatalf("unexpected exp: %v", c["exp"])
	}
}
