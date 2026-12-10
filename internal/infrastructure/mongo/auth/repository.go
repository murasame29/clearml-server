// Package authmongo implements the auth and backend user stores on MongoDB.
package authmongo

import (
	"context"
	"errors"
	"fmt"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/model"
)

var errNotConfigured = errors.New("mongodb client is not configured")

type credentialDoc struct {
	Key          string     `bson:"key"`
	Secret       string     `bson:"secret"`
	Label        string     `bson:"label,omitempty"`
	Created      *time.Time `bson:"created,omitempty"`
	LastUsed     *time.Time `bson:"last_used,omitempty"`
	LastUsedFrom string     `bson:"last_used_from,omitempty"`
}

type authUserDoc struct {
	ID          string          `bson:"_id"`
	Name        string          `bson:"name,omitempty"`
	Created     *time.Time      `bson:"created,omitempty"`
	Validated   *time.Time      `bson:"validated,omitempty"`
	Role        string          `bson:"role"`
	Company     string          `bson:"company"`
	Credentials []credentialDoc `bson:"credentials"`
	Email       string          `bson:"email,omitempty"`
	Autocreated bool            `bson:"autocreated"`
}

func toCredentialDoc(c contract.Credential) credentialDoc {
	return credentialDoc{c.Key, c.Secret, c.Label, c.Created, c.LastUsed, c.LastUsedFrom}
}

func (d authUserDoc) toUser() *contract.User {
	u := &contract.User{
		ID: d.ID, Name: d.Name, Created: d.Created, Validated: d.Validated, Role: d.Role,
		Company: d.Company, Email: d.Email, Autocreated: d.Autocreated,
	}
	for _, c := range d.Credentials {
		u.Credentials = append(u.Credentials, contract.Credential{
			Key: c.Key, Secret: c.Secret, Label: c.Label, Created: c.Created,
			LastUsed: c.LastUsed, LastUsedFrom: c.LastUsedFrom,
		})
	}
	return u
}

// Users implements contract.UserStore on the auth database.
type Users struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

// NewUsers returns the auth user store; a nil database yields a store that fails on use.
func NewUsers(db *mongo.Database, now clock.NowFunc) *Users {
	if db == nil {
		return &Users{}
	}
	return &Users{coll: db.Collection("user"), now: now}
}

func (s *Users) ready() error {
	if s == nil || s.coll == nil {
		return errNotConfigured
	}
	return nil
}

func idFilter(id, company string) bson.D {
	f := bson.D{{Key: "_id", Value: id}}
	if company != "" {
		f = append(f, bson.E{Key: "company", Value: company})
	}
	return f
}

func (s *Users) Get(ctx context.Context, id, company string) (*contract.User, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	var doc authUserDoc
	err := s.coll.FindOne(ctx, idFilter(id, company)).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get: decode: %w", err)
	}
	return doc.toUser(), nil
}

func (s *Users) FindByCredentials(ctx context.Context, key, secret string) (*contract.User, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	filter := bson.D{{Key: "credentials", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
		{Key: "key", Value: key}, {Key: "secret", Value: secret},
	}}}}}
	var doc authUserDoc
	err := s.coll.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find by credentials: decode: %w", err)
	}
	return doc.toUser(), nil
}

func (s *Users) Insert(ctx context.Context, u *contract.User) error {
	if err := s.ready(); err != nil {
		return err
	}
	created := s.now.Now()
	doc := authUserDoc{
		ID: u.ID, Name: u.Name, Created: &created, Validated: u.Validated, Role: u.Role,
		Company: u.Company, Email: u.Email, Autocreated: u.Autocreated, Credentials: []credentialDoc{},
	}
	for _, c := range u.Credentials {
		doc.Credentials = append(doc.Credentials, toCredentialDoc(c))
	}
	_, err := s.coll.InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert: insert one: %w", err)
	}
	return nil
}

func (s *Users) Delete(ctx context.Context, id, company string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	res, err := s.coll.DeleteOne(ctx, idFilter(id, company))
	if err != nil {
		return 0, fmt.Errorf("delete: delete one: %w", err)
	}
	return res.DeletedCount, nil
}

