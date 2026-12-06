package authmongo

import (
	"context"
	"errors"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestNormalizeDoc(t *testing.T) {
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := normalizeDoc(bson.M{"_id": "u1", "name": "Bob", "created": bson.NewDateTimeFromTime(when)})
	want := map[string]any{"id": "u1", "name": "Bob", "created": "2026-01-02T03:04:05+00:00"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestMongoField(t *testing.T) {
	if mongoField("id") != "_id" || mongoField("name") != "name" {
		t.Fatal("unexpected field mapping")
	}
}

func TestCredentialRoundTrip(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	doc := authUserDoc{ID: "u", Role: "user", Company: "c", Credentials: []credentialDoc{toCredentialDoc(contract.Credential{Key: "k", Secret: "s", Label: "l", Created: &created})}}
	u := doc.toUser()
	if len(u.Credentials) != 1 || u.Credentials[0].Key != "k" || u.Credentials[0].Label != "l" || !u.Credentials[0].Created.Equal(created) {
		t.Fatalf("user = %+v", u)
	}
}

func TestUnconfiguredStoresFail(t *testing.T) {
	ctx := context.Background()
	if _, err := NewUsers(nil, nil).Get(ctx, "u", ""); !errors.Is(err, errNotConfigured) {
		t.Fatalf("users err = %v", err)
	}
	if _, err := NewCompanies(nil).Get(ctx, "c"); !errors.Is(err, errNotConfigured) {
		t.Fatalf("companies err = %v", err)
	}
	if _, err := NewBackendUsers(nil, nil).Exists(ctx, "u"); !errors.Is(err, errNotConfigured) {
		t.Fatalf("backend err = %v", err)
	}
	if _, err := NewBackendUsers(nil, nil).ActiveUserIDs(ctx, "c", nil, nil); !errors.Is(err, errNotConfigured) {
		t.Fatalf("active err = %v", err)
	}
}
