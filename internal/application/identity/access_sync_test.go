package identity_test

import (
	"context"
	"slices"
	"testing"

	"github.com/clearml/clearml-server/internal/application/identity"
)

type accessRecorder struct {
	renamed     []string
	invalidated []string
}

func (a *accessRecorder) RenameGroup(_ context.Context, _, from, to string) error {
	a.renamed = append(a.renamed, from+">"+to)
	return nil
}

func (a *accessRecorder) InvalidateUser(id string) { a.invalidated = append(a.invalidated, id) }

func TestGroupChangesSyncAccess(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	rec := &accessRecorder{}
	e.svc.Access = rec
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	g, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "ml", Members: []string{u.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rec.invalidated, u.ID) || len(rec.renamed) != 0 {
		t.Fatalf("after create: invalidated=%v renamed=%v", rec.invalidated, rec.renamed)
	}
	if _, err := e.svc.UpdateGroup(ctx, company, g.ID, identity.GroupAttrs{DisplayName: "ml", Members: []string{u.ID}}); err != nil {
		t.Fatal(err)
	}
	if len(rec.renamed) != 0 {
		t.Fatalf("an unchanged name must not rename grants: %v", rec.renamed)
	}
	if _, err := e.svc.UpdateGroup(ctx, company, g.ID, identity.GroupAttrs{DisplayName: "ML-Platform", Members: []string{u.ID}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.renamed, []string{"ml>ML-Platform"}) {
		t.Fatalf("renamed = %v", rec.renamed)
	}
}