func (s *Users) update(ctx context.Context, filter bson.D, update bson.D) (*mongo.UpdateResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	res, err := s.coll.UpdateOne(ctx, filter, update)
	if err != nil {
		return nil, fmt.Errorf("update user: %w", err)
	}
	return res, nil
}

func (s *Users) AddCredential(ctx context.Context, id, company string, c contract.Credential) (int64, time.Time, error) {
	created := s.now.Now()
	c.Created = &created
	res, err := s.update(ctx, idFilter(id, company), bson.D{{Key: "$push", Value: bson.D{{Key: "credentials", Value: toCredentialDoc(c)}}}})
	if err != nil {
		return 0, created, err
	}
	return res.MatchedCount, created, nil
}

func (s *Users) SetCredentialLabel(ctx context.Context, id, company, key, label string) (int64, error) {
	filter := append(idFilter(id, company), bson.E{Key: "credentials", Value: bson.D{{Key: "$elemMatch", Value: bson.D{{Key: "key", Value: key}}}}})
	res, err := s.update(ctx, filter, bson.D{{Key: "$set", Value: bson.D{{Key: "credentials.$.label", Value: label}}}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

func (s *Users) PullCredential(ctx context.Context, id, company, key string) (int64, error) {
	filter := append(idFilter(id, company), bson.E{Key: "credentials.key", Value: key})
	res, err := s.update(ctx, filter, bson.D{{Key: "$pull", Value: bson.D{{Key: "credentials", Value: bson.D{{Key: "key", Value: key}}}}}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

func (s *Users) TouchCredential(ctx context.Context, id, key string, at time.Time, from string) error {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "credentials.key", Value: key}}
	_, err := s.update(ctx, filter, bson.D{{Key: "$set", Value: bson.D{
		{Key: "credentials.$.last_used", Value: at},
		{Key: "credentials.$.last_used_from", Value: from},
	}}})
	return err
}

func (s *Users) SetRole(ctx context.Context, id, company, role string) (int64, int64, error) {
	res, err := s.update(ctx, idFilter(id, company), bson.D{{Key: "$set", Value: bson.D{{Key: "role", Value: role}}}})
	if err != nil {
		return 0, 0, err
	}
	return res.MatchedCount, res.ModifiedCount, nil
}

func (s *Users) SetName(ctx context.Context, id, name string) error {
	_, err := s.update(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: bson.D{{Key: "name", Value: name}}}})
	return err
}

// GetMany returns the users of the company with the given IDs.
func (s *Users) GetMany(ctx context.Context, company string, ids []string) ([]*contract.User, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	cur, err := s.coll.Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}, {Key: "company", Value: company}})
	if err != nil {
		return nil, fmt.Errorf("get many: find: %w", err)
	}
	var docs []authUserDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("get many: all: %w", err)
	}
	out := make([]*contract.User, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toUser())
	}
	return out, nil
}

// SetEmail stores the e-mail address; an empty address removes the field.
func (s *Users) SetEmail(ctx context.Context, id, email string) error {
	op := bson.D{{Key: "$set", Value: bson.D{{Key: "email", Value: email}}}}
	if email == "" {
		op = bson.D{{Key: "$unset", Value: bson.D{{Key: "email", Value: ""}}}}
	}
	if err := s.ready(); err != nil {
		return err
	}
	_, err := s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, op)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("set email: %w", err)
	}
	return nil
}

// ClearCredentials removes every API key of the user.
func (s *Users) ClearCredentials(ctx context.Context, id string) error {
	_, err := s.update(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: bson.D{{Key: "credentials", Value: bson.A{}}}}})
	return err
}

// Companies implements contract.CompanyStore on the backend database.
type Companies struct{ coll *mongo.Collection }

func NewCompanies(db *mongo.Database) *Companies {
	if db == nil {
		return &Companies{}
	}
	return &Companies{coll: db.Collection("company")}
}

func (s *Companies) Get(ctx context.Context, id string) (*contract.Company, error) {
	if s == nil || s.coll == nil {
		return nil, errNotConfigured
	}
	var doc struct {
		ID   string `bson:"_id"`
		Name string `bson:"name"`
	}
	err := s.coll.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get: decode: %w", err)
	}
	return &contract.Company{ID: doc.ID, Name: doc.Name}, nil
}

