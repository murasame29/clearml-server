package migration

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/securepolicy"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const serverUUIDKey = "server.uuid"

// Credential is an internal user from secure.credentials.
type Credential struct {
	Name          string
	Role          string
	DisplayName   string
	Key           string
	Secret        string
	RevokeInFixed bool
}

const credentialsEnvPrefix = "CLEARML__secure__credentials__"

// CredentialsFromEnviron builds the secure.credentials entries from CLEARML__secure__credentials__<name>__<field> variables, sorted by name.
func CredentialsFromEnviron(environ []string) []Credential {
	byName := map[string]*Credential{}
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		rest, found := strings.CutPrefix(name, credentialsEnvPrefix)
		if !ok || !found {
			continue
		}
		user, field, found := strings.Cut(rest, "__")
		if !found || user == "" {
			continue
		}
		c := byName[user]
		if c == nil {
			c = &Credential{Name: user}
			byName[user] = c
		}
		switch field {
		case "role":
			c.Role = value
		case "user_key":
			c.Key = value
		case "user_secret":
			c.Secret = value
		case "display_name":
			c.DisplayName = value
		case "revoke_in_fixed_mode":
			c.RevokeInFixed = strings.EqualFold(value, "true") || value == "1"
		}
	}
	creds := make([]Credential, 0, len(byName))
	for _, c := range byName {
		if c.Role != "" {
			creds = append(creds, *c)
		}
	}
	sort.Slice(creds, func(i, j int) bool { return creds[i].Name < creds[j].Name })
	return creds
}

// FixedAccount is a fixed-mode login user.
type FixedAccount struct {
	Username string
	Name     string
	Company  string
	IsGuest  bool
}

func (f FixedAccount) ID() string {
	sum := md5.Sum([]byte(f.Company + ":" + f.Username))
	return hex.EncodeToString(sum[:])
}

func (f FixedAccount) email() string { return f.ID() + "@example.com" }

func (f FixedAccount) role() string {
	if f.IsGuest {
		return "guest"
	}
	return "user"
}

// InitOptions configures EnsureData.
type InitOptions struct {
	Logger                        *slog.Logger
	DefaultCompany                string
	ServerVersion                 string
	Credentials                   []Credential
	FixedMode                     bool
	FixedUsers                    []FixedAccount
	GuestCompany                  string
	DeleteMissingAutocreatedUsers bool
	Now                           func() time.Time
}

func (o InitOptions) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now().UTC()
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// EnsureData creates the server uuid, default company and internal/fixed users. It is idempotent.
func EnsureData(ctx context.Context, backend, auth Database, o InitOptions) error {
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	if o.DefaultCompany == "" {
		return errors.New("default company is not set")
	}

	if _, err := backend.Collection("settings").InsertOne(ctx, bson.M{"_id": serverUUIDKey, "value": newUUID()}); err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("ensure server uuid: %w", err)
	}
	if err := ensureCompany(ctx, backend, o.DefaultCompany, "clearml", log); err != nil {
		return err
	}

	if err := validateCredentials(o.Credentials); err != nil {
		return err
	}

	internalEmails := map[string]struct{}{}
	for _, c := range o.Credentials {
		email := c.Name + "@example.com"
		internalEmails[strings.ToLower(email)] = struct{}{}
		revoke := o.FixedMode && c.RevokeInFixed
		id, err := ensureAuthUser(ctx, auth, authUser{
			ID: "__" + c.Name + "__", Name: c.Name, Role: c.Role, Email: email, Key: c.Key, Secret: c.Secret, Autocreated: true,
		}, o.DefaultCompany, revoke, true, o.now(), log)
		if err != nil {
			return err
		}
		if c.Role == "user" {
			if err := ensureBackendUser(ctx, backend, id, o.DefaultCompany, c.DisplayName, o.now()); err != nil {
				return err
			}
		}
	}

	if o.FixedMode {
		for _, u := range o.FixedUsers {
			internalEmails[u.email()] = struct{}{}
		}
	}
	if len(internalEmails) > 0 && o.DeleteMissingAutocreatedUsers {
		if err := deleteMissingUsers(ctx, auth, o.DefaultCompany, internalEmails, log); err != nil {
			return err
		}
	}

	if o.FixedMode {
		for _, u := range o.FixedUsers {
			if u.IsGuest && o.GuestCompany != "" {
				if err := ensureCompany(ctx, backend, o.GuestCompany, "guests", log); err != nil {
					return err
				}
			}
			if err := ensureFixedUser(ctx, backend, auth, u, o, log); err != nil {
				log.Error("failed creating fixed user", "name", u.Name, "error", err)
			}
		}
	}
	return nil
}

