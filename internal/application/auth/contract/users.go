package contract

import (
	"encoding/json"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// BackendUserMap renders a backend user as the API dict. Preferences are included on request.
func BackendUserMap(u *BackendUser, withPreferences bool) map[string]any {
	m := map[string]any{"id": u.ID, "company": u.Company, "name": u.Name}
	set := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	set("family_name", u.FamilyName)
	set("given_name", u.GivenName)
	set("avatar", u.Avatar)
	set("created_in_version", u.CreatedInVersion)
	if u.Created != nil {
		m["created"] = model.FormatTime(*u.Created)
	}
	if withPreferences {
		m["preferences"] = u.Preferences
	}
	return m
}

// ParsePreferences decodes the JSON string stored in the preferences field.
func ParsePreferences(raw string) map[string]any {
	out := map[string]any{}
	if raw == "" {
		return out
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}