type backendUserDoc struct {
	ID               string     `bson:"_id"`
	Company          string     `bson:"company"`
	Name             string     `bson:"name"`
	FamilyName       string     `bson:"family_name,omitempty"`
	GivenName        string     `bson:"given_name,omitempty"`
	Avatar           string     `bson:"avatar,omitempty"`
	Preferences      any        `bson:"preferences"`
	CreatedInVersion string     `bson:"created_in_version,omitempty"`
	Created          *time.Time `bson:"created,omitempty"`
}

// BackendUsers implements contract.BackendUserStore.
type BackendUsers struct {
	db  *mongo.Database
	now clock.NowFunc
}

func NewBackendUsers(db *mongo.Database, now clock.NowFunc) *BackendUsers {
	if db == nil {
		return &BackendUsers{}
	}
	return &BackendUsers{db: db, now: now}
}

func (s *BackendUsers) users() (*mongo.Collection, error) {
	if s == nil || s.db == nil {
		return nil, errNotConfigured
	}
	return s.db.Collection("user"), nil
}

func (s *BackendUsers) Insert(ctx context.Context, u *contract.BackendUser) error {
	coll, err := s.users()
	if err != nil {
		return err
	}
	created := s.now.Now()
	_, err = coll.InsertOne(ctx, backendUserDoc{
		ID: u.ID, Company: u.Company, Name: u.Name, FamilyName: u.FamilyName, GivenName: u.GivenName,
		Avatar: u.Avatar, Preferences: u.Preferences, CreatedInVersion: u.CreatedInVersion, Created: &created,
	})
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert: insert one: %w", err)
	}
	return nil
}

func (s *BackendUsers) Exists(ctx context.Context, id string) (bool, error) {
	coll, err := s.users()
	if err != nil {
		return false, err
	}
	n, err := coll.CountDocuments(ctx, bson.D{{Key: "_id", Value: id}}, options.Count().SetLimit(1))
	if err != nil {
		return n > 0, fmt.Errorf("exists: count documents: %w", err)
	}
	return n > 0, nil
}

func (s *BackendUsers) Delete(ctx context.Context, id string) (int64, error) {
	coll, err := s.users()
	if err != nil {
		return 0, err
	}
	res, err := coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return 0, fmt.Errorf("delete: delete one: %w", err)
	}
	return res.DeletedCount, nil
}

func (s *BackendUsers) Get(ctx context.Context, id, company string) (*contract.BackendUser, error) {
	coll, err := s.users()
	if err != nil {
		return nil, err
	}
	var doc backendUserDoc
	err = coll.FindOne(ctx, idFilter(id, company)).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get: decode: %w", err)
	}
	prefs, _ := doc.Preferences.(string)
	return &contract.BackendUser{
		ID: doc.ID, Company: doc.Company, Name: doc.Name, FamilyName: doc.FamilyName, GivenName: doc.GivenName,
		Avatar: doc.Avatar, Preferences: prefs, CreatedInVersion: doc.CreatedInVersion, Created: doc.Created,
	}, nil
}

func mongoField(name string) string {
	if name == "id" {
		return "_id"
	}
	return name
}

