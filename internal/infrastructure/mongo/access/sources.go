package accessmongo

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/access"
)

// Projects implements access.ProjectSource on the backend database.
type Projects struct{ coll *mongo.Collection }

var _ access.ProjectSource = (*Projects)(nil)

// NewProjects returns the reader on the backend database.
func NewProjects(db *mongo.Database) *Projects {
	return &Projects{coll: db.Collection(projectCollection)}
}

type projectDoc struct {
	ID   string   `bson:"_id"`
	Name string   `bson:"name"`
	Path []string `bson:"path"`
}

func (p *Projects) nodes(ctx context.Context, filter bson.D) ([]access.Node, error) {
	cur, err := p.coll.Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "name", Value: 1}, {Key: "path", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find projects: %w", err)
	}
	var docs []projectDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find projects: %w", err)
	}
	out := make([]access.Node, 0, len(docs))
	for _, d := range docs {
		out = append(out, access.Node{ID: d.ID, Name: d.Name, Path: d.Path})
	}
	return out, nil
}

// Subtrees returns the roots and all their descendants.
func (p *Projects) Subtrees(ctx context.Context, company string, roots []string) ([]access.Node, error) {
	in := bson.D{{Key: "$in", Value: roots}}
	return p.nodes(ctx, bson.D{{Key: "company", Value: company}, {Key: "$or", Value: bson.A{
		bson.D{{Key: "_id", Value: in}}, bson.D{{Key: "path", Value: in}},
	}}})
}

// Get returns the existing projects among ids.
func (p *Projects) Get(ctx context.Context, company string, ids []string) ([]access.Node, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return p.nodes(ctx, bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
}

// Groups implements access.GroupSource on the auth database.
type Groups struct {
	identities *mongo.Collection
	scim       *mongo.Collection
}

var _ access.GroupSource = (*Groups)(nil)

// NewGroups returns the reader on the auth database.
func NewGroups(auth *mongo.Database) *Groups {
	return &Groups{identities: auth.Collection(identityColl), scim: auth.Collection(scimGroupColl)}
}

// UserGroups returns the SCIM groups the user belongs to and the groups of its SAML logins.
func (g *Groups) UserGroups(ctx context.Context, company, userID string) ([]string, error) {
	cur, err := g.scim.Find(ctx, bson.D{{Key: "company", Value: company}, {Key: "members", Value: userID}},
		options.Find().SetProjection(bson.D{{Key: "display_name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find user groups: %w", err)
	}
	var docs []struct {
		Name string `bson:"display_name"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find user groups: %w", err)
	}
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.Name)
	}
	var ident struct {
		SAML []struct {
			Groups []string `bson:"groups"`
		} `bson:"saml"`
	}
	err = g.identities.FindOne(ctx, bson.D{{Key: "_id", Value: userID}, {Key: "company", Value: company}}).Decode(&ident)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, fmt.Errorf("find identity groups: %w", err)
	}
	for _, l := range ident.SAML {
		out = append(out, l.Groups...)
	}
	return out, nil
}

// SCIMGroups lists the SCIM groups of the company.
func (g *Groups) SCIMGroups(ctx context.Context, company string) ([]access.GroupInfo, error) {
	cur, err := g.scim.Find(ctx, bson.D{{Key: "company", Value: company}},
		options.Find().SetSort(bson.D{{Key: "display_name_lc", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list scim groups: %w", err)
	}
	var docs []struct {
		Name    string   `bson:"display_name"`
		Members []string `bson:"members"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list scim groups: %w", err)
	}
	out := make([]access.GroupInfo, 0, len(docs))
	for _, d := range docs {
		out = append(out, access.GroupInfo{Name: d.Name, Members: len(d.Members)})
	}
	return out, nil
}