// validateCredentials rejects partial, short or publicly known service credentials.
func validateCredentials(creds []Credential) error {
	for _, c := range creds {
		if c.Key == "" && c.Secret == "" {
			continue
		}
		name := "CLEARML__secure__credentials__" + c.Name
		if c.Key == "" || c.Secret == "" {
			return fmt.Errorf("%s: user_key and user_secret must be set together", name)
		}
		if err := securepolicy.CheckKey(name+"__user_key", c.Key); err != nil {
			return err
		}
		if err := securepolicy.CheckSecret(name+"__user_secret", c.Secret); err != nil {
			return err
		}
	}
	return nil
}

// ExtraCompany is a company created in addition to the default one.
type ExtraCompany struct{ ID, Name string }

// EnsureCompanies creates additional companies when missing. Existing companies are left alone.
func EnsureCompanies(ctx context.Context, backend Database, companies []ExtraCompany, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	for _, c := range companies {
		if err := ensureCompany(ctx, backend, c.ID, c.Name, log); err != nil {
			return err
		}
	}
	return nil
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func ensureCompany(ctx context.Context, backend Database, id, name string, log *slog.Logger) error {
	c := backend.Collection("company")
	n, err := c.CountDocuments(ctx, bson.M{"_id": id}, options.Count().SetLimit(1))
	if err != nil {
		return fmt.Errorf("find company: %w", err)
	}
	if n > 0 {
		return nil
	}
	log.Info("creating company", "name", name)
	_, err = c.InsertOne(ctx, bson.M{"_id": id, "name": name, "defaults": bson.M{"stats_option": bson.M{"enabled": false}}})
	if err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("create company: %w", err)
	}
	return nil
}

type authUser struct {
	ID, Name, Role, Email, Key, Secret string
	Autocreated                        bool
}

func credentialDoc(key, secret string, now time.Time) bson.M {
	return bson.M{"key": key, "secret": secret, "created": now}
}

