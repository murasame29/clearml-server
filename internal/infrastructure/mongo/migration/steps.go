package migration

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// FixedUser is the subset of a fixed user needed by migration 0.14.0.
type FixedUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
	ID       string `json:"id"`
}

// StepOptions carries the settings migrations depend on.
type StepOptions struct {
	Logger *slog.Logger
	// FixedUsers is non-empty only when fixed users mode is enabled.
	FixedUsers []FixedUser
	// ProjectRenameMaxTries defaults to CLEARML_MIGRATION_PROJECT_RENAME_MAX_TRIES or 10.
	ProjectRenameMaxTries int
	Now                   func() time.Time
}

func (o StepOptions) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now().UTC()
}

func (o StepOptions) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.Default()
}

// Migrations returns all known migrations. Ordering is by version at run time, not by slice order.
func Migrations(o StepOptions) []Migration {
	backendOnly := func(f func(context.Context, Database) error) func(context.Context, Database, Database) error {
		return func(ctx context.Context, db, _ Database) error { return f(ctx, db) }
	}
	dropUserIndexes := func(ctx context.Context, db Database) error {
		return dropAllIndexes(ctx, db, []string{"user"})
	}
	return []Migration{
		{Version: "0.12.1", Backend: backendOnly(migrateTags)},
		{Version: "0.13.0", Auth: dropUserIndexes, Backend: backendOnly(migrateUserPreferences)},
		{Version: "0.14.0", Auth: o.fixedUsersAuth, Backend: backendOnly(o.fixedUsersBackend)},
		{Version: "0.15.0", Auth: dropUserIndexes, Backend: backendOnly(migrateSortTags)},
		{Version: "0.16.0", Backend: backendOnly(o.migrateHyperparams)},
		{Version: "0.16.1", Backend: backendOnly(migrateFeatured)},
		{Version: "0.16.2", Backend: backendOnly(migrateArtifacts)},
		{Version: "0.17.0", Auth: dropUserIndexes, Backend: backendOnly(o.migrateArtifactsAndDuration)},
		{Version: "1.0.0", Backend: backendOnly(o.migrateV100)},
		{Version: "1.0.2", Backend: backendOnly(migrateProjectDescription)},
		{Version: "1.3.0", Backend: backendOnly(migrateMetadata)},
		{Version: "1.6.0", Backend: migrateBasename},
		{Version: "1.7.0", Backend: migrateUserCreated},
		{Version: "1.9.0", Backend: backendOnly(o.dropTaskTextIndex)},
	}
}

func dropAllIndexes(ctx context.Context, db Database, names []string) error {
	existing, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return fmt.Errorf("list collections: %w", err)
	}
	for _, name := range existing {
		for _, n := range names {
			if name == n || (strings.HasSuffix(n, "*") && strings.HasPrefix(name, strings.TrimSuffix(n, "*"))) {
				if err := db.Collection(name).Indexes().DropAll(ctx); err != nil {
					return fmt.Errorf("drop indexes of %s: %w", name, err)
				}
				break
			}
		}
	}
	return nil
}

func findAll(ctx context.Context, c *mongo.Collection, filter any, projection any) ([]bson.M, error) {
	opts := options.Find()
	if projection != nil {
		opts.SetProjection(projection)
	}
	cur, err := c.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("find: %w", err)
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read documents: %w", err)
	}
	return docs, nil
}

func setByID(ctx context.Context, c *mongo.Collection, id any, update any) error {
	_, err := c.UpdateOne(ctx, bson.M{"_id": id}, update)
	if err != nil {
		return fmt.Errorf("update by id: %w", err)
	}
	return nil
}

func existsFilter(fields ...string) bson.M {
	or := bson.A{}
	for _, f := range fields {
		or = append(or, bson.M{f: bson.M{"$exists": true}})
	}
	return bson.M{"$or": or}
}

