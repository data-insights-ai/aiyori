// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol

// The discovery resources (RFC 7643, sections 5 to 7): what the service
// supports, its resource types and their schemas, with only the
// attributes it keeps, so a client (Microsoft's validator too) expects
// no others back.

// ServiceProviderConfig is the service's configuration under base, the
// endpoint's address: PATCH and filters (eq) yes, bulk, sorting, ETags
// and password changes no, a bearer token as authentication.
func ServiceProviderConfig(base, docs string) map[string]any {
	no := map[string]any{"supported": false}
	return map[string]any{
		"schemas": []any{SchemaConfig}, "documentationUri": docs,
		"patch": map[string]any{"supported": true}, "bulk": map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter": map[string]any{"supported": true, "maxResults": MaxPage}, "changePassword": no, "sort": no, "etag": no,
		"authenticationSchemes": []any{map[string]any{
			"type": "oauthbearertoken", "name": "Bearer token", "primary": true,
			"description": "The connection's token, which an admin creates in Aiyori (Administration, Provisioning).",
		}},
		"meta": map[string]any{"resourceType": "ServiceProviderConfig", "location": base + "/ServiceProviderConfig"},
	}
}

// MaxPage is the most resources one page lists.
const MaxPage = 100

// ResourceTypes are the User and Group types under base.
func ResourceTypes(base string) []map[string]any {
	kind := func(name, endpoint, schema string) map[string]any {
		return map[string]any{
			"schemas": []any{SchemaType}, "id": name, "name": name, "endpoint": endpoint, "schema": schema,
			"meta": map[string]any{"resourceType": "ResourceType", "location": base + "/ResourceTypes/" + name},
		}
	}
	return []map[string]any{kind("User", "/Users", SchemaUser), kind("Group", "/Groups", SchemaGroup)}
}

// Schemas are the User and Group schemas under base, with the attributes
// the service keeps.
func Schemas(base string) []map[string]any {
	attr := func(name, kind string, required bool, uniqueness string, subs ...map[string]any) map[string]any {
		// RFC 7643 section 7 gives every attribute a description; clients
		// (Microsoft's validator among them) read it without checking.
		a := map[string]any{
			"name": name, "type": kind, "multiValued": false, "required": required, "caseExact": false,
			"mutability": "readWrite", "returned": "default", "uniqueness": uniqueness, "description": name,
		}
		if kind == "reference" {
			a["referenceTypes"] = []any{"User"}
		}
		if len(subs) > 0 {
			a["subAttributes"] = subs
		}
		return a
	}
	multi := func(a map[string]any) map[string]any { a["multiValued"] = true; return a }
	// The one e-mail type a User carries (UserResource).
	work := func(a map[string]any) map[string]any { a["canonicalValues"] = []any{"work"}; return a }
	schema := func(id, name string, attrs ...map[string]any) map[string]any {
		return map[string]any{
			"schemas": []any{SchemaSchema}, "id": id, "name": name, "attributes": attrs,
			"meta": map[string]any{"resourceType": "Schema", "location": base + "/Schemas/" + id},
		}
	}
	user := schema(SchemaUser, "User",
		attr("userName", "string", true, "server"),
		attr("externalId", "string", true, "server"),
		attr("displayName", "string", false, "none"),
		attr("title", "string", false, "none"),
		attr("name", "complex", false, "none", attr("formatted", "string", false, "none")),
		multi(attr("emails", "complex", false, "none", attr("value", "string", false, "none"), work(attr("type", "string", false, "none")),
			attr("primary", "boolean", false, "none"))),
		attr("active", "boolean", false, "none"),
	)
	group := schema(SchemaGroup, "Group",
		attr("displayName", "string", true, "none"),
		attr("externalId", "string", false, "server"),
		multi(attr("members", "complex", false, "none", attr("value", "string", false, "none"), attr("$ref", "reference", false, "none"),
			attr("type", "string", false, "none"))),
	)
	return []map[string]any{user, group}
}
