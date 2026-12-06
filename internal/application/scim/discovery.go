package scim

// ServiceProviderConfig describes what this server supports (RFC 7643 section 5).
func (s *Service) ServiceProviderConfig(base string) map[string]any {
	return map[string]any{
		"schemas":          []string{SchemaSPConfig},
		"documentationUri": "https://github.com/clearml/clearml-server/blob/master/docs/auth/sso-scim.md",
		"patch":            map[string]any{"supported": true},
		"bulk":             map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":           map[string]any{"supported": true, "maxResults": s.maxResults()},
		"changePassword":   map[string]any{"supported": false},
		"sort":             map[string]any{"supported": false},
		"etag":             map[string]any{"supported": false},
		"authenticationSchemes": []map[string]any{{
			"type": "oauthbearertoken", "name": "OAuth Bearer Token", "primary": true,
			"description": "Authentication scheme using the OAuth Bearer Token Standard",
			"specUri":     "https://www.rfc-editor.org/info/rfc6750",
		}},
		"meta": map[string]any{"resourceType": "ServiceProviderConfig", "location": base + "/ServiceProviderConfig"},
	}
}

// ResourceTypes lists the User and Group resource types.
func (s *Service) ResourceTypes(base string) []map[string]any {
	mk := func(id, endpoint, schema, desc string) map[string]any {
		return map[string]any{
			"schemas": []string{SchemaResourceType}, "id": id, "name": id, "endpoint": endpoint, "schema": schema,
			"description": desc, "meta": map[string]any{"resourceType": "ResourceType", "location": base + "/ResourceTypes/" + id},
		}
	}
	return []map[string]any{
		mk("User", "/Users", SchemaUser, "User Account"),
		mk("Group", "/Groups", SchemaGroup, "Group"),
	}
}

func attr(name, typ string, multi, required bool, uniq, mutability, desc string, sub ...map[string]any) map[string]any {
	a := map[string]any{
		"name": name, "type": typ, "multiValued": multi, "required": required, "caseExact": false,
		"mutability": mutability, "returned": "default", "uniqueness": uniq, "description": desc,
	}
	if len(sub) > 0 {
		a["subAttributes"] = sub
	}
	return a
}

// Schemas returns the supported subset of the User and Group schemas.
func (s *Service) Schemas(base string) []map[string]any {
	str := func(name, desc string) map[string]any {
		return attr(name, "string", false, false, "none", "readWrite", desc)
	}
	user := map[string]any{
		"schemas": []string{SchemaSchema}, "id": SchemaUser, "name": "User", "description": "User Account",
		"attributes": []map[string]any{
			attr("userName", "string", false, true, "server", "readWrite", "Unique identifier for the user, typically the e-mail address"),
			attr("externalId", "string", false, false, "none", "readWrite", "Identifier assigned by the provisioning client"),
			attr("name", "complex", false, false, "none", "readWrite", "The components of the user's name",
				str("formatted", "Full name"), str("givenName", "Given name"), str("familyName", "Family name")),
			str("displayName", "Name shown in ClearML"),
			attr("emails", "complex", true, false, "none", "readWrite", "E-mail addresses; the primary one is used",
				str("value", "Address"), str("type", "work"), attr("primary", "boolean", false, false, "none", "readWrite", "Primary address")),
			attr("active", "boolean", false, false, "none", "readWrite", "false stops sign-in and API access"),
			attr("groups", "complex", true, false, "none", "readOnly", "Groups the user belongs to",
				str("value", "Group id"), str("display", "Group name")),
		},
		"meta": map[string]any{"resourceType": "Schema", "location": base + "/Schemas/" + SchemaUser},
	}
	group := map[string]any{
		"schemas": []string{SchemaSchema}, "id": SchemaGroup, "name": "Group", "description": "Group",
		"attributes": []map[string]any{
			attr("displayName", "string", false, true, "server", "readWrite", "Group name; maps to a ClearML role when configured"),
			str("externalId", "Identifier assigned by the provisioning client"),
			attr("members", "complex", true, false, "none", "readWrite", "Members of the group",
				str("value", "User id"), str("display", "User name")),
		},
		"meta": map[string]any{"resourceType": "Schema", "location": base + "/Schemas/" + SchemaGroup},
	}
	return []map[string]any{user, group}
}
