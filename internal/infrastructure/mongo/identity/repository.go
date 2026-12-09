// Package identitymongo stores SSO/SCIM identities and SCIM groups in the auth database.
package identitymongo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	identityCollection = "identity"
	groupCollection    = "scim_group"
)

type samlDoc struct {
	Provider string   `bson:"provider"`
	Subject  string   `bson:"subject"`
	Groups   []string `bson:"groups,omitempty"`
}

type identityDoc struct {
	ID           string    `bson:"_id"`
	Company      string    `bson:"company"`
	PersonID     string    `bson:"person_id,omitempty"`
	Email        string    `bson:"email,omitempty"`
	LastLogin    time.Time `bson:"last_login,omitempty"`
	Membership   string    `bson:"membership,omitempty"`
	SCIMActive   bool      `bson:"scim_active,omitempty"`
	Active       bool      `bson:"active"`
	Deleted      bool      `bson:"deleted"`
	UserName     string    `bson:"user_name"`
	UserNameLC   string    `bson:"user_name_lc"`
	ExternalID   string    `bson:"external_id,omitempty"`
	Source       string    `bson:"source"`
	SAML         []samlDoc `bson:"saml,omitempty"`
	NotBefore    time.Time `bson:"not_before,omitempty"`
	Created      time.Time `bson:"created"`
	LastModified time.Time `bson:"last_modified"`
	Version      int64     `bson:"version"`
	DeletedAt    time.Time `bson:"deleted_at,omitempty"`
	DeletedEmail string    `bson:"deleted_email,omitempty"`
}

func (d identityDoc) toIdentity() *identity.Identity {
	i := &identity.Identity{
		ID: d.ID, Company: d.Company, Active: d.Active, Deleted: d.Deleted, UserName: d.UserName, ExternalID: d.ExternalID,
		Source: d.Source, NotBefore: d.NotBefore, Created: d.Created, LastModified: d.LastModified, Version: d.Version,
		DeletedAt: d.DeletedAt, DeletedEmail: d.DeletedEmail,
		PersonID: d.PersonID, Email: d.Email, LastLogin: d.LastLogin, Membership: d.Membership, SCIMActive: d.SCIMActive,
	}
	for _, s := range d.SAML {
		i.SAML = append(i.SAML, identity.SAMLLink{Provider: s.Provider, Subject: s.Subject, Groups: s.Groups})
	}
	return i
}

func toDoc(i *identity.Identity) identityDoc {
	d := identityDoc{
		ID: i.ID, Company: i.Company, Active: i.Active, Deleted: i.Deleted, UserName: i.UserName,
		UserNameLC: strings.ToLower(i.UserName), ExternalID: i.ExternalID, Source: i.Source, NotBefore: i.NotBefore,
		Created: i.Created, LastModified: i.LastModified, Version: i.Version, DeletedAt: i.DeletedAt, DeletedEmail: i.DeletedEmail,
		PersonID: i.PersonID, Email: i.Email, LastLogin: i.LastLogin, Membership: i.Membership, SCIMActive: i.SCIMActive,
	}
	for _, l := range i.SAML {
		d.SAML = append(d.SAML, samlDoc{Provider: l.Provider, Subject: l.Subject, Groups: l.Groups})
	}
	return d
}

// Identities implements identity.Store.
type Identities struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

var _ identity.Store = (*Identities)(nil)

// NewIdentities returns the store on the auth database.
func NewIdentities(db *mongo.Database, now clock.NowFunc) *Identities {
	return &Identities{coll: db.Collection(identityCollection), now: now}
}

func (s *Identities) one(ctx context.Context, filter bson.D) (*identity.Identity, error) {
	var d identityDoc
	err := s.coll.FindOne(ctx, filter).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find identity: %w", err)
	}
	return d.toIdentity(), nil
}

func (s *Identities) Get(ctx context.Context, id string) (*identity.Identity, error) {
	return s.one(ctx, bson.D{{Key: "_id", Value: id}})
}

func (s *Identities) GetByUserName(ctx context.Context, company, userName string) (*identity.Identity, error) {
	return s.one(ctx, bson.D{
		{Key: "company", Value: company}, {Key: "user_name_lc", Value: strings.ToLower(userName)}, {Key: "deleted", Value: false},
	})
}

func (s *Identities) GetByExternalID(ctx context.Context, company, externalID string) (*identity.Identity, error) {
	return s.one(ctx, bson.D{{Key: "company", Value: company}, {Key: "external_id", Value: externalID}, {Key: "deleted", Value: false}})
}

func (s *Identities) GetBySAML(ctx context.Context, provider, subject string) (*identity.Identity, error) {
	return s.one(ctx, bson.D{{Key: "saml", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
		{Key: "provider", Value: provider}, {Key: "subject", Value: subject},
	}}}}})
}

func (s *Identities) many(ctx context.Context, filter bson.D) ([]*identity.Identity, error) {
	cur, err := s.coll.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find identities: %w", err)
	}
	var docs []identityDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find identities: %w", err)
	}
	out := make([]*identity.Identity, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toIdentity())
	}
	return out, nil
}