// 0.12.1: split legacy tags into user and system tags.
func migrateTags(ctx context.Context, db Database) error {
	for _, name := range []string{"project", "task", "model"} {
		c := db.Collection(name)
		docs, err := findAll(ctx, c, bson.D{}, bson.M{"tags": 1, "system_tags": 1})
		if err != nil {
			return err
		}
		for _, doc := range docs {
			if doc["tags"] == nil {
				continue
			}
			user, system := partitionTags(name, stringList(doc["tags"]), stringList(doc["system_tags"]))
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"system_tags": system, "tags": user}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// 0.13.0: store user preferences as a JSON string.
func migrateUserPreferences(ctx context.Context, db Database) error {
	c := db.Collection("user")
	cur, err := c.Find(ctx, bson.M{"preferences": bson.M{"$exists": true, "$ne": nil, "$type": "object"}})
	if err != nil {
		return fmt.Errorf("find user preferences: %w", err)
	}
	var docs []bson.D
	if err := cur.All(ctx, &docs); err != nil {
		return fmt.Errorf("read user preferences: %w", err)
	}
	for _, doc := range docs {
		var id, prefs any
		for _, e := range doc {
			switch e.Key {
			case "_id":
				id = e.Value
			case "preferences":
				prefs = e.Value
			}
		}
		js, err := jsonDumps(prefs)
		if err != nil {
			return err
		}
		if err := setByID(ctx, c, id, bson.M{"$set": bson.M{"preferences": js}}); err != nil {
			return err
		}
	}
	return nil
}

func fixedUserIDs(users []FixedUser) map[string]string {
	if len(users) == 0 {
		return nil
	}
	res := make(map[string]string, len(users))
	for _, u := range users {
		sum := md5.Sum([]byte(u.Username + ":" + u.Password))
		res[hex.EncodeToString(sum[:])] = u.ID
	}
	return res
}

// 0.14.0: the Python uuid switch queried "$in: [mapping]" which never matches, so only the index drop has an effect.
func (o StepOptions) fixedUsersAuth(ctx context.Context, db Database) error {
	if len(fixedUserIDs(o.FixedUsers)) == 0 {
		return nil
	}
	return dropAllIndexes(ctx, db, []string{"user"})
}

func (o StepOptions) fixedUsersBackend(context.Context, Database) error { return nil }

// 0.15.0: sort tags and drop stale indexes.
func migrateSortTags(ctx context.Context, db Database) error {
	fields := []string{"tags", "system_tags"}
	filter := bson.M{"$or": bson.A{
		bson.M{"tags": bson.M{"$exists": true, "$ne": bson.A{}}},
		bson.M{"system_tags": bson.M{"$exists": true, "$ne": bson.A{}}},
	}}
	for _, name := range []string{"task", "model", "project", "queue"} {
		c := db.Collection(name)
		docs, err := findAll(ctx, c, filter, bson.M{"tags": 1, "system_tags": 1})
		if err != nil {
			return err
		}
		for _, doc := range docs {
			update := bson.M{}
			for _, f := range fields {
				if list := stringList(doc[f]); len(list) > 0 {
					update[f] = slices.Sorted(slices.Values(list))
				}
			}
			if len(update) > 0 {
				if err := setByID(ctx, c, doc["_id"], bson.M{"$set": update}); err != nil {
					return err
				}
			}
		}
	}
	return dropAllIndexes(ctx, db, []string{"company", "model", "project", "queue", "settings", "task", "task__trash", "user", "versions"})
}

// 0.16.0: convert legacy parameters and model_desc to hyperparams and configuration.
func (o StepOptions) migrateHyperparams(ctx context.Context, db Database) error {
	c := db.Collection("task")
	docs, err := findAll(ctx, c, bson.D{}, bson.M{"execution.parameters": 1, "hyperparams": 1, "execution.model_desc": 1, "configuration": 1})
	if err != nil {
		return err
	}
	args := "Args"
	type spec struct {
		old, new string
		section  *string
	}
	for _, doc := range docs {
		set := bson.D{}
		for _, s := range []spec{{"execution.parameters", "hyperparams", &args}, {"execution.model_desc", "configuration", nil}} {
			legacy, ok := dottedGet(doc, s.old)
			if !ok {
				continue
			}
			params, ok := asMap(legacy)
			if !ok || len(params) == 0 {
				continue
			}
			keys := make([]string, 0, len(params))
			for k := range params {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, full := range keys {
				section, name, err := splitParamName(full, s.section)
				if err != nil {
					return err
				}
				path := []string{s.new}
				if section != nil && *section != "" {
					path = append(path, *section)
				}
				if name != "" {
					path = append(path, name)
				}
				value := bson.D{{Key: "name", Value: name}, {Key: "type", Value: "legacy"}, {Key: "value", Value: pyStr(params[full])}}
				if section != nil {
					value = append(value, bson.E{Key: "section", Value: *section})
				}
				set = upsertE(set, strings.Join(path, "."), value)
			}
		}
		if len(set) > 0 {
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": set}); err != nil {
				return err
			}
		}
	}
	return nil
}

// 0.16.1: projects without the featured field get the default order.
func migrateFeatured(ctx context.Context, db Database) error {
	_, err := db.Collection("project").UpdateMany(ctx, bson.M{"featured": bson.M{"$exists": false}}, bson.M{"$set": bson.M{"featured": 9999}})
	if err != nil {
		return fmt.Errorf("set project featured: %w", err)
	}
	return nil
}

// 0.16.2: convert the artifacts list to a map keyed by artifact id.
func migrateArtifacts(ctx context.Context, db Database) error {
	c := db.Collection("task")
	docs, err := findAll(ctx, c, bson.M{"execution.artifacts": bson.M{"$type": 4}}, bson.M{"execution.artifacts": 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		raw, _ := dottedGet(doc, "execution.artifacts")
		list, ok := asList(raw)
		if !ok {
			continue
		}
		artifacts := bson.D{}
		for _, item := range list {
			a, ok := asMap(item)
			if !ok {
				return fmt.Errorf("task %v: invalid artifact %v", doc["_id"], item)
			}
			id, err := artifactID(a)
			if err != nil {
				return fmt.Errorf("task %v: %w", doc["_id"], err)
			}
			artifacts = upsertE(artifacts, id, item)
		}
		if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"execution.artifacts": artifacts}}); err != nil {
			return err
		}
	}
	return nil
}

