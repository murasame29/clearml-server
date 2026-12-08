package migration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
)

// EnsureIndexes creates the indexes declared by the Python mongoengine models.
func EnsureIndexes(ctx context.Context, backend, auth Database) error {
	for _, item := range []struct {
		collection string
		indexes    []mongo.IndexModel
	}{
		{collection: "task", indexes: taskIndexes()},
		{collection: "model", indexes: modelIndexes()},
		{collection: "project", indexes: projectIndexes()},
		{collection: "queue", indexes: []mongo.IndexModel{uniqueIndex("name_1_company_1", "name", "company")}},
		{collection: "storage_settings", indexes: []mongo.IndexModel{uniqueIndex("company_1", "company")}},
		{collection: "url_to_delete", indexes: urlToDeleteIndexes()},
		{collection: "versions", indexes: []mongo.IndexModel{index("created_-1_num_-1", bson.D{{Key: "created", Value: -1}, {Key: "num", Value: -1}})}},
		{collection: sharedstate.Collection, indexes: []mongo.IndexModel{expiryIndex()}},
		{collection: sharedstate.LockCollection, indexes: []mongo.IndexModel{expiryIndex()}},
	} {
		if item.collection == "url_to_delete" {
			if err := dedupeURLsToDelete(ctx, backend); err != nil {
				return err
			}
		}
		if err := createIndexes(ctx, backend, item.collection, item.indexes); err != nil {
			return err
		}
	}
	email := uniqueIndex("email_1", "email")
	email.Options.SetSparse(true)
	return createIndexes(ctx, auth, "user", []mongo.IndexModel{email})
}

// MongoDB codes for an existing index with the same name but different options or keys.
const (
	codeIndexOptionsConflict  = 85
	codeIndexKeySpecsConflict = 86
)

func createIndexes(ctx context.Context, db Database, collection string, indexes []mongo.IndexModel) error {
	view := db.Collection(collection).Indexes()
	for _, model := range indexes {
		_, err := view.CreateOne(ctx, model)
		if isIndexConflict(err) {
			// Earlier Go builds created some indexes with a different spec; replace them with the Python one.
			name := indexName(model)
			if dropErr := view.DropOne(ctx, name); dropErr != nil {
				return fmt.Errorf("drop conflicting index %s.%s: %w", collection, name, dropErr)
			}
			_, err = view.CreateOne(ctx, model)
		}
		if err != nil && dialect.DocumentDB() && strings.HasSuffix(indexName(model), "main_text_index") {
			slog.WarnContext(ctx, "text index not created; text search is unavailable (docs/aws/documentdb.md)", "collection", collection, "error", err)
			continue
		}
		if err != nil {
			return fmt.Errorf("create indexes for %s: %w", collection, err)
		}
	}
	return nil
}

// dedupeURLsToDelete keeps the newest row per (url, company), matching the Python
// overwrite-on-duplicate behavior, so the unique index can be built on databases
// written by earlier Go builds.
func dedupeURLsToDelete(ctx context.Context, backend Database) error {
	coll := backend.Collection("url_to_delete")
	cur, err := coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$sort", Value: bson.D{{Key: "created", Value: -1}, {Key: "_id", Value: -1}}}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{{Key: "url", Value: "$url"}, {Key: "company", Value: "$company"}}},
			{Key: "ids", Value: bson.D{{Key: "$push", Value: "$_id"}}},
			{Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}},
		}}},
		{{Key: "$match", Value: bson.D{{Key: "count", Value: bson.D{{Key: "$gt", Value: 1}}}}}},
	}, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return fmt.Errorf("find duplicate url_to_delete rows: %w", err)
	}
	var groups []struct {
		IDs []any `bson:"ids"`
	}
	if err := cur.All(ctx, &groups); err != nil {
		return fmt.Errorf("read duplicate url_to_delete rows: %w", err)
	}
	var stale []any
	for _, group := range groups {
		stale = append(stale, group.IDs[1:]...)
	}
	if len(stale) == 0 {
		return nil
	}
	if _, err := coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": stale}}); err != nil {
		return fmt.Errorf("delete duplicate url_to_delete rows: %w", err)
	}
	return nil
}

func indexName(model mongo.IndexModel) string {
	var opts options.IndexOptions
	for _, apply := range model.Options.List() {
		_ = apply(&opts) // setters only assign fields and never fail
	}
	if opts.Name == nil {
		return ""
	}
	return *opts.Name
}

func isIndexConflict(err error) bool {
	var cmdErr mongo.CommandError
	return errors.As(err, &cmdErr) && (cmdErr.Code == codeIndexOptionsConflict || cmdErr.Code == codeIndexKeySpecsConflict)
}

func key(fields ...string) bson.D {
	doc := make(bson.D, len(fields))
	for i, field := range fields {
		doc[i] = bson.E{Key: field, Value: 1}
	}
	return doc
}

func index(name string, keys bson.D) mongo.IndexModel {
	return mongo.IndexModel{Keys: keys, Options: options.Index().SetName(name)}
}

// expiryIndex lets MongoDB drop the shared state documents once expires_at has passed.
func expiryIndex() mongo.IndexModel {
	return mongo.IndexModel{
		Keys:    bson.D{{Key: sharedstate.ExpiresField, Value: 1}},
		Options: options.Index().SetName("expires_at_ttl").SetExpireAfterSeconds(0),
	}
}

func uniqueIndex(name string, fields ...string) mongo.IndexModel {
	return mongo.IndexModel{Keys: key(fields...), Options: options.Index().SetName(name).SetUnique(true)}
}

func named(name string, fields ...string) mongo.IndexModel {
	return index(name, key(fields...))
}

