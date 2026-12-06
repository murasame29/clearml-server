package prepopulate

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// FeaturedEntry is one item of services.projects.featured.order.
type FeaturedEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	NameRegex string `json:"name_regex"`
}

// ParseFeaturedOrder decodes the JSON list stored in the services.projects.featured.order setting.
func ParseFeaturedOrder(raw string) ([]FeaturedEntry, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var order []FeaturedEntry
	if err := json.Unmarshal([]byte(raw), &order); err != nil {
		return nil, fmt.Errorf("parse featured projects order: %w", err)
	}
	return order, nil
}

type featuredMatcher struct {
	entries       []FeaturedEntry
	regexes       []*regexp.Regexp
	publicDefault int
}

func newFeaturedMatcher(order []FeaturedEntry, publicDefault int) (*featuredMatcher, error) {
	m := &featuredMatcher{entries: order, regexes: make([]*regexp.Regexp, len(order)), publicDefault: publicDefault}
	for i, entry := range order {
		if entry.NameRegex == "" {
			continue
		}
		re, err := regexp.Compile(`^(?:` + entry.NameRegex + `)`)
		if err != nil {
			return nil, fmt.Errorf("compile featured name_regex %q: %w", entry.NameRegex, err)
		}
		m.regexes[i] = re
	}
	return m, nil
}

func (m *featuredMatcher) index(id, name string) int {
	for i, entry := range m.entries {
		switch {
		case entry.ID != "" && entry.ID == id, entry.Name != "" && entry.Name == name:
			return i
		case m.regexes[i] != nil && m.regexes[i].MatchString(name):
			return i
		}
	}
	return m.publicDefault
}

// UpdateFeaturedProjectsOrder sets "featured" on public projects as in PrePopulate.update_featured_projects_order.
func UpdateFeaturedProjectsOrder(ctx context.Context, backend *mongo.Database, order []FeaturedEntry, publicDefault int) error {
	if len(order) == 0 {
		return nil
	}
	matcher, err := newFeaturedMatcher(order, publicDefault)
	if err != nil {
		return err
	}
	projects := backend.Collection("project")
	cur, err := projects.Find(ctx, bson.M{"company": bson.M{"$in": bson.A{""}}},
		options.Find().SetProjection(bson.M{"name": 1}))
	if err != nil {
		return fmt.Errorf("find public projects: %w", err)
	}
	var items []struct {
		ID   string `bson:"_id"`
		Name string `bson:"name"`
	}
	if err := cur.All(ctx, &items); err != nil {
		return fmt.Errorf("read public projects: %w", err)
	}
	for _, item := range items {
		update := bson.M{"$set": bson.M{"featured": matcher.index(item.ID, item.Name)}}
		if _, err := projects.UpdateOne(ctx, bson.M{"_id": item.ID}, update); err != nil {
			return fmt.Errorf("update featured order of project %s: %w", item.ID, err)
		}
	}
	return nil
}
