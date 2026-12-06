package prepopulate

import (
	"archive/zip"
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// importUsers imports the optional users.json and returns old-to-new user ids.
func importUsers(ctx context.Context, backend, auth *mongo.Database, files []*zip.File, companyID string) (map[string]string, error) {
	mapping := map[string]string{}
	file := findFile(files, "users.json")
	if file == nil {
		return mapping, nil
	}
	raw, err := readZipFile(file)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Auth    []bson.M `bson:"auth"`
		Backend []bson.M `bson:"backend"`
	}
	if err := bson.UnmarshalExtJSON(raw, true, &payload); err != nil {
		return nil, fmt.Errorf("decode users.json: %w", err)
	}

	existingIDs := map[string]bool{}
	for _, db := range []struct {
		collection *mongo.Collection
	}{{backend.Collection("user")}, {auth.Collection("user")}} {
		cursor, err := db.collection.Find(ctx, bson.M{}, options.Find().SetProjection(bson.M{"_id": 1}))
		if err != nil {
			return nil, fmt.Errorf("import users: find: %w", err)
		}
		var docs []struct {
			ID string `bson:"_id"`
		}
		if err := cursor.All(ctx, &docs); err != nil {
			return nil, fmt.Errorf("import users: all: %w", err)
		}
		for _, doc := range docs {
			existingIDs[doc.ID] = true
		}
	}

	existingEmails := map[string]string{}
	cursor, err := auth.Collection("user").Find(ctx, bson.M{}, options.Find().SetProjection(bson.M{"_id": 1, "email": 1}))
	if err != nil {
		return nil, fmt.Errorf("import users: find: %w", err)
	}
	var authDocs []struct {
		ID    string `bson:"_id"`
		Email string `bson:"email"`
	}
	if err := cursor.All(ctx, &authDocs); err != nil {
		return nil, fmt.Errorf("import users: all: %w", err)
	}
	for _, doc := range authDocs {
		existingEmails[doc.Email] = doc.ID
	}

	backendUsers := make(map[string]bson.M, len(payload.Backend))
	for _, user := range payload.Backend {
		if id, _ := user["_id"].(string); id != "" {
			backendUsers[id] = user
		}
	}

	for _, user := range payload.Auth {
		uid, _ := user["_id"].(string)
		if uid == "" {
			continue
		}
		email, _ := user["email"].(string)
		if existingID := existingEmails[email]; existingID != "" {
			mapping[uid] = existingID
			continue
		}
		mapping[uid] = uid
		if existingIDs[uid] {
			continue
		}
		if credentials, ok := asList(user["credentials"]); ok {
			for _, raw := range credentials {
				credential, ok := asMap(raw)
				if !ok {
					continue
				}
				if credential["company"] == "" {
					credential["company"] = companyID
				}
			}
		}
		user["company"] = companyID
		if _, err := auth.Collection("user").InsertOne(ctx, user); err != nil {
			return nil, fmt.Errorf("import users: insert one: %w", err)
		}
		if backendUser, ok := backendUsers[uid]; ok {
			backendUser["company"] = companyID
			if _, err := backend.Collection("user").InsertOne(ctx, backendUser); err != nil {
				return nil, fmt.Errorf("import users: insert one: %w", err)
			}
		}
	}
	return mapping, nil
}