func (s *Identities) ListBySAML(ctx context.Context, provider, subject string) ([]*identity.Identity, error) {
	return s.many(ctx, bson.D{{Key: "deleted", Value: false}, {Key: "saml", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
		{Key: "provider", Value: provider}, {Key: "subject", Value: subject},
	}}}}})
}

func (s *Identities) ListByPerson(ctx context.Context, personID string) ([]*identity.Identity, error) {
	return s.many(ctx, bson.D{{Key: "deleted", Value: false}, {Key: "$or", Value: bson.A{
		bson.D{{Key: "person_id", Value: personID}}, bson.D{{Key: "_id", Value: personID}},
	}}})
}

func (s *Identities) List(ctx context.Context, company string) ([]*identity.Identity, error) {
	cur, err := s.coll.Find(ctx, bson.D{{Key: "company", Value: company}, {Key: "deleted", Value: false}},
		options.Find().SetSort(bson.D{{Key: "user_name_lc", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	var docs []identityDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	out := make([]*identity.Identity, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toIdentity())
	}
	return out, nil
}

func (s *Identities) Insert(ctx context.Context, i *identity.Identity) error {
	now := s.now.Now()
	i.Created, i.LastModified, i.Version = now, now, 1
	if _, err := s.coll.InsertOne(ctx, toDoc(i)); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return model.ErrDuplicate
		}
		return fmt.Errorf("insert identity: %w", err)
	}
	return nil
}

func (s *Identities) Update(ctx context.Context, i *identity.Identity, invalidate bool) error {
	now := s.now.Now()
	if invalidate {
		i.NotBefore = identity.RevocationTime(now)
	}
	if i.Deleted && i.DeletedAt.IsZero() {
		i.DeletedAt = now
	}
	i.LastModified = now
	doc := toDoc(i)
	set := bson.D{
		{Key: "active", Value: doc.Active}, {Key: "scim_active", Value: doc.SCIMActive}, {Key: "deleted", Value: doc.Deleted}, {Key: "user_name", Value: doc.UserName},
		{Key: "user_name_lc", Value: doc.UserNameLC}, {Key: "source", Value: doc.Source}, {Key: "last_modified", Value: now},
	}
	unset := bson.D{}
	field := func(key string, empty bool, value any) {
		if empty {
			unset = append(unset, bson.E{Key: key, Value: ""})
		} else {
			set = append(set, bson.E{Key: key, Value: value})
		}
	}
	field("external_id", doc.ExternalID == "", doc.ExternalID)
	field("saml", len(doc.SAML) == 0, doc.SAML)
	field("not_before", doc.NotBefore.IsZero(), doc.NotBefore)
	field("deleted_at", doc.DeletedAt.IsZero(), doc.DeletedAt)
	field("deleted_email", doc.DeletedEmail == "", doc.DeletedEmail)
	field("person_id", doc.PersonID == "", doc.PersonID)
	field("email", doc.Email == "", doc.Email)
	field("last_login", doc.LastLogin.IsZero(), doc.LastLogin)
	field("membership", doc.Membership == "", doc.Membership)
	update := bson.D{{Key: "$set", Value: set}, {Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}}}
	if len(unset) > 0 {
		update = append(update, bson.E{Key: "$unset", Value: unset})
	}
	res, err := s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: i.ID}}, update)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("update identity: %w", err)
	}
	if res.MatchedCount == 0 {
		return model.ErrNotFound
	}
	i.Version++
	return nil
}

type groupDoc struct {
	ID            string    `bson:"_id"`
	Company       string    `bson:"company"`
	DisplayName   string    `bson:"display_name"`
	DisplayNameLC string    `bson:"display_name_lc"`
	ExternalID    string    `bson:"external_id,omitempty"`
	Members       []string  `bson:"members"`
	Created       time.Time `bson:"created"`
	LastModified  time.Time `bson:"last_modified"`
	Version       int64     `bson:"version"`
}

func (d groupDoc) toGroup() *identity.Group {
	return &identity.Group{
		ID: d.ID, Company: d.Company, DisplayName: d.DisplayName, ExternalID: d.ExternalID, Members: d.Members,
		Created: d.Created, LastModified: d.LastModified, Version: d.Version,
	}
}

// Groups implements identity.GroupStore.
type Groups struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

var _ identity.GroupStore = (*Groups)(nil)

// NewGroups returns the store on the auth database.
func NewGroups(db *mongo.Database, now clock.NowFunc) *Groups {
	return &Groups{coll: db.Collection(groupCollection), now: now}
}

func (s *Groups) one(ctx context.Context, filter bson.D) (*identity.Group, error) {
	var d groupDoc
	err := s.coll.FindOne(ctx, filter).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find group: %w", err)
	}
	return d.toGroup(), nil
}

func (s *Groups) Get(ctx context.Context, id string) (*identity.Group, error) {
	return s.one(ctx, bson.D{{Key: "_id", Value: id}})
}

func (s *Groups) GetByName(ctx context.Context, company, displayName string) (*identity.Group, error) {
	return s.one(ctx, bson.D{{Key: "company", Value: company}, {Key: "display_name_lc", Value: strings.ToLower(displayName)}})
}

