package modelfamily

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	app "github.com/clearml/clearml-server/internal/application/modelfamily"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"maps"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// NewID returns a uuid4 hex string without dashes, like database.utils.id().
func NewID() string { return newID() }

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func onlyProjection(only []string) bson.D {
	if len(only) == 0 {
		return nil
	}
	proj := bson.D{}
	for _, f := range only {
		proj = append(proj, bson.E{Key: dbField(f), Value: 1})
	}
	return proj
}

func (s *Store) findOne(ctx context.Context, collection string, filter bson.D, only []string) (app.Doc, error) {
	opts := options.FindOne()
	if proj := onlyProjection(only); proj != nil {
		opts.SetProjection(proj)
	}
	var raw bson.M
	err := s.coll(collection).FindOne(ctx, filter, opts).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, app.ErrNotFound
	}
	if err != nil {
		return nil, translateMongoErr(err)
	}
	return toDoc(raw), nil
}

// Get returns a model owned by the company (get_company_model_by_id).
func (s *Store) Get(ctx context.Context, company, id string, only []string) (app.Doc, error) {
	return s.findOne(ctx, "model", bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}}, only)
}

// Insert stores the model; created, last_update and last_change default to the current time.
func (s *Store) Insert(ctx context.Context, doc app.Doc) error {
	now := s.now().UTC()
	for _, key := range []string{"created", "last_update", "last_change"} {
		if _, ok := doc[key]; !ok {
			doc[key] = now
		}
	}
	_, err := s.coll("model").InsertOne(ctx, toRaw(doc))
	return translateMongoErr(err)
}

func updateFilterBSON(f app.UpdateFilter) bson.D {
	filter := bson.D{}
	if len(f.IDs) > 0 {
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: f.IDs}}})
	}
	if f.Company != nil {
		filter = append(filter, bson.E{Key: "company", Value: *f.Company})
	}
	for k, v := range f.Eq {
		filter = append(filter, bson.E{Key: dbField(k), Value: v})
	}
	return filter
}

func updateOpsBSON(o app.UpdateOps, now time.Time) bson.D {
	update := bson.D{}
	add := func(op string, m map[string]any) {
		if len(m) == 0 {
			return
		}
		d := bson.D{}
		for k, v := range m {
			d = append(d, bson.E{Key: k, Value: toBSONValue(v)})
		}
		update = append(update, bson.E{Key: op, Value: d})
	}
	set := make(map[string]any, len(o.Set)+len(o.Now))
	maps.Copy(set, o.Set)
	for _, k := range o.Now {
		set[k] = now
	}
	add("$set", set)
	if len(o.Unset) > 0 {
		d := bson.D{}
		for _, k := range o.Unset {
			d = append(d, bson.E{Key: k, Value: 1})
		}
		update = append(update, bson.E{Key: "$unset", Value: d})
	}
	add("$addToSet", o.AddToSet)
	add("$pull", o.Pull)
	add("$pullAll", o.PullAll)
	add("$max", o.Max)
	return update
}

// Update applies the operators to all matching models and returns the matched count and the time stamped into ops.Now.
func (s *Store) Update(ctx context.Context, f app.UpdateFilter, ops app.UpdateOps) (int64, time.Time, error) {
	now := s.now().UTC()
	update := updateOpsBSON(ops, now)
	if len(update) == 0 {
		return 0, now, nil
	}
	res, err := s.coll("model").UpdateMany(ctx, updateFilterBSON(f), update)
	if err != nil {
		return 0, now, translateMongoErr(err)
	}
	return res.MatchedCount, now, nil
}

func (s *Store) FindIDs(ctx context.Context, f app.UpdateFilter) ([]string, error) {
	res := s.coll("model").Distinct(ctx, "_id", updateFilterBSON(f))
	var ids []string
	if err := res.Decode(&ids); err != nil {
		return nil, translateMongoErr(err)
	}
	return ids, nil
}

// DistinctProjects returns the distinct project ids of the company models with the given ids.
func (s *Store) DistinctProjects(ctx context.Context, company string, ids []string) ([]string, error) {
	filter := bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}
	var projects []string
	if err := s.coll("model").Distinct(ctx, "project", filter).Decode(&projects); err != nil {
		return nil, translateMongoErr(err)
	}
	return projects, nil
}

func (s *Store) Delete(ctx context.Context, company, id string) (int64, error) {
	res, err := s.coll("model").DeleteMany(ctx, bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}})
	if err != nil {
		return 0, translateMongoErr(err)
	}
	return res.DeletedCount, nil
}

func frameworksFilter(company string, projects []string) bson.D {
	filter := bson.D{{Key: "company", Value: bson.D{{Key: "$in", Value: []string{company, ""}}}}}
	if len(projects) > 0 {
		filter = append(filter, bson.E{Key: "project", Value: bson.D{{Key: "$in", Value: projects}}})
	}
	return filter
}

// Frameworks returns the distinct frameworks of company and public models.
func (s *Store) Frameworks(ctx context.Context, company string, projectIDs, denied []string) ([]string, error) {
	var all []string
	if len(projectIDs) > 0 {
		var err error
		if all, err = s.ProjectsWithChildren(ctx, projectIDs); err != nil {
			return nil, err
		}
	}
	filter := withDenied(frameworksFilter(company, all), denied)
	var values []any
	if err := s.coll("model").Distinct(ctx, "framework", filter).Decode(&values); err != nil {
		return nil, translateMongoErr(err)
	}
	var out []string
	for _, v := range values {
		if str, ok := v.(string); ok {
			out = append(out, str)
		}
	}
	return out, nil
}