// upsertE sets key keeping the first position, like assigning to a Python dict.
func upsertE(d bson.D, key string, value any) bson.D {
	for i := range d {
		if d[i].Key == key {
			d[i].Value = value
			return d
		}
	}
	return append(d, bson.E{Key: key, Value: value})
}

// 0.17.0: artifacts conversion and active_duration backfill.
func (o StepOptions) migrateArtifactsAndDuration(ctx context.Context, db Database) error {
	if err := migrateArtifacts(ctx, db); err != nil {
		return err
	}
	return o.addActiveDuration(ctx, db)
}

func (o StepOptions) addActiveDuration(ctx context.Context, db Database) error {
	c := db.Collection("task")
	filter := bson.M{"$or": bson.A{
		bson.M{"active_duration": bson.M{"$eq": nil}},
		bson.M{"active_duration": bson.M{"$eq": 0}},
	}}
	docs, err := findAll(ctx, c, filter, bson.M{"active_duration": 1, "status": 1, "started": 1, "completed": 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		ad, present := doc["active_duration"]
		isZero := present && ad != nil && toFloat(ad) == 0
		switch {
		case isZero:
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"active_duration": nil}}); err != nil {
				return err
			}
		case ad == nil:
			started, ok := toTime(doc["started"])
			if !ok {
				continue
			}
			completed, hasCompleted := toTime(doc["completed"])
			var cp *time.Time
			if hasCompleted {
				cp = &completed
			}
			dur := activeDuration(o.now(), started, cp, doc["status"] == "running")
			var val any
			if dur != nil {
				val = *dur
			}
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"active_duration": val}}); err != nil {
				return err
			}
		}
	}
	return nil
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 1
}

func toTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, true
	case bson.DateTime:
		return x.Time(), true
	}
	return time.Time{}, false
}

// 1.0.0: task models, docker_cmd, escaped label keys, project names.
func (o StepOptions) migrateV100(ctx context.Context, db Database) error {
	if err := o.migrateTaskModels(ctx, db); err != nil {
		return err
	}
	if err := migrateDockerCmd(ctx, db); err != nil {
		return err
	}
	if err := migrateModelLabels(ctx, db); err != nil {
		return err
	}
	if err := o.migrateProjectNames(ctx, db); err != nil {
		return err
	}
	return dropAllIndexes(ctx, db, []string{"task*"})
}

