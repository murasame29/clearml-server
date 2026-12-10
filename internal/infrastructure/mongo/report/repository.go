// Package report implements the Mongo backed repository behind reports.* APIs.
package report

import (
	"context"
	"errors"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"maps"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	org "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
)

const (
	reportsProjectName = ".reports"
	reportsTag         = "reports"
	hiddenTag          = "hidden"
	maxProjectDepth    = 10
	minProjectName     = 3
)

// Repository is the Mongo implementation of the reports application repository.
type Repository struct {
	db   *mongo.Database
	orgs *org.Repository
	now  func() time.Time
}

// NewRepository builds a repository on top of the organization repository helpers.
func NewRepository(db *mongo.Database, now func() time.Time) *Repository {
	if now == nil {
		now = time.Now
	}
	return &Repository{db: db, orgs: org.NewRepository(db, nil, now), now: now}
}

func dbErr(err error) error {
	if err == nil {
		return nil
	}
	return apierr.DataError.New(err.Error())
}

// GetTask returns the company or public task; nil when it does not exist.
func (r *Repository) GetTask(ctx context.Context, company, id string, only []string) (map[string]any, error) {
	opts := options.FindOne()
	if len(only) > 0 {
		proj := bson.M{"company": 1}
		for _, f := range only {
			proj[org.DBField(f)] = 1
		}
		opts.SetProjection(proj)
	}
	var doc bson.M
	err := r.db.Collection("task").FindOne(ctx, bson.M{"_id": id, "company": bson.M{"$in": []string{company, ""}}}, opts).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, dbErr(err)
	}
	if c, _ := doc["company"].(string); c == "" {
		return nil, apierr.NoWritePermission.New(fmt.Sprintf("cannot modify public task(s), ids=('%s',)", id))
	}
	out := org.Normalize(doc).(map[string]any)
	return out, nil
}

// UpdateTask applies update operators to the task and returns the matched count.
func (r *Repository) UpdateTask(ctx context.Context, id string, ops map[string]map[string]any, now []string) (int, error) {
	update := bson.M{}
	for op, fields := range ops {
		if len(fields) > 0 {
			update[op] = fields
		}
	}
	if set, ok := update["$set"].(map[string]any); ok {
		update["$set"] = stamp(set, now, r.now().UTC())
	}
	if len(update) == 0 {
		return 0, nil
	}
	res, err := r.db.Collection("task").UpdateOne(ctx, bson.M{"_id": id}, update)
	if err != nil {
		return 0, dbErr(err)
	}
	return int(res.MatchedCount), nil
}

// ChangeTaskStatus atomically sets the fields when the task still has the expected status.
func (r *Repository) ChangeTaskStatus(ctx context.Context, id, projectID, currentStatus string, set map[string]any, now []string) (int, time.Time, error) {
	at := r.now().UTC()
	res, err := r.db.Collection("task").UpdateOne(ctx, bson.M{"_id": id, "status": currentStatus}, bson.M{"$set": stamp(set, now, at)})
	if err != nil {
		return 0, at, dbErr(err)
	}
	if res.MatchedCount > 0 && projectID != "" {
		_, err := r.db.Collection("project").UpdateOne(ctx, bson.M{"_id": projectID}, bson.M{"$set": bson.M{"last_update": at}})
		if err != nil {
			return 0, at, dbErr(err)
		}
	}
	return int(res.MatchedCount), at, nil
}

// stamp returns a copy of set with the named fields set to at.
func stamp(set map[string]any, fields []string, at time.Time) map[string]any {
	out := maps.Clone(set)
	for _, f := range fields {
		out[f] = at
	}
	return out
}

// CreateTask inserts a new report task (TaskBLL.create plus the Task field defaults).
func (r *Repository) CreateTask(ctx context.Context, company, user string, fields map[string]any) (string, error) {
	now := r.now().UTC()
	id := org.NewID()
	doc := bson.M{
		"_id": id, "user": user, "company": company, "created": now, "last_update": now,
		"last_change": now, "last_changed_by": user,
		"status": "created", "last_iteration": 0,
		"execution": bson.M{"test_split": 0, "parameters": bson.M{}, "model_desc": bson.M{}, "artifacts": bson.M{}},
		"models":    bson.M{"input": bson.A{}, "output": bson.A{}},
		"output":    bson.M{}, "script": bson.M{}, "runtime": bson.M{}, "tags": bson.A{}, "system_tags": bson.A{},
	}
	for k, v := range fields {
		if v == nil {
			continue
		}
		if list, ok := v.([]string); ok {
			arr := make(bson.A, len(list))
			for i, s := range list {
				arr[i] = s
			}
			v = arr
		}
		doc[k] = v
	}
	if _, err := r.db.Collection("task").InsertOne(ctx, doc); err != nil {
		return "", dbErr(err)
	}
	return id, nil
}

