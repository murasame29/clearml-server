package taskedit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	maxProjectDepth = 10
	nameSeparator   = "/"
)

type projects struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

func (r *projects) Find(ctx context.Context, f domain.Filter) ([]domain.Doc, error) {
	return findDocs(ctx, r.coll, f)
}

func (r *projects) Touch(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.coll.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}}, bson.M{"$set": bson.M{"last_update": r.now.Now()}})
	if err != nil {
		return fmt.Errorf("touch: update many: %w", err)
	}
	return nil
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func projectDepth(name string) int {
	n := 0
	for p := range strings.SplitSeq(name, nameSeparator) {
		if p != "" {
			n++
		}
	}
	return n
}

// validateProjectName removes redundant separators and returns the name with its location.
func validateProjectName(name string, raiseIfEmpty bool) (string, string, error) {
	var parts []string
	for p := range strings.SplitSeq(name, nameSeparator) {
		if p != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	if len(parts) == 0 {
		if raiseIfEmpty {
			return "", "", domain.InvalidProjectName("", domain.A("name", name))
		}
		return "", "", nil
	}
	return strings.Join(parts, nameSeparator), strings.Join(parts[:len(parts)-1], nameSeparator), nil
}

func basename(name string) (string, error) {
	parts := strings.Split(name, nameSeparator)
	base := strings.TrimSpace(parts[len(parts)-1])
	if base == "" {
		return "", domain.ValidationError("Project name should be at least 1 characters", domain.A("name", base))
	}
	return base, nil
}

func (r *projects) writableFromName(ctx context.Context, company, name string) (domain.Doc, error) {
	docs, err := findDocs(ctx, r.coll, domain.Filter{Companies: []string{company, ""}, Equals: map[string]any{"name": name}})
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	for _, d := range docs {
		if c, _ := d["company"].(string); c == company {
			return d, nil
		}
	}
	return nil, domain.PublicProjectExists("", domain.A("name", name))
}

func (r *projects) FindOrCreate(ctx context.Context, user, company, projectID, name string) (string, error) {
	if projectID == "" && name == "" {
		return "", domain.ValidationError("project id or name required")
	}
	if projectID != "" {
		docs, err := findDocs(ctx, r.coll, domain.Filter{IDs: []string{projectID}, Companies: []string{company}})
		if err != nil {
			return "", err
		}
		if len(docs) == 0 {
			return "", domain.InvalidProjectID("", domain.A("id", projectID))
		}
		return projectID, nil
	}
	if projectDepth(name) > maxProjectDepth {
		return "", domain.ProjectPathExceedsMax("", domain.A("max_depth", maxProjectDepth))
	}
	cleaned, _, err := validateProjectName(name, true)
	if err != nil {
		return "", err
	}
	project, err := r.ensure(ctx, company, user, cleaned)
	if err != nil || project == nil {
		return "", err
	}
	id, _ := project["_id"].(string)
	return id, nil
}

// ensure returns the project with the name, creating it and its missing parents.
func (r *projects) ensure(ctx context.Context, company, user, name string) (domain.Doc, error) {
	name, location, err := validateProjectName(name, false)
	if err != nil || name == "" {
		return nil, err
	}
	existing, err := r.writableFromName(ctx, company, name)
	if err != nil || existing != nil {
		return existing, err
	}
	base, err := basename(name)
	if err != nil {
		return nil, err
	}
	now := r.now.Now()
	project := domain.Doc{
		"_id": newID(), "user": user, "company": company, "created": now, "last_update": now,
		"name": name, "basename": base, "description": "", "tags": []any{}, "system_tags": []any{},
		"featured": int64(9999), "path": []any{},
	}
	parent, err := r.ensure(ctx, company, user, location)
	if err != nil {
		return nil, err
	}
	if parent != nil {
		parentID, _ := parent["_id"].(string)
		path, _ := parent["path"].([]any)
		project["parent"] = parentID
		project["path"] = append(append([]any(nil), path...), parentID)
	}
	if _, err := r.coll.InsertOne(ctx, project); err != nil {
		return nil, fmt.Errorf("ensure: insert one: %w", err)
	}
	if parent != nil {
		if err := r.Touch(ctx, []string{project["parent"].(string)}); err != nil {
			return nil, err
		}
	}
	return project, nil
}