// numericCollated applies the en_US numeric collation of AttributedDocument._numeric_locale.
func numericCollated(m mongo.IndexModel) mongo.IndexModel {
	m.Options.SetCollation(&options.Collation{Locale: "en_US", NumericOrdering: true})
	return m
}

func urlToDeleteIndexes() []mongo.IndexModel {
	unique := uniqueIndex("url_1_company_1", "url", "company")
	unique.Options.SetSparse(true)
	return []mongo.IndexModel{
		named("company_1_user_1_task_1", "company", "user", "task"),
		named("company_1_storage_type_1_url_1", "company", "storage_type", "url"),
		named("status_1_retry_count_1_storage_type_1", "status", "retry_count", "storage_type"),
		unique,
	}
}

func taskIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		named("created_1", "created"),
		named("started_1", "started"),
		named("completed_1", "completed"),
		named("active_duration_1", "active_duration"),
		named("parent_1", "parent"),
		named("project_1", "project"),
		named("last_update_1", "last_update"),
		named("status_changed_1", "status_changed"),
		named("models.input.model_1", "models.input.model"),
		named("company_1_name_1", "company", "name"),
		named("company_1_status_1_type_1", "company", "status", "type"),
		named("company_1_last_update_1_system_tags_1", "company", "last_update", "system_tags"),
		named("company_1_type_1_system_tags_1_status_1", "company", "type", "system_tags", "status"),
		named("company_1_project_1_type_1_system_tags_1_status_1", "company", "project", "type", "system_tags", "status"),
		named("status_1_last_update_1", "status", "last_update"),
		numericCollated(named("company_1_project_1", "company", "project")),
		named("company_1_tags_1", "company", "tags"),
		named("company_1_system_tags_1", "company", "system_tags"),
		named("company_1_project_1_tags_1", "company", "project", "tags"),
		named("company_1_project_1_system_tags_1", "company", "project", "system_tags"),
		named("company_1_user_1", "company", "user"),
		named("company_1_project_1_user_1", "company", "project", "user"),
		named("company_1_parent_1", "company", "parent"),
		named("company_1_project_1_parent_1", "company", "project", "parent"),
		named("company_1_type_1", "company", "type"),
		named("company_1_project_1_type_1", "company", "project", "type"),
		textIndex("backend-db.task.main_text_index", bson.M{
			"_id": 1, "name": 10, "id": 10, "comment": 10, "report": 10,
			"models.input.model": 2, "models.output.model": 2,
			"script.repository": 1, "script.entry_point": 1,
		}),
	}
}

func modelIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		named("parent_1", "parent"),
		named("project_1", "project"),
		named("task_1", "task"),
		named("last_update_1", "last_update"),
		named("company_1_last_update_1", "company", "last_update"),
		named("company_1_name_1", "company", "name"),
		named("company_1_uri_1", "company", "uri"),
		named("company_1_tags_1", "company", "tags"),
		named("company_1_system_tags_1", "company", "system_tags"),
		named("company_1_project_1_tags_1", "company", "project", "tags"),
		named("company_1_project_1_system_tags_1", "company", "project", "system_tags"),
		named("company_1_user_1", "company", "user"),
		named("company_1_project_1_user_1", "company", "project", "user"),
		named("company_1_framework_1", "company", "framework"),
		named("company_1_project_1_framework_1", "company", "project", "framework"),
		textIndex("backend-db.model.main_text_index", bson.M{
			"_id": 1, "name": 10, "id": 10, "comment": 10, "parent": 5, "project": 3, "task": 3,
		}),
	}
}

func projectIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		named("parent_1", "parent"),
		named("path_1", "path"),
		named("company_1_name_1", "company", "name"),
		named("company_1_basename_1", "company", "basename"),
		named("company_1_parent_1_system_tags_1_featured_1_last_update_1", "company", "parent", "system_tags", "featured", "last_update"),
		textIndex("backend-db.project.main_text_index", bson.M{"_id": 1, "name": 10, "id": 10, "description": 10}),
		uniqueIndex("name_1_company_1", "name", "company"),
	}
}

const documentDBMaxTextWeights = 3

func textIndex(name string, weights bson.M) mongo.IndexModel {
	if dialect.DocumentDB() {
		return documentDBTextIndex(name, weights)
	}
	opts := options.Index().
		SetName(name).
		SetWeights(weights).
		SetDefaultLanguage("english").
		SetLanguageOverride("language")
	return mongo.IndexModel{
		Keys:    bson.D{{Key: "_fts", Value: "text"}, {Key: "_ftsx", Value: 1}},
		Options: opts,
	}
}

// documentDBTextIndex declares the fields as real text keys, since DocumentDB rejects the internal
// _fts/_ftsx spec, and skips _id and array fields, which DocumentDB text indexes do not support.
// default_language is not set: DocumentDB rejects the field and only supports English.
// DocumentDB accepts at most documentDBMaxTextWeights weights, so a larger index keeps every field
// searchable without weights; only the $text_score ranking then differs from MongoDB.
func documentDBTextIndex(name string, weights bson.M) mongo.IndexModel {
	fields := make([]string, 0, len(weights))
	for field := range weights {
		if field != "_id" && !strings.HasPrefix(field, "models.") {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)
	keys := make(bson.D, len(fields))
	kept := bson.M{}
	for i, field := range fields {
		keys[i] = bson.E{Key: field, Value: "text"}
		kept[field] = weights[field]
	}
	opts := options.Index().SetName(name)
	if len(kept) <= documentDBMaxTextWeights {
		opts.SetWeights(kept)
	}
	return mongo.IndexModel{Keys: keys, Options: opts}
}