func (s *Groups) List(ctx context.Context, company string) ([]*identity.Group, error) {
	cur, err := s.coll.Find(ctx, bson.D{{Key: "company", Value: company}},
		options.Find().SetSort(bson.D{{Key: "display_name_lc", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	var docs []groupDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	out := make([]*identity.Group, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toGroup())
	}
	return out, nil
}

func (s *Groups) Insert(ctx context.Context, g *identity.Group) error {
	now := s.now.Now()
	g.Created, g.LastModified, g.Version = now, now, 1
	members := g.Members
	if members == nil {
		members = []string{}
	}
	_, err := s.coll.InsertOne(ctx, groupDoc{
		ID: g.ID, Company: g.Company, DisplayName: g.DisplayName, DisplayNameLC: strings.ToLower(g.DisplayName),
		ExternalID: g.ExternalID, Members: members, Created: now, LastModified: now, Version: 1,
	})
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert group: %w", err)
	}
	return nil
}

func (s *Groups) Update(ctx context.Context, g *identity.Group) error {
	now := s.now.Now()
	members := g.Members
	if members == nil {
		members = []string{}
	}
	set := bson.D{
		{Key: "display_name", Value: g.DisplayName}, {Key: "display_name_lc", Value: strings.ToLower(g.DisplayName)},
		{Key: "members", Value: members}, {Key: "last_modified", Value: now},
	}
	update := bson.D{{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}}}
	if g.ExternalID == "" {
		update = append(update, bson.E{Key: "$unset", Value: bson.D{{Key: "external_id", Value: ""}}})
	} else {
		set = append(set, bson.E{Key: "external_id", Value: g.ExternalID})
	}
	update = append(update, bson.E{Key: "$set", Value: set})
	res, err := s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: g.ID}}, update)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("update group: %w", err)
	}
	if res.MatchedCount == 0 {
		return model.ErrNotFound
	}
	g.LastModified = now
	g.Version++
	return nil
}

func (s *Groups) Delete(ctx context.Context, id string) error {
	if _, err := s.coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}}); err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	return nil
}

func (s *Groups) RemoveMember(ctx context.Context, company, userID string) ([]string, error) {
	filter := bson.D{{Key: "company", Value: company}, {Key: "members", Value: userID}}
	cur, err := s.coll.Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find groups of member: %w", err)
	}
	var docs []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find groups of member: %w", err)
	}
	if len(docs) == 0 {
		return nil, nil
	}
	now := s.now.Now()
	_, err = s.coll.UpdateMany(ctx, filter, bson.D{
		{Key: "$pull", Value: bson.D{{Key: "members", Value: userID}}},
		{Key: "$set", Value: bson.D{{Key: "last_modified", Value: now}}},
		{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
	})
	if err != nil {
		return nil, fmt.Errorf("remove member: %w", err)
	}
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	return ids, nil
}

// EnsureIndexes creates the unique indexes the stores rely on. It is idempotent.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection(identityCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "company", Value: 1}, {Key: "user_name_lc", Value: 1}},
			Options: options.Index().SetName("identity_user_name").SetUnique(true).
				SetPartialFilterExpression(bson.D{{Key: "deleted", Value: false}}),
		},
		{
			// A sparse compound index still covers documents with only company set, so SCIM-only identities
			// would collide; the partial filter limits uniqueness to identities that have a SAML subject.
			Keys: bson.D{{Key: "company", Value: 1}, {Key: "saml.provider", Value: 1}, {Key: "saml.subject", Value: 1}},
			Options: options.Index().SetName("identity_company_saml").SetUnique(true).
				SetPartialFilterExpression(bson.D{{Key: "saml.provider", Value: bson.D{{Key: "$exists", Value: true}}}}),
		},
		{
			Keys:    bson.D{{Key: "person_id", Value: 1}},
			Options: options.Index().SetName("identity_person").SetSparse(true),
		},
		{
			Keys:    bson.D{{Key: "company", Value: 1}, {Key: "external_id", Value: 1}},
			Options: options.Index().SetName("identity_external_id").SetSparse(true),
		},
	})
	if err != nil {
		return fmt.Errorf("create identity indexes: %w", err)
	}
	// The per-company index replaces the global one so that one subject can have a user in each company.
	if err := db.Collection(identityCollection).Indexes().DropOne(ctx, "identity_saml"); err != nil && !isIndexNotFound(err) {
		return fmt.Errorf("drop identity_saml index: %w", err)
	}
	_, err = db.Collection(groupCollection).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "company", Value: 1}, {Key: "display_name_lc", Value: 1}},
		Options: options.Index().SetName("scim_group_name").SetUnique(true),
	})
	if err != nil {
		return fmt.Errorf("create group indexes: %w", err)
	}
	return nil
}

func isIndexNotFound(err error) bool {
	var ce mongo.CommandError
	return errors.As(err, &ce) && (ce.Code == 27 || ce.Code == 26 || ce.Name == "IndexNotFound")
}
