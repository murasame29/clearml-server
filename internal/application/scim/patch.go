package scim

import (
	"slices"
	"strings"

	filter "github.com/scim2/filter-parser/v2"
)

type patchOp struct {
	Op    string
	Path  string
	Value any
}

// parsePatch decodes a PatchOp message.
func parsePatch(body map[string]any) ([]patchOp, error) {
	if schemas, ok := body["schemas"].([]any); ok && len(schemas) > 0 {
		found := false
		for _, s := range schemas {
			if s == SchemaPatchOp {
				found = true
			}
		}
		if !found {
			return nil, badRequest("invalidSyntax", "schemas must contain %s", SchemaPatchOp)
		}
	}
	rawOps, ok := body["Operations"].([]any)
	if !ok || len(rawOps) == 0 {
		// RFC 7644 uses "Operations"; accept the lower-case spelling some clients send.
		rawOps, ok = body["operations"].([]any)
	}
	if !ok || len(rawOps) == 0 {
		return nil, badRequest("invalidSyntax", "Operations is required")
	}
	ops := make([]patchOp, 0, len(rawOps))
	for _, raw := range rawOps {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, badRequest("invalidSyntax", "each operation must be an object")
		}
		op, _ := m["op"].(string)
		op = strings.ToLower(strings.TrimSpace(op))
		if op != "add" && op != "replace" && op != "remove" {
			return nil, badRequest("invalidSyntax", "unsupported op %q", m["op"])
		}
		path, _ := m["path"].(string)
		ops = append(ops, patchOp{Op: op, Path: strings.TrimSpace(path), Value: m["value"]})
	}
	return ops, nil
}

// stripURN removes a schema URN prefix such as the enterprise extension from a path.
func stripURN(path string) string {
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "urn:") {
		if i := strings.LastIndex(path, ":"); i >= 0 {
			return path[i+1:]
		}
	}
	return path
}

func parsePath(path string) (filter.Path, error) {
	p, err := filter.ParsePath([]byte(stripURN(path)))
	if err != nil {
		return filter.Path{}, badRequest("invalidPath", "invalid path %q", path)
	}
	return p, nil
}

func applyUserPatch(d *userDoc, ops []patchOp) error {
	for _, op := range ops {
		if op.Path == "" {
			m, ok := op.Value.(map[string]any)
			if !ok || op.Op == "remove" {
				return badRequest("invalidSyntax", "an operation without a path needs an object value")
			}
			for k, v := range m {
				if err := applyUserPath(d, patchOp{Op: op.Op, Path: k, Value: v}); err != nil {
					return err
				}
			}
			continue
		}
		if err := applyUserPath(d, op); err != nil {
			return err
		}
	}
	if strings.TrimSpace(d.UserName) == "" {
		return badRequest("invalidValue", "userName is required")
	}
	return nil
}

func applyUserPath(d *userDoc, op patchOp) error {
	p, err := parsePath(op.Path)
	if err != nil {
		return err
	}
	attr := strings.ToLower(p.AttributePath.AttributeName)
	sub := strings.ToLower(p.SubAttributeName())
	if sub == "" && p.AttributePath.SubAttribute != nil {
		sub = strings.ToLower(p.AttributePath.SubAttributeName())
	}
	remove := op.Op == "remove"
	switch attr {
	case "username":
		if remove {
			return badRequest("mutability", "userName cannot be removed")
		}
		return d.setField("userName", op.Value)
	case "externalid":
		if remove {
			d.ExternalID = ""
			return nil
		}
		return d.setField("externalId", op.Value)
	case "displayname":
		if remove {
			d.DisplayName = ""
			return nil
		}
		return d.setField("displayName", op.Value)
	case "active":
		if remove {
			d.Active = false
			return nil
		}
		return d.setField("active", op.Value)
	case "name":
		return patchName(d, sub, op)
	case "emails":
		return patchEmails(d, p, sub, op)
	}
	return nil
}

func patchName(d *userDoc, sub string, op patchOp) error {
	if sub == "" {
		if op.Op == "remove" {
			d.Given, d.Family, d.Formatted = "", "", ""
			return nil
		}
		return d.setField("name", op.Value)
	}
	value := ""
	if op.Op != "remove" {
		var err error
		if value, err = asString(op.Value, "name."+sub); err != nil {
			return err
		}
	}
	switch sub {
	case "givenname":
		d.Given = value
	case "familyname":
		d.Family = value
	case "formatted":
		d.Formatted = value
	}
	return nil
}

func patchEmails(d *userDoc, p filter.Path, sub string, op patchOp) error {
	if p.ValueExpression == nil {
		return patchEmailList(d, sub, op)
	}
	matches := func(e email) bool { return matchEmail(p.ValueExpression, e) }
	if op.Op == "remove" {
		d.Emails = slices.DeleteFunc(d.Emails, matches)
		return nil
	}
	idx := slices.IndexFunc(d.Emails, matches)
	if idx < 0 {
		e := email{Primary: len(d.Emails) == 0}
		seedEmail(&e, p.ValueExpression)
		d.Emails = append(d.Emails, e)
		idx = len(d.Emails) - 1
	}
	if sub == "" {
		list, err := parseEmails(op.Value)
		if err != nil || len(list) != 1 {
			return badRequest("invalidValue", "emails needs one object")
		}
		d.Emails[idx] = list[0]
		return nil
	}
	return setEmailField(&d.Emails[idx], sub, op.Value)
}