func (o StepOptions) migrateTaskModels(ctx context.Context, db Database) error {
	c := db.Collection("task")
	modes := []struct{ mode, field, name string }{
		{"input", "execution.model", "Input Model"},
		{"output", "output.model", "Output Model"},
	}
	docs, err := findAll(ctx, c, existsFilter("execution.model", "output.model"), bson.M{"execution.model": 1, "output.model": 1, "models": 1})
	if err != nil {
		return err
	}
	now := o.now()
	for _, doc := range docs {
		set := bson.M{}
		unset := bson.M{}
		for _, m := range modes {
			unset[m.field] = 1
			value, _ := dottedGet(doc, m.field)
			if value == nil || value == "" {
				continue
			}
			item := bson.D{{Key: "model", Value: value}, {Key: "name", Value: m.name}, {Key: "updated", Value: now}}
			var kept []any
			existing, _ := nestedGet(doc, "models", m.mode)
			if list, ok := asList(existing); ok {
				for _, e := range list {
					em, _ := asMap(e)
					if em["name"] != m.name && em["model"] != value {
						kept = append(kept, e)
					}
				}
			}
			if m.mode == "input" {
				set["models.input"] = append([]any{item}, kept...)
			} else {
				set["models.output"] = append(kept, item)
			}
		}
		update := bson.M{"$unset": unset}
		if len(set) > 0 {
			update["$set"] = set
		}
		if err := setByID(ctx, c, doc["_id"], update); err != nil {
			return err
		}
	}
	return nil
}

func migrateDockerCmd(ctx context.Context, db Database) error {
	c := db.Collection("task")
	docs, err := findAll(ctx, c, bson.M{"execution.docker_cmd": bson.M{"$exists": true}}, bson.M{"execution.docker_cmd": 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		update := bson.M{"$unset": bson.M{"execution.docker_cmd": 1}}
		if cmd, _ := dottedGet(doc, "execution.docker_cmd"); cmd != nil && cmd != "" {
			image, args := splitDockerCmd(fmt.Sprint(cmd))
			update["$set"] = bson.M{"container": bson.M{"image": image, "arguments": args}}
		}
		if err := setByID(ctx, c, doc["_id"], update); err != nil {
			return err
		}
	}
	return nil
}

func migrateModelLabels(ctx context.Context, db Database) error {
	c := db.Collection("task")
	fields := []string{"execution.model_labels", "container"}
	filter := bson.M{"$or": bson.A{
		bson.M{fields[0]: bson.M{"$nin": bson.A{nil, bson.M{}}}},
		bson.M{fields[1]: bson.M{"$nin": bson.A{nil, bson.M{}}}},
	}}
	docs, err := findAll(ctx, c, filter, bson.M{fields[0]: 1, fields[1]: 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		set := bson.M{}
		for _, f := range fields {
			raw, ok := dottedGet(doc, f)
			data, isMap := asMap(raw)
			if !ok || !isMap || len(data) == 0 {
				continue
			}
			escaped := bson.M{}
			changed := false
			for k, v := range data {
				ek, err := escapeKey(k)
				if err != nil {
					return fmt.Errorf("task %v field %s: %w", doc["_id"], f, err)
				}
				changed = changed || ek != k
				escaped[ek] = v
			}
			if changed {
				set[f] = escaped
			}
		}
		if len(set) > 0 {
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": set}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (o StepOptions) migrateProjectNames(ctx context.Context, db Database) error {
	c := db.Collection("project")
	docs, err := findAll(ctx, c, bson.M{"name": bson.M{"$regex": "/", "$options": "i"}, "path": bson.M{"$in": bson.A{nil, bson.A{}}}}, nil)
	if err != nil {
		return err
	}
	maxTries := o.ProjectRenameMaxTries
	if maxTries <= 0 {
		maxTries, _ = strconv.Atoi(os.Getenv("CLEARML_MIGRATION_PROJECT_RENAME_MAX_TRIES"))
	}
	if maxTries <= 0 {
		maxTries = 10
	}
	for _, doc := range docs {
		name, _ := doc["name"].(string)
		if name == "" {
			continue
		}
		renamed := false
		for i := 0; i < maxTries; i++ {
			newName := strings.ReplaceAll(name, "/", strings.Repeat("_", i+1))
			err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"name": newName}})
			if err == nil {
				renamed = true
				break
			}
			if !mongo.IsDuplicateKeyError(err) {
				return err
			}
		}
		if !renamed {
			o.logger().Warn("could not upgrade project name", "name", name, "id", doc["_id"])
		}
	}
	return nil
}

// 1.0.2: drop auto-generated project descriptions.
func migrateProjectDescription(ctx context.Context, db Database) error {
	filter := bson.M{"$or": bson.A{
		bson.M{
			"$expr":       bson.M{"$lt": bson.A{bson.M{"$strLenCP": "$description"}, 100}},
			"description": bson.M{"$regex": "^Auto-generated at ", "$options": "i"},
		},
		bson.M{"description": bson.M{"$regex": "^Auto-generated during move$", "$options": "i"}},
		bson.M{"description": bson.M{"$regex": "^Auto-generated while cloning$", "$options": "i"}},
	}}
	_, err := db.Collection("project").UpdateMany(ctx, filter, bson.M{"$unset": bson.M{"description": 1}})
	if err != nil {
		return fmt.Errorf("unset project description: %w", err)
	}
	return nil
}

// 1.3.0: convert metadata lists to maps keyed by escaped key.
func migrateMetadata(ctx context.Context, db Database) error {
	collections := []string{"model", "queue"}
	for _, name := range collections {
		c := db.Collection(name)
		docs, err := findAll(ctx, c, bson.M{"metadata": bson.M{"$exists": true, "$type": 4}}, bson.M{"metadata": 1})
		if err != nil {
			return err
		}
		for _, doc := range docs {
			list, _ := asList(doc["metadata"])
			metadata := bson.D{}
			for _, item := range list {
				m, ok := asMap(item)
				if !ok {
					continue
				}
				key, ok := m["key"].(string)
				if !ok {
					continue
				}
				ek, err := escapeKey(key)
				if err != nil {
					return fmt.Errorf("%s %v: %w", name, doc["_id"], err)
				}
				metadata = upsertE(metadata, ek, item)
			}
			if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"metadata": metadata}}); err != nil {
				return err
			}
		}
	}
	return dropAllIndexes(ctx, db, collections)
}