// Stats returns the labels_count of the given models keyed by model id.
func (s *Store) Stats(ctx context.Context, company string, ids []string) (map[string]app.Doc, error) {
	out := map[string]app.Doc{}
	if len(ids) == 0 {
		return out, nil
	}
	match := bson.D{
		{Key: "company", Value: bson.D{{Key: "$in", Value: []string{"", company}}}},
		{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
	}
	count := bson.D{{Key: "$size", Value: bson.D{{Key: "$objectToArray", Value: "$labels"}}}}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$addFields", Value: bson.D{{Key: "labels_count", Value: count}}}},
		{{Key: "$project", Value: bson.D{{Key: "labels_count", Value: 1}}}},
	}
	cur, err := s.coll("model").Aggregate(ctx, pipeline, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return nil, translateMongoErr(err)
	}
	var raws []bson.M
	if err := cur.All(ctx, &raws); err != nil {
		return nil, translateMongoErr(err)
	}
	for _, raw := range raws {
		doc := toDoc(raw)
		id, _ := doc["id"].(string)
		delete(doc, "id")
		out[id] = doc
	}
	return out, nil
}

// MissingProjects returns the ids that are not projects of the company (validate_id).
func (s *Store) MissingProjects(ctx context.Context, company string, ids []string) ([]string, error) {
	var found []string
	filter := bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}
	if err := s.coll("project").Distinct(ctx, "_id", filter).Decode(&found); err != nil {
		return nil, translateMongoErr(err)
	}
	have := map[string]bool{}
	for _, id := range found {
		have[id] = true
	}
	var missing []string
	for _, id := range ids {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

// ProjectsWithChildren returns the ids together with all of their sub-project ids.
func (s *Store) ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	var children []string
	filter := bson.D{{Key: "path", Value: bson.D{{Key: "$in", Value: ids}}}}
	if err := s.coll("project").Distinct(ctx, "_id", filter).Decode(&children); err != nil {
		return nil, translateMongoErr(err)
	}
	set := map[string]bool{}
	var out []string
	for _, id := range append(append([]string{}, ids...), children...) {
		if !set[id] {
			set[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// TouchProjects sets last_update on the projects.
func (s *Store) TouchProjects(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.coll("project").UpdateMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "last_update", Value: bson.NewDateTimeFromTime(s.now().UTC())}}}})
	return translateMongoErr(err)
}

// FindOrCreateProject returns the id of the project with the given id or name, creating it by name when absent.
func (s *Store) FindOrCreateProject(ctx context.Context, user, company, id, name string) (string, error) {
	if id == "" && name == "" {
		return "", app.ValidationError("project id or name required")
	}
	if id != "" {
		if _, err := s.findOne(ctx, "project", bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}}, []string{"id"}); err != nil {
			if errors.Is(err, app.ErrNotFound) {
				return "", app.InvalidProjectID("", "id", id)
			}
			return "", err
		}
		return id, nil
	}
	name = strings.Trim(strings.TrimSpace(name), "/")
	if name == "" {
		return "", apierr.InvalidProjectName.New("")
	}
	id, _, err := s.ensureProject(ctx, user, company, name)
	return id, err
}

func (s *Store) ensureProject(ctx context.Context, user, company, name string) (string, []string, error) {
	doc, err := s.findOne(ctx, "project", bson.D{{Key: "name", Value: name}, {Key: "company", Value: company}}, []string{"id", "path"})
	if err == nil {
		path, _ := doc["path"].([]any)
		var parents []string
		for _, p := range path {
			if str, ok := p.(string); ok {
				parents = append(parents, str)
			}
		}
		return doc["id"].(string), parents, nil
	}
	if !errors.Is(err, app.ErrNotFound) {
		return "", nil, err
	}
	var path []string
	basename := name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		parentID, parentPath, err := s.ensureProject(ctx, user, company, name[:i])
		if err != nil {
			return "", nil, err
		}
		path = append(append(path, parentPath...), parentID)
		basename = name[i+1:]
	}
	now := bson.NewDateTimeFromTime(s.now().UTC())
	id := newID()
	_, err = s.coll("project").InsertOne(ctx, bson.M{
		"_id": id, "user": user, "company": company, "name": name, "basename": basename,
		"description": "", "created": now, "last_update": now, "path": path,
	})
	if err != nil {
		return "", nil, translateMongoErr(err)
	}
	if len(path) > 0 {
		_, err = s.coll("project").UpdateOne(ctx, bson.D{{Key: "_id", Value: path[len(path)-1]}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "last_update", Value: now}}}})
		if err != nil {
			return "", nil, fmt.Errorf("update parent project last_update: %w", translateMongoErr(err))
		}
	}
	return id, path, nil
}

// ReferenceExists reports whether a document with the id exists in the "task", "project" or "model" collection.
func (s *Store) ReferenceExists(ctx context.Context, kind, id string) (bool, error) {
	n, err := s.coll(kind).CountDocuments(ctx, bson.D{{Key: "_id", Value: id}}, options.Count().SetLimit(1))
	return n > 0, translateMongoErr(err)
}
