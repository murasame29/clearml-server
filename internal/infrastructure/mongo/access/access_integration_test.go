package accessmongo

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/access"
)

const company = "c1"

// TestEnsureIndexesAccess needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestEnsureIndexesAccess(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	suffix := time.Now().Format("150405000")
	backend, auth := client.Database("backend_acc"+suffix), client.Database("auth_acc"+suffix)
	defer backend.Drop(ctx)
	defer auth.Drop(ctx)

	for range 2 {
		if err := EnsureIndexes(ctx, backend); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Unix(1700000000, 0).UTC() }
	grants := NewGrants(backend, now)
	testGrants(ctx, t, grants)
	testProjects(ctx, t, backend)
	testGroups(ctx, t, auth)
}

func testGrants(ctx context.Context, t *testing.T, grants *Grants) {
	t.Helper()
	first, err := grants.Upsert(ctx, access.Grant{ID: "g1", Company: company, Project: "p1", Group: "Team", Level: access.View, CreatedBy: "u"})
	if err != nil || first.ID != "g1" || first.Level != access.View {
		t.Fatalf("first upsert = %+v, %v", first, err)
	}
	again, err := grants.Upsert(ctx, access.Grant{ID: "g2", Company: company, Project: "p1", Group: "TEAM", Level: access.Edit})
	if err != nil || again.ID != "g1" || again.Level != access.Edit || again.Group != "TEAM" || again.CreatedBy != "u" {
		t.Fatalf("overwrite = %+v, %v", again, err)
	}
	if _, err := grants.Upsert(ctx, access.Grant{ID: "g3", Company: company, Project: "p1", Group: "other", Level: access.Manage}); err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Upsert(ctx, access.Grant{ID: "g4", Company: "c2", Project: "p1", Group: "team", Level: access.View}); err != nil {
		t.Fatal(err)
	}
	if all, _ := grants.List(ctx, company); len(all) != 2 {
		t.Fatalf("list = %+v, want 2", all)
	}
	if got, _ := grants.Find(ctx, company, access.GrantFilter{Group: "Other", Level: access.Manage}); len(got) != 1 || got[0].ID != "g3" {
		t.Fatalf("find = %+v", got)
	}
	updated, err := grants.SetLevel(ctx, company, "g3", access.View)
	if err != nil || updated.Level != access.View {
		t.Fatalf("set level = %+v, %v", updated, err)
	}
	// Renaming "other" into the existing "team" keeps the higher level on the single remaining grant.
	if _, err := grants.SetLevel(ctx, company, "g3", access.Manage); err != nil {
		t.Fatal(err)
	}
	if n, err := grants.RenameGroup(ctx, company, "other", "Team"); err != nil || n != 1 {
		t.Fatalf("rename = %d, %v", n, err)
	}
	got, _ := grants.List(ctx, company)
	if len(got) != 1 || got[0].Level != access.Manage {
		t.Fatalf("after merge = %+v", got)
	}
	if n, err := grants.RenameGroup(ctx, company, "team", "Crew"); err != nil || n != 1 {
		t.Fatalf("plain rename = %d, %v", n, err)
	}
	if got, _ := grants.Find(ctx, company, access.GrantFilter{Group: "crew"}); len(got) != 1 || got[0].Group != "Crew" {
		t.Fatalf("renamed = %+v", got)
	}
	if n, _ := grants.Delete(ctx, company, []string{"g1", "missing"}); n != 1 {
		t.Fatalf("delete = %d", n)
	}
}

func testProjects(ctx context.Context, t *testing.T, backend *mongo.Database) {
	t.Helper()
	docs := []any{
		bson.M{"_id": "A", "company": company, "name": "A", "path": bson.A{}},
		bson.M{"_id": "A1", "company": company, "name": "A/1", "path": bson.A{"A"}},
		bson.M{"_id": "A2", "company": company, "name": "A/1/2", "path": bson.A{"A", "A1"}},
		bson.M{"_id": "B", "company": company, "name": "B", "path": bson.A{}},
		bson.M{"_id": "X", "company": "c2", "name": "X", "path": bson.A{}},
	}
	if _, err := backend.Collection("project").InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	projects := NewProjects(backend)
	nodes, err := projects.Subtrees(ctx, company, []string{"A1", "B"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range nodes {
		ids = append(ids, n.ID)
		if n.ID == "A2" && !slices.Equal(n.Path, []string{"A", "A1"}) {
			t.Errorf("A2 path = %v", n.Path)
		}
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"A1", "A2", "B"}) {
		t.Errorf("subtrees = %v", ids)
	}
	if got, _ := projects.Get(ctx, company, []string{"A", "X", "nope"}); len(got) != 1 || got[0].Name != "A" {
		t.Errorf("get = %+v", got)
	}
}

func testGroups(ctx context.Context, t *testing.T, auth *mongo.Database) {
	t.Helper()
	if _, err := auth.Collection("scim_group").InsertMany(ctx, []any{
		bson.M{"_id": "s1", "company": company, "display_name": "Scim", "display_name_lc": "scim", "members": bson.A{"u1", "u2"}},
		bson.M{"_id": "s2", "company": company, "display_name": "Other", "display_name_lc": "other", "members": bson.A{"u2"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Collection("identity").InsertOne(ctx, bson.M{
		"_id": "u1", "company": company, "saml": bson.A{bson.M{"provider": "idp", "subject": "s", "groups": bson.A{"saml-g"}}},
	}); err != nil {
		t.Fatal(err)
	}
	groups := NewGroups(auth)
	got, err := groups.UserGroups(ctx, company, "u1")
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"Scim", "saml-g"}) {
		t.Fatalf("u1 groups = %v, %v", got, err)
	}
	if got, _ := groups.UserGroups(ctx, company, "nobody"); len(got) != 0 {
		t.Errorf("nobody groups = %v", got)
	}
	list, err := groups.SCIMGroups(ctx, company)
	if err != nil || len(list) != 2 || list[0].Name != "Other" || list[1].Members != 2 {
		t.Fatalf("scim groups = %+v, %v", list, err)
	}
}