// 1.6.0: set the project basename from its name.
func migrateBasename(ctx context.Context, db Database, _ Database) error {
	c := db.Collection("project")
	docs, err := findAll(ctx, c, bson.M{"basename": nil}, bson.M{"name": 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		name, _ := doc["name"].(string)
		if err := setByID(ctx, c, doc["_id"], bson.M{"$set": bson.M{"basename": basename(name)}}); err != nil {
			return err
		}
	}
	return nil
}

// 1.7.0: copy the user creation time from the auth db.
func migrateUserCreated(ctx context.Context, db Database, auth Database) error {
	users := db.Collection("user")
	docs, err := findAll(ctx, users, bson.M{"created": bson.M{"$exists": false}}, bson.M{"_id": 1})
	if err != nil {
		return err
	}
	for _, doc := range docs {
		var authUser bson.M
		err := auth.Collection("user").FindOne(ctx, bson.M{"_id": doc["_id"]}, options.FindOne().SetProjection(bson.M{"created": 1})).Decode(&authUser)
		if errors.Is(err, mongo.ErrNoDocuments) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read auth user: %w", err)
		}
		created, ok := authUser["created"]
		if !ok {
			continue
		}
		if err := setByID(ctx, users, doc["_id"], bson.M{"$set": bson.M{"created": created}}); err != nil {
			return err
		}
	}
	return nil
}

// 1.9.0: drop the task text index so it is rebuilt with the reports field.
func (o StepOptions) dropTaskTextIndex(ctx context.Context, db Database) error {
	if err := db.Collection("task").Indexes().DropOne(ctx, "backend-db.task.main_text_index"); err != nil {
		o.logger().Warn("could not delete task text index", "error", err)
	}
	return nil
}