func (s *BackendUsers) List(ctx context.Context, q contract.ListQuery) ([]map[string]any, error) {
	coll, err := s.users()
	if err != nil {
		return nil, err
	}
	filter := bson.D{}
	if q.Company != "" {
		filter = append(filter, bson.E{Key: "company", Value: q.Company})
	}
	if len(q.IDs) > 0 {
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: q.IDs}}})
	}
	if q.NameRegex != "" {
		filter = append(filter, bson.E{Key: "name", Value: bson.D{{Key: "$regex", Value: q.NameRegex}, {Key: "$options", Value: "i"}}})
	}
	opts := options.Find()
	if len(q.OrderBy) > 0 {
		sort := bson.D{}
		for _, f := range q.OrderBy {
			dir := 1
			if len(f) > 0 && f[0] == '-' {
				dir, f = -1, f[1:]
			}
			sort = append(sort, bson.E{Key: mongoField(f), Value: dir})
		}
		opts.SetSort(sort)
	}
	if q.PageSize != nil {
		opts.SetLimit(int64(*q.PageSize))
		if q.Page != nil {
			opts.SetSkip(int64(*q.Page) * int64(*q.PageSize))
		}
	}
	proj := bson.D{}
	if len(q.Projection) > 0 {
		for _, f := range q.Projection {
			proj = append(proj, bson.E{Key: mongoField(f), Value: 1})
		}
	} else {
		proj = append(proj, bson.E{Key: "preferences", Value: 0})
	}
	opts.SetProjection(proj)

	cur, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("list: find: %w", err)
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list: all: %w", err)
	}
	out := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		out = append(out, normalizeDoc(d))
	}
	return out, nil
}

func normalizeDoc(d bson.M) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if k == "_id" {
			k = "id"
		}
		if dt, ok := v.(bson.DateTime); ok {
			v = model.FormatTime(dt.Time())
		}
		out[k] = v
	}
	return out
}

func (s *BackendUsers) UpdateFields(ctx context.Context, company, id string, fields map[string]any) (int64, error) {
	coll, err := s.users()
	if err != nil {
		return 0, err
	}
	set := bson.D{}
	for k, v := range fields {
		set = append(set, bson.E{Key: k, Value: v})
	}
	res, err := coll.UpdateOne(ctx, idFilter(id, company), bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return 0, fmt.Errorf("update fields: update one: %w", err)
	}
	return res.ModifiedCount, nil
}

func (s *BackendUsers) SetPreferences(ctx context.Context, company, id, preferences string) (int64, error) {
	return s.UpdateFields(ctx, company, id, map[string]any{"preferences": preferences})
}

func (s *BackendUsers) distinctUsers(ctx context.Context, coll *mongo.Collection, filter bson.D) ([]string, error) {
	var vals []any
	if err := coll.Distinct(ctx, "user", filter).Decode(&vals); err != nil {
		return nil, fmt.Errorf("distinct users in %s: %w", coll.Name(), err)
	}
	var out []string
	for _, v := range vals {
		if str, ok := v.(string); ok {
			out = append(out, str)
		}
	}
	return out, nil
}

func (s *BackendUsers) ActiveUserIDs(ctx context.Context, company string, projectIDs, userIDs []string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, errNotConfigured
	}
	base := bson.D{{Key: "company", Value: company}}
	if len(userIDs) > 0 {
		base = append(base, bson.E{Key: "user", Value: bson.D{{Key: "$in", Value: userIDs}}})
	}
	projects := s.db.Collection("project")
	projectFilter := append(bson.D{}, base...)
	entityFilter := append(bson.D{}, base...)
	if len(projectIDs) > 0 {
		var children []string
		cur, err := projects.Find(ctx, bson.D{{Key: "company", Value: company}, {Key: "path", Value: bson.D{{Key: "$in", Value: projectIDs}}}},
			options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			return nil, fmt.Errorf("active user ids: find: %w", err)
		}
		var docs []struct {
			ID string `bson:"_id"`
		}
		if err := cur.All(ctx, &docs); err != nil {
			return nil, fmt.Errorf("active user ids: all: %w", err)
		}
		all := append([]string{}, projectIDs...)
		for _, d := range docs {
			children = append(children, d.ID)
		}
		all = append(all, children...)
		projectFilter = append(projectFilter, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: all}}})
		entityFilter = append(entityFilter, bson.E{Key: "project", Value: bson.D{{Key: "$in", Value: all}}})
	}
	seen := map[string]bool{}
	var out []string
	add := func(ids []string) {
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	ids, err := s.distinctUsers(ctx, projects, projectFilter)
	if err != nil {
		return nil, err
	}
	add(ids)
	for _, name := range []string{"task", "model"} {
		ids, err := s.distinctUsers(ctx, s.db.Collection(name), entityFilter)
		if err != nil {
			return nil, err
		}
		add(ids)
	}
	return out, nil
}
