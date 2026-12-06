package scim

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/identity"
)

type email struct {
	Value   string
	Type    string
	Primary bool
}

// userDoc is the SCIM view of the attributes ClearML supports.
type userDoc struct {
	UserName    string
	ExternalID  string
	DisplayName string
	Given       string
	Family      string
	Formatted   string
	Emails      []email
	Active      bool
}

func docFromUser(u *identity.User) *userDoc {
	d := &userDoc{
		UserName: u.UserName, ExternalID: u.ExternalID, DisplayName: u.Name, Given: u.GivenName, Family: u.FamilyName, Active: u.Active,
	}
	if u.Email != "" {
		d.Emails = []email{{Value: u.Email, Type: "work", Primary: true}}
	}
	return d
}

func (d *userDoc) attrs() identity.UserAttrs {
	a := identity.UserAttrs{
		UserName: d.UserName, ExternalID: d.ExternalID, DisplayName: d.DisplayName, GivenName: d.Given, FamilyName: d.Family,
		Active: d.Active, Email: d.primaryEmail(),
	}
	if a.DisplayName == "" {
		a.DisplayName = d.Formatted
	}
	if a.Email == "" && strings.Contains(d.UserName, "@") {
		a.Email = d.UserName
	}
	return a
}

func (d *userDoc) primaryEmail() string {
	for _, e := range d.Emails {
		if e.Primary && e.Value != "" {
			return e.Value
		}
	}
	for _, e := range d.Emails {
		if strings.EqualFold(e.Type, "work") && e.Value != "" {
			return e.Value
		}
	}
	for _, e := range d.Emails {
		if e.Value != "" {
			return e.Value
		}
	}
	return ""
}

// parseBool accepts the booleans and the "True"/"False" strings that Microsoft Entra ID sends.
func parseBool(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(t))
		if err == nil {
			return b, nil
		}
	}
	return false, badRequest("invalidValue", "expected a boolean, got %v", v)
}

func asString(v any, attr string) (string, error) {
	switch t := v.(type) {
	case string:
		return t, nil
	case nil:
		return "", nil
	}
	return "", badRequest("invalidValue", "%s must be a string", attr)
}

func asObject(v any, attr string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, badRequest("invalidValue", "%s must be an object", attr)
	}
	return m, nil
}

func parseEmails(v any) ([]email, error) {
	var items []any
	switch t := v.(type) {
	case []any:
		items = t
	case map[string]any:
		items = []any{t}
	case nil:
		return nil, nil
	default:
		return nil, badRequest("invalidValue", "emails must be a list")
	}
	out := make([]email, 0, len(items))
	for _, item := range items {
		m, err := asObject(item, "emails")
		if err != nil {
			return nil, err
		}
		var e email
		for k, val := range m {
			switch strings.ToLower(k) {
			case "value":
				if e.Value, err = asString(val, "emails.value"); err != nil {
					return nil, err
				}
			case "type":
				if e.Type, err = asString(val, "emails.type"); err != nil {
					return nil, err
				}
			case "primary":
				if e.Primary, err = parseBool(val); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// setName applies the keys of a name object.
func (d *userDoc) setName(m map[string]any) error {
	for k, v := range m {
		s, err := asString(v, "name."+k)
		if err != nil {
			return err
		}
		switch strings.ToLower(k) {
		case "givenname":
			d.Given = s
		case "familyname":
			d.Family = s
		case "formatted":
			d.Formatted = s
		}
	}
	return nil
}

// setField applies one top-level attribute of a complete or partial user.
func (d *userDoc) setField(key string, v any) error {
	var err error
	switch strings.ToLower(key) {
	case "username":
		d.UserName, err = asString(v, "userName")
	case "externalid":
		d.ExternalID, err = asString(v, "externalId")
	case "displayname":
		d.DisplayName, err = asString(v, "displayName")
	case "active":
		d.Active, err = parseBool(v)
	case "name":
		var m map[string]any
		if m, err = asObject(v, "name"); err == nil {
			err = d.setName(m)
		}
	case "emails":
		d.Emails, err = parseEmails(v)
	}
	return err
}

// parseUser decodes a SCIM User body for POST and PUT. Unsupported attributes are ignored.
func parseUser(body map[string]any) (*userDoc, error) {
	d := &userDoc{Active: true}
	for k, v := range body {
		if err := d.setField(k, v); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(d.UserName) == "" {
		return nil, badRequest("invalidValue", "userName is required")
	}
	return d, nil
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func version(v int64) string { return fmt.Sprintf(`W/"%d"`, v) }

func userResource(u *identity.User, base string) map[string]any {
	r := map[string]any{
		"schemas": []string{SchemaUser}, "id": u.ID, "userName": u.UserName, "displayName": u.Name, "active": u.Active,
		"meta": map[string]any{
			"resourceType": "User", "created": formatTime(u.Created), "lastModified": formatTime(u.LastModified),
			"location": base + "/Users/" + u.ID, "version": version(u.Version),
		},
	}
	if u.ExternalID != "" {
		r["externalId"] = u.ExternalID
	}
	name := map[string]any{}
	if u.GivenName != "" {
		name["givenName"] = u.GivenName
	}
	if u.FamilyName != "" {
		name["familyName"] = u.FamilyName
	}
	if u.GivenName != "" && u.FamilyName != "" {
		name["formatted"] = u.GivenName + " " + u.FamilyName
	}
	if len(name) > 0 {
		r["name"] = name
	}
	if u.Email != "" {
		r["emails"] = []map[string]any{{"value": u.Email, "type": "work", "primary": true}}
	}
	groups := make([]map[string]any, 0, len(u.Groups))
	for _, g := range u.Groups {
		groups = append(groups, map[string]any{"value": g.ID, "display": g.DisplayName, "$ref": base + "/Groups/" + g.ID, "type": "direct"})
	}
	r["groups"] = groups
	return r
}

func groupResource(g *identity.Group, names map[string]string, base string) map[string]any {
	members := make([]map[string]any, 0, len(g.Members))
	for _, m := range g.Members {
		members = append(members, map[string]any{"value": m, "display": names[m], "$ref": base + "/Users/" + m, "type": "User"})
	}
	r := map[string]any{
		"schemas": []string{SchemaGroup}, "id": g.ID, "displayName": g.DisplayName, "members": members,
		"meta": map[string]any{
			"resourceType": "Group", "created": formatTime(g.Created), "lastModified": formatTime(g.LastModified),
			"location": base + "/Groups/" + g.ID, "version": version(g.Version),
		},
	}
	if g.ExternalID != "" {
		r["externalId"] = g.ExternalID
	}
	return r
}
