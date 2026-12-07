package identitymongo

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TestEnsureIndexesIdentitySAMLUniqueness needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestEnsureIndexesIdentitySAMLUniqueness(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	db := client.Database("identity_idx_" + time.Now().Format("150405.000000")[7:])
	t.Cleanup(func() { _ = db.Drop(context.Background()) })

	if err := EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	coll := db.Collection(identityCollection)
	link := func(provider, subject string) bson.A {
		return bson.A{bson.D{{Key: "provider", Value: provider}, {Key: "subject", Value: subject}}}
	}
	insert := func(id, company string, saml any) error {
		doc := bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}, {Key: "deleted", Value: true}}
		if saml != nil {
			doc = append(doc, bson.E{Key: "saml", Value: saml})
		}
		_, err := coll.InsertOne(ctx, doc)
		return err
	}

	tests := []struct {
		name    string
		id      string
		company string
		saml    any
		wantDup bool
	}{
		{name: "SAML の無い 1 人目", id: "u1", company: "c1"},
		{name: "SAML の無い 2 人目も作れる", id: "u2", company: "c1"},
		{name: "空の SAML 配列も作れる", id: "u3", company: "c1", saml: bson.A{}},
		{name: "SAML の識別子を持つ 1 人目", id: "u4", company: "c1", saml: link("kc", "ada")},
		{name: "同じ company の同じ識別子は重複", id: "u5", company: "c1", saml: link("kc", "ada"), wantDup: true},
		{name: "別の company なら同じ識別子でも作れる", id: "u6", company: "c2", saml: link("kc", "ada")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := insert(tt.id, tt.company, tt.saml)
			if got := mongo.IsDuplicateKeyError(err); got != tt.wantDup {
				t.Fatalf("duplicate = %v (err %v), want %v", got, err, tt.wantDup)
			}
			if !tt.wantDup && err != nil {
				t.Fatal(err)
			}
		})
	}
}