func patchEmailList(d *userDoc, sub string, op patchOp) error {
	if sub != "" {
		if len(d.Emails) == 0 {
			d.Emails = []email{{Primary: true, Type: "work"}}
		}
		if op.Op == "remove" {
			return setEmailField(&d.Emails[0], sub, "")
		}
		return setEmailField(&d.Emails[0], sub, op.Value)
	}
	switch op.Op {
	case "remove":
		d.Emails = nil
	case "replace":
		list, err := parseEmails(op.Value)
		if err != nil {
			return err
		}
		d.Emails = list
	default:
		list, err := parseEmails(op.Value)
		if err != nil {
			return err
		}
		for _, e := range list {
			if i := slices.IndexFunc(d.Emails, func(x email) bool { return strings.EqualFold(x.Value, e.Value) }); i >= 0 {
				d.Emails[i] = e
			} else {
				d.Emails = append(d.Emails, e)
			}
		}
	}
	return nil
}

func setEmailField(e *email, sub string, v any) error {
	switch sub {
	case "value":
		s, err := asString(v, "emails.value")
		e.Value = s
		return err
	case "type":
		s, err := asString(v, "emails.type")
		e.Type = s
		return err
	case "primary":
		b, err := parseBool(v)
		e.Primary = b
		return err
	}
	return nil
}

func emailAttr(e email, name string) (any, bool) {
	switch strings.ToLower(name) {
	case "value":
		return e.Value, true
	case "type":
		return e.Type, true
	case "primary":
		return e.Primary, true
	}
	return nil, false
}

// matchEmail evaluates a value filter such as type eq "work" on one e-mail entry.
func matchEmail(expr filter.Expression, e email) bool {
	return evalOn(expr, func(attr, sub string) []any {
		if v, ok := emailAttr(e, attr); ok {
			return []any{v}
		}
		return nil
	})
}

func seedEmail(e *email, expr filter.Expression) {
	if ae, ok := expr.(*filter.AttributeExpression); ok && ae.Operator == filter.EQ {
		_ = setEmailField(e, strings.ToLower(ae.AttributePath.AttributeName), ae.CompareValue)
	}
}

func parseMembers(v any) ([]string, error) {
	var items []any
	switch t := v.(type) {
	case []any:
		items = t
	case map[string]any:
		items = []any{t}
	case nil:
		return nil, nil
	default:
		return nil, badRequest("invalidValue", "members must be a list")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		m, err := asObject(item, "members")
		if err != nil {
			return nil, err
		}
		id, _ := m["value"].(string)
		if id == "" {
			return nil, badRequest("invalidValue", "members.value is required")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// groupDoc is the SCIM view of a group.
type groupDoc struct {
	DisplayName string
	ExternalID  string
	Members     []string
}

func parseGroup(body map[string]any) (*groupDoc, error) {
	d := &groupDoc{}
	for k, v := range body {
		if err := d.setField(k, v); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(d.DisplayName) == "" {
		return nil, badRequest("invalidValue", "displayName is required")
	}
	return d, nil
}

func (d *groupDoc) setField(key string, v any) error {
	var err error
	switch strings.ToLower(key) {
	case "displayname":
		d.DisplayName, err = asString(v, "displayName")
	case "externalid":
		d.ExternalID, err = asString(v, "externalId")
	case "members":
		d.Members, err = parseMembers(v)
	}
	return err
}

func applyGroupPatch(d *groupDoc, ops []patchOp) error {
	for _, op := range ops {
		if op.Path == "" {
			m, ok := op.Value.(map[string]any)
			if !ok || op.Op == "remove" {
				return badRequest("invalidSyntax", "an operation without a path needs an object value")
			}
			for k, v := range m {
				if err := applyGroupPath(d, patchOp{Op: op.Op, Path: k, Value: v}); err != nil {
					return err
				}
			}
			continue
		}
		if err := applyGroupPath(d, op); err != nil {
			return err
		}
	}
	return nil
}

func applyGroupPath(d *groupDoc, op patchOp) error {
	p, err := parsePath(op.Path)
	if err != nil {
		return err
	}
	switch strings.ToLower(p.AttributePath.AttributeName) {
	case "displayname":
		if op.Op == "remove" {
			return badRequest("mutability", "displayName cannot be removed")
		}
		return d.setField("displayName", op.Value)
	case "externalid":
		if op.Op == "remove" {
			d.ExternalID = ""
			return nil
		}
		return d.setField("externalId", op.Value)
	case "members":
		return patchMembers(d, p, op)
	}
	return nil
}

func patchMembers(d *groupDoc, p filter.Path, op patchOp) error {
	if p.ValueExpression != nil {
		if op.Op != "remove" {
			return badRequest("invalidPath", "a members filter is only valid for remove")
		}
		d.Members = slices.DeleteFunc(d.Members, func(id string) bool {
			return evalOn(p.ValueExpression, func(attr, _ string) []any {
				if strings.EqualFold(attr, "value") {
					return []any{id}
				}
				return nil
			})
		})
		return nil
	}
	ids, err := parseMembers(op.Value)
	if err != nil {
		return err
	}
	switch op.Op {
	case "replace":
		d.Members = ids
	case "remove":
		if len(ids) == 0 {
			d.Members = nil
			return nil
		}
		d.Members = slices.DeleteFunc(d.Members, func(id string) bool { return slices.Contains(ids, id) })
	default:
		for _, id := range ids {
			if !slices.Contains(d.Members, id) {
				d.Members = append(d.Members, id)
			}
		}
	}
	return nil
}
