// Package accessmongo stores project grants in the backend database and reads project trees and group memberships.
package accessmongo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	grantCollection   = "project_access"
	projectCollection = "project"
	identityColl      = "identity"
	scimGroupColl     = "scim_group"
)

type grantDoc struct {
	ID           string    `bson:"_id"`
	Company      string    `bson:"company"`
	Project      string    `bson:"project"`
	Group        string    `bson:"group"`
	GroupLC      string    `bson:"group_lc"`
	Level        string    `bson:"level"`
	Created      time.Time `bson:"created"`
	CreatedBy    string    `bson:"created_by"`
	LastModified time.Time `bson:"last_modified"`
}

func (d grantDoc) toGrant() access.Grant {
	lvl, _ := access.ParseLevel(d.Level)
	return access.Grant{
		ID: d.ID, Company: d.Company, Project: d.Project, Group: d.Group, Level: lvl,
		Created: d.Created, CreatedBy: d.CreatedBy, LastModified: d.LastModified,
	}
}

// Grants implements access.GrantStore.
type Grants struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

var _ access.GrantStore = (*Grants)(nil)

// NewGrants returns the store on the backend database.
func NewGrants(db *mongo.Database, now clock.NowFunc) *Grants {
	return &Grants{coll: db.Collection(grantCollection), now: now}
}

func (s *Grants) find(ctx context.Context, filter bson.D) ([]access.Grant, error) {
	cur, err := s.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "project", Value: 1}, {Key: "group_lc", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find grants: %w", err)
	}
	var docs []grantDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find grants: %w", err)
	}
	out := make([]access.Grant, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toGrant())
	}
	return out, nil
}

// List returns every grant of the company.
func (s *Grants) List(ctx context.Context, company string) ([]access.Grant, error) {
	return s.find(ctx, bson.D{{Key: "company", Value: company}})
}

// Find returns the grants matching the filter.
func (s *Grants) Find(ctx context.Context, company string, f access.GrantFilter) ([]access.Grant, error) {
	filter := bson.D{{Key: "company", Value: company}}
	if len(f.Projects) > 0 {
		filter = append(filter, bson.E{Key: "project", Value: bson.D{{Key: "$in", Value: f.Projects}}})
	}
	if f.Group != "" {
		filter = append(filter, bson.E{Key: "group_lc", Value: strings.ToLower(f.Group)})
	}
	if f.Level != access.None {
		filter = append(filter, bson.E{Key: "level", Value: f.Level.String()})
	}
	return s.find(ctx, filter)
}

// GetMany returns the grants with the given IDs.
func (s *Grants) GetMany(ctx context.Context, company string, ids []string) ([]access.Grant, error) {
	return s.find(ctx, bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
}

// Upsert creates the grant or overwrites the level of the same (project, group).
func (s *Grants) Upsert(ctx context.Context, g access.Grant) (access.Grant, error) {
	now := s.now()
	filter := bson.D{{Key: "company", Value: g.Company}, {Key: "project", Value: g.Project}, {Key: "group_lc", Value: strings.ToLower(g.Group)}}
	update := bson.D{
		{Key: "$set", Value: bson.D{{Key: "group", Value: g.Group}, {Key: "level", Value: g.Level.String()}, {Key: "last_modified", Value: now}}},
		{Key: "$setOnInsert", Value: bson.D{{Key: "_id", Value: g.ID}, {Key: "created", Value: now}, {Key: "created_by", Value: g.CreatedBy}}},
	}
	var d grantDoc
	err := s.coll.FindOneAndUpdate(ctx, filter, update,
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&d)
	if err != nil {
		return access.Grant{}, fmt.Errorf("upsert grant: %w", err)
	}
	return d.toGrant(), nil
}

// SetLevel changes the level of one grant.
func (s *Grants) SetLevel(ctx context.Context, company, id string, level access.Level) (access.Grant, error) {
	var d grantDoc
	err := s.coll.FindOneAndUpdate(ctx, bson.D{{Key: "company", Value: company}, {Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "level", Value: level.String()}, {Key: "last_modified", Value: s.now()}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return access.Grant{}, model.ErrNotFound
	}
	if err != nil {
		return access.Grant{}, fmt.Errorf("update grant: %w", err)
	}
	return d.toGrant(), nil
}

// Delete removes the grants and returns how many existed.
func (s *Grants) Delete(ctx context.Context, company string, ids []string) (int64, error) {
	res, err := s.coll.DeleteMany(ctx, bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
	if err != nil {
		return 0, fmt.Errorf("delete grants: %w", err)
	}
	return res.DeletedCount, nil
}

// RenameGroup moves the grants of group from to group to. Where the target already holds a grant the higher level is kept.
func (s *Grants) RenameGroup(ctx context.Context, company, from, to string) (int64, error) {
	olds, err := s.find(ctx, bson.D{{Key: "company", Value: company}, {Key: "group_lc", Value: strings.ToLower(from)}})
	if err != nil {
		return 0, err
	}
	toLC := strings.ToLower(to)
	var moved int64
	for _, old := range olds {
		if strings.ToLower(from) == toLC {
			err = wrap(s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: old.ID}}, bson.D{{Key: "$set", Value: bson.D{{Key: "group", Value: to}}}}))
		} else {
			err = s.merge(ctx, old, to)
		}
		if err != nil {
			return moved, fmt.Errorf("rename grant group: %w", err)
		}
		moved++
	}
	return moved, nil
}

func (s *Grants) merge(ctx context.Context, old access.Grant, to string) error {
	toLC := strings.ToLower(to)
	var existing grantDoc
	err := s.coll.FindOne(ctx, bson.D{{Key: "company", Value: old.Company}, {Key: "project", Value: old.Project}, {Key: "group_lc", Value: toLC}}).Decode(&existing)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return wrap(s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: old.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "group", Value: to}, {Key: "group_lc", Value: toLC}, {Key: "last_modified", Value: s.now()}}}}))
	}
	if err != nil {
		return fmt.Errorf("find target grant: %w", err)
	}
	if lvl, _ := access.ParseLevel(existing.Level); old.Level > lvl {
		if err := wrap(s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: existing.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "level", Value: old.Level.String()}, {Key: "last_modified", Value: s.now()}}}})); err != nil {
			return err
		}
	}
	return wrap(s.coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: old.ID}}))
}

// wrap adds context to the error of a write whose result is not needed.
func wrap[T any](_ T, err error) error {
	if err != nil {
		return fmt.Errorf("write grant: %w", err)
	}
	return nil
}

// EnsureIndexes creates the indexes of project_access and the (company, path) index of project. It is idempotent.
func EnsureIndexes(ctx context.Context, backend *mongo.Database) error {
	_, err := backend.Collection(grantCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "company", Value: 1}, {Key: "project", Value: 1}, {Key: "group_lc", Value: 1}},
			Options: options.Index().SetName("project_access_unique").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "company", Value: 1}, {Key: "group_lc", Value: 1}},
			Options: options.Index().SetName("project_access_group"),
		},
	})
	if err != nil {
		return fmt.Errorf("create project_access indexes: %w", err)
	}
	_, err = backend.Collection(projectCollection).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "company", Value: 1}, {Key: "path", Value: 1}},
		Options: options.Index().SetName("company_1_path_1"),
	})
	if err != nil {
		return fmt.Errorf("create project path index: %w", err)
	}
	return nil
}