// DeleteTask removes the task document.
func (r *Repository) DeleteTask(ctx context.Context, id string) error {
	_, err := r.db.Collection("task").DeleteOne(ctx, bson.M{"_id": id})
	return dbErr(err)
}

// ProjectForWrite returns the name of a company project that can be modified.
func (r *Repository) ProjectForWrite(ctx context.Context, company, id string) (string, bool, error) {
	var doc bson.M
	err := r.db.Collection("project").FindOne(ctx, bson.M{"_id": id, "company": bson.M{"$in": []string{company, ""}}},
		options.FindOne().SetProjection(bson.M{"name": 1, "company": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, dbErr(err)
	}
	if c, _ := doc["company"].(string); c == "" {
		return "", false, apierr.NoWritePermission.New(fmt.Sprintf("cannot modify public project(s), ids=('%s',)", id))
	}
	name, _ := doc["name"].(string)
	return name, true, nil
}

// DeleteReportsProjectIfEmpty drops an empty .reports project.
func (r *Repository) DeleteReportsProjectIfEmpty(ctx context.Context, projectID string) error {
	var doc bson.M
	err := r.db.Collection("project").FindOne(ctx, bson.M{"_id": projectID},
		options.FindOne().SetProjection(bson.M{"basename": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	if err != nil {
		return dbErr(err)
	}
	if base, _ := doc["basename"].(string); base != reportsProjectName {
		return nil
	}
	n, err := r.db.Collection("task").CountDocuments(ctx, bson.M{"project": projectID})
	if err != nil {
		return dbErr(err)
	}
	if n > 0 {
		return nil
	}
	_, err = r.db.Collection("project").DeleteOne(ctx, bson.M{"_id": projectID})
	return dbErr(err)
}

// MoveTask moves the task under an existing company project.
func (r *Repository) MoveTask(ctx context.Context, company, user, taskID, projectID string) error {
	n, err := r.db.Collection("project").CountDocuments(ctx, bson.M{"_id": projectID, "company": company})
	if err != nil {
		return dbErr(err)
	}
	if n == 0 {
		return apierr.InvalidProjectID.New("", "id", projectID)
	}
	_, err = r.db.Collection("task").UpdateMany(ctx, bson.M{"company": company, "_id": bson.M{"$in": []string{taskID}}},
		bson.M{"$set": bson.M{"project": projectID, "last_change": r.now().UTC(), "last_changed_by": user}})
	return dbErr(err)
}

// ReportsProjectIDs returns the .reports projects that are the given projects or their direct children.
func (r *Repository) ReportsProjectIDs(ctx context.Context, ids []any) ([]string, error) {
	filter := bson.M{
		"$or":      bson.A{bson.M{"parent": bson.M{"$in": ids}}, bson.M{"_id": bson.M{"$in": ids}}},
		"basename": reportsProjectName,
	}
	cur, err := r.db.Collection("project").Find(ctx, filter, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, dbErr(err)
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, dbErr(err)
	}
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		if id, ok := d["_id"].(string); ok {
			out = append(out, id)
		}
	}
	return out, nil
}

// ProjectsWithChildren returns the ids together with all their sub project ids.
func (r *Repository) ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	children, err := r.orgs.IDsWithChildren(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("projects with children: %w", err)
	}
	return children, nil
}

// GetReports ports Task.get_many_with_join for reports.get_all_ex.
func (r *Repository) GetReports(ctx context.Context, company string, params map[string]any, allowPublic bool, denied []string) ([]map[string]any, map[string]any, error) {
	ret := map[string]any{}
	docs, err := org.GetManyWithJoin(ctx, r.db, org.TaskEntity, org.FindParams{
		Company: company, Params: params, AllowPublic: allowPublic, Scroll: r.orgs, NewID: org.NewID,
		Extra: deniedExtra(nil, denied),
	}, ret)
	if err != nil {
		return docs, ret, fmt.Errorf("get reports: get many with join: %w", err)
	}
	return docs, ret, nil
}

// GetTaskData ports the entity retrieval of reports.get_task_data (task paths are escaped for models too).
func (r *Repository) GetTaskData(ctx context.Context, company string, params map[string]any, allowPublic, modelEvents bool, denied []string) ([]map[string]any, map[string]any, error) {
	escaped, err := org.EscapeQuery(params, org.EscapeTaskPaths)
	if err != nil {
		return nil, nil, fmt.Errorf("get task data: escape query: %w", err)
	}
	entity := org.TaskEntity
	if modelEvents {
		entity = org.ModelEntity
	}
	extra := deniedExtra(taskDataExtra(escaped), denied)
	ret := map[string]any{}
	defaultOrder := []string{"company", "name"}
	if modelEvents {
		defaultOrder = []string{"company", "last_update"}
	}
	docs, err := org.GetManyWithJoin(ctx, r.db, entity, org.FindParams{
		Company: company, Params: escaped, Extra: extra, AllowPublic: allowPublic, Scroll: r.orgs, NewID: org.NewID,
		DefaultOrder: defaultOrder,
	}, ret)
	if err != nil {
		return docs, ret, fmt.Errorf("get task data: get many with join: %w", err)
	}
	return docs, ret, nil
}

// deniedExtra adds the denied-project exclusion to an extra filter; no denied projects leaves it unchanged.
func deniedExtra(extra bson.M, denied []string) bson.M {
	if len(denied) == 0 {
		return extra
	}
	out := bson.M{"project": bson.M{"$nin": denied}}
	if len(extra) > 0 {
		return bson.M{"$and": []bson.M{extra, out}}
	}
	return out
}

func taskDataExtra(escaped map[string]any) bson.M {
	if !truthy(escaped["search_hidden"]) && !truthy(escaped["id"]) {
		return bson.M{"system_tags": bson.M{"$ne": hiddenTag}}
	}
	return nil
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case float64:
		return t != 0
	}
	return true
}

func tagsFilter(company string, denied []string) bson.M {
	filter := bson.M{"company": company, "type": "report"}
	if len(denied) > 0 {
		filter["project"] = bson.M{"$nin": denied}
	}
	return filter
}

// Tags returns the distinct tags of the company reports.
func (r *Repository) Tags(ctx context.Context, company string, denied []string) ([]string, error) {
	res := r.db.Collection("task").Distinct(ctx, "tags", tagsFilter(company, denied))
	if err := res.Err(); err != nil {
		return nil, dbErr(err)
	}
	var tags []string
	if err := res.Decode(&tags); err != nil {
		return nil, dbErr(err)
	}
	sort.Strings(tags)
	return tags, nil
}

// --- reports project management (ProjectBLL.find_or_create) ---

type projectDoc struct {
	ID   string
	Name string
	Path []string
}

func validateProjectName(name string, raiseIfEmpty bool) (full, location string, err error) {
	var parts []string
	for p := range strings.SplitSeq(name, "/") {
		if p != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	if len(parts) == 0 {
		if raiseIfEmpty {
			return "", "", apierr.InvalidProjectName.New("", "name", name)
		}
		return "", "", nil
	}
	return strings.Join(parts, "/"), strings.Join(parts[:len(parts)-1], "/"), nil
}

func projectDepth(name string) int {
	n := 0
	for p := range strings.SplitSeq(name, "/") {
		if p != "" {
			n++
		}
	}
	return n
}

func (r *Repository) writableProject(ctx context.Context, company, name string) (*projectDoc, error) {
	cur, err := r.db.Collection("project").Find(ctx, bson.M{"company": bson.M{"$in": []string{company, ""}}, "name": name},
		options.Find().SetProjection(bson.M{"name": 1, "path": 1, "company": 1, "parent": 1}))
	if err != nil {
		return nil, dbErr(err)
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, dbErr(err)
	}
	if len(docs) == 0 {
		return nil, nil
	}
	for _, d := range docs {
		if c, _ := d["company"].(string); c == company {
			p := &projectDoc{Name: name}
			p.ID, _ = d["_id"].(string)
			if path, ok := d["path"].(bson.A); ok {
				for _, x := range path {
					if s, ok := x.(string); ok {
						p.Path = append(p.Path, s)
					}
				}
			}
			return p, nil
		}
	}
	return nil, apierr.PublicProjectExists.New("", "name", name)
}

func basenameOf(name string) (string, error) {
	parts := strings.Split(name, "/")
	base := strings.TrimSpace(parts[len(parts)-1])
	if len([]rune(base)) < minProjectName {
		return "", apierr.ValidationError.New(fmt.Sprintf("Project name should be at least %d characters", minProjectName), "name", base)
	}
	return base, nil
}

func (r *Repository) saveProject(ctx context.Context, company, user, name, description string, systemTags []string, parent *projectDoc) (*projectDoc, error) {
	base, err := basenameOf(name)
	if err != nil {
		return nil, err
	}
	location := ""
	if i := strings.LastIndex(name, "/"); i >= 0 {
		location = name[:i]
	}
	now := r.now().UTC()
	doc := bson.M{
		"_id": org.NewID(), "user": user, "company": company, "created": now, "last_update": now,
		"name": name, "basename": base, "description": description,
		"tags": bson.A{}, "system_tags": toArray(systemTags), "featured": 9999,
	}
	proj := &projectDoc{ID: doc["_id"].(string), Name: name}
	if parent == nil {
		if location != "" {
			return nil, apierr.DataError.New(fmt.Sprintf("Project location %s does not match empty parent name", location))
		}
		doc["path"] = bson.A{}
	} else {
		if location != parent.Name {
			return nil, apierr.DataError.New(fmt.Sprintf("Project location %s does not match parent name %s", location, parent.Name))
		}
		doc["parent"] = parent.ID
		proj.Path = append(append([]string(nil), parent.Path...), parent.ID)
		doc["path"] = toArray(proj.Path)
	}
	if _, err := r.db.Collection("project").InsertOne(ctx, doc); err != nil {
		return nil, dbErr(err)
	}
	if parent != nil {
		if _, err := r.db.Collection("project").UpdateOne(ctx, bson.M{"_id": parent.ID}, bson.M{"$set": bson.M{"last_update": now}}); err != nil {
			return nil, dbErr(err)
		}
	}
	return proj, nil
}

func toArray(in []string) bson.A {
	out := make(bson.A, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func (r *Repository) ensureProject(ctx context.Context, company, user, name string) (*projectDoc, error) {
	name, location, err := validateProjectName(name, false)
	if err != nil || name == "" {
		return nil, err
	}
	existing, err := r.writableProject(ctx, company, name)
	if err != nil || existing != nil {
		return existing, err
	}
	parent, err := r.ensureProject(ctx, company, user, location)
	if err != nil {
		return nil, err
	}
	return r.saveProject(ctx, company, user, name, "", nil, parent)
}

// EnsureReportsProject finds or creates the .reports project under the given project name.
func (r *Repository) EnsureReportsProject(ctx context.Context, company, user, name string) (string, error) {
	name = strings.Trim(name, "/")
	base := name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		base = name[i+1:]
	}
	if base != reportsProjectName {
		name = name + "/" + reportsProjectName
	}
	name, location, err := validateProjectName(name, true)
	if err != nil {
		return "", err
	}
	var found bson.M
	err = r.db.Collection("project").FindOne(ctx, bson.M{"company": company, "name": name},
		options.FindOne().SetProjection(bson.M{"_id": 1})).Decode(&found)
	if err == nil {
		id, _ := found["_id"].(string)
		return id, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return "", dbErr(err)
	}
	if projectDepth(name) > maxProjectDepth {
		return "", apierr.ProjectPathExceedsMax.New("", "max_depth", maxProjectDepth)
	}
	existing, err := r.writableProject(ctx, company, name)
	if err != nil {
		return "", err
	}
	if existing != nil {
		return "", apierr.ExpectedUniqueData.WithMessage("Project with the same name already exists", "", "name", name, "company", company)
	}
	if _, err := basenameOf(name); err != nil {
		return "", err
	}
	parent, err := r.ensureProject(ctx, company, user, location)
	if err != nil {
		return "", err
	}
	proj, err := r.saveProject(ctx, company, user, name, "Reports project", []string{reportsTag, hiddenTag}, parent)
	if err != nil {
		return "", err
	}
	return proj.ID, nil
}