// ensureAuthUser creates or updates an auth user and returns its id.
func ensureAuthUser(ctx context.Context, auth Database, u authUser, company string, revoke, internal bool, now time.Time, log *slog.Logger) (string, error) {
	c := auth.Collection("user")
	var existing struct {
		ID          string `bson:"_id"`
		Role        string `bson:"role"`
		Email       string `bson:"email"`
		Autocreated bool   `bson:"autocreated"`
		Credentials []struct {
			Key    string `bson:"key"`
			Secret string `bson:"secret"`
		} `bson:"credentials"`
	}
	err := c.FindOne(ctx, bson.M{"_id": u.ID}).Decode(&existing)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return "", fmt.Errorf("find auth user: %w", err)
	}

	if err == nil {
		set := bson.M{}
		switch {
		case revoke:
			log.Info("revoking credentials for existing user", "id", u.ID)
			set["credentials"] = bson.A{}
		case u.Key == "" || u.Secret == "":
			if internal {
				log.Info("resetting credentials for existing user", "id", u.ID)
				set["credentials"] = bson.A{}
			}
		case internal:
			log.Info("setting credentials for existing user", "id", u.ID)
			set["credentials"] = bson.A{credentialDoc(u.Key, u.Secret, now)}
		default:
			found := false
			for _, cr := range existing.Credentials {
				found = found || (cr.Key == u.Key && cr.Secret == u.Secret)
			}
			if !found {
				log.Info("adding credentials for existing user", "id", u.ID)
				creds := bson.A{}
				for _, cr := range existing.Credentials {
					creds = append(creds, bson.M{"key": cr.Key, "secret": cr.Secret})
				}
				set["credentials"] = append(creds, credentialDoc(u.Key, u.Secret, now))
			}
		}
		if existing.Role != u.Role || existing.Email != u.Email || existing.Autocreated != u.Autocreated {
			set["email"], set["role"], set["autocreated"] = u.Email, u.Role, u.Autocreated
		}
		if len(set) > 0 {
			if _, err := c.UpdateOne(ctx, bson.M{"_id": u.ID}, bson.M{"$set": set}); err != nil {
				return "", fmt.Errorf("update auth user: %w", err)
			}
		}
		return u.ID, nil
	}

	creds := bson.A{}
	if !revoke && u.Key != "" && u.Secret != "" {
		creds = append(creds, credentialDoc(u.Key, u.Secret, now))
	}
	log.Info("creating user", "name", u.Name)
	_, err = c.InsertOne(ctx, bson.M{
		"_id": u.ID, "name": u.Name, "company": company, "role": u.Role, "email": u.Email,
		"created": now, "credentials": creds, "autocreated": u.Autocreated,
	})
	if err != nil && !mongo.IsDuplicateKeyError(err) {
		return "", fmt.Errorf("create auth user: %w", err)
	}
	return u.ID, nil
}

func ensureBackendUser(ctx context.Context, backend Database, id, company, name string, now time.Time) error {
	c := backend.Collection("user")
	n, err := c.CountDocuments(ctx, bson.M{"_id": id}, options.Count().SetLimit(1))
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}
	if n > 0 {
		return nil
	}
	_, err = c.InsertOne(ctx, bson.M{"_id": id, "company": company, "name": name, "created": now})
	if err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func deleteMissingUsers(ctx context.Context, auth Database, company string, keep map[string]struct{}, log *slog.Logger) error {
	emails := make([]string, 0, len(keep))
	for e := range keep {
		emails = append(emails, e)
	}
	filter := bson.M{"company": company, "autocreated": true, "email": bson.M{"$nin": emails}}
	cur, err := auth.Collection("user").Find(ctx, filter)
	if err != nil {
		return fmt.Errorf("find missing users: %w", err)
	}
	var users []bson.M
	if err := cur.All(ctx, &users); err != nil {
		return fmt.Errorf("read users: %w", err)
	}
	for _, u := range users {
		log.Info("removing user that is no longer in configuration", "id", u["_id"], "name", u["name"])
		if _, err := auth.Collection("user").DeleteOne(ctx, bson.M{"_id": u["_id"]}); err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
	}
	return nil
}

func ensureFixedUser(ctx context.Context, backend, auth Database, u FixedAccount, o InitOptions, log *slog.Logger) error {
	company := u.Company
	if company == "" {
		company = o.DefaultCompany
	}
	if _, err := ensureAuthUser(ctx, auth, authUser{ID: u.ID(), Name: u.Name, Role: u.role(), Email: u.email(), Autocreated: true}, company, false, false, o.now(), log); err != nil {
		return err
	}
	given, family, _ := strings.Cut(u.Name, " ")
	c := backend.Collection("user")
	res, err := c.UpdateOne(ctx, bson.M{"_id": u.ID(), "company": company}, bson.M{"$set": bson.M{"name": u.Name, "given_name": given, "family_name": family}})
	if err != nil {
		return fmt.Errorf("update fixed user: %w", err)
	}
	if res.MatchedCount > 0 {
		return nil
	}
	_, err = c.InsertOne(ctx, bson.M{
		"_id": u.ID(), "company": company, "name": u.Name, "given_name": given, "family_name": family,
		"created": o.now(), "created_in_version": o.ServerVersion,
	})
	if err != nil {
		return fmt.Errorf("insert fixed user: %w", err)
	}
	return nil
}
