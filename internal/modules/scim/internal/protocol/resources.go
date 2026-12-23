// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol

import (
	"encoding/json/v2"
	"strings"
	"time"
	"uuid"
)

// MaxBody bounds a request's body, as the route's x-body-limit does.
const MaxBody = 256 << 10

// Meta is what a resource's meta names: its kind, times and address.
type Meta struct {
	Created, Modified time.Time
	Location          string
}

// User is what the service keeps of a SCIM User.
type User struct {
	ID                                uuid.UUID
	ExternalID, UserName, DisplayName string
	// Title is SCIM's title (the position); nil when the resource has none.
	Title  *string
	Active bool
}

// Group is what the service keeps of a SCIM Group.
type Group struct {
	ID                      uuid.UUID
	ExternalID, DisplayName string
	Members                 []uuid.UUID
}

// Decode reads a resource's JSON object.
func Decode(body []byte) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil || out == nil {
		return nil, refuse(InvalidSyntax, "the body is no JSON object")
	}
	return out, nil
}

// UserResource is u as SCIM writes it, which PATCH applies to too.
func UserResource(u User, m Meta) map[string]any {
	out := map[string]any{
		"schemas": []any{SchemaUser}, "id": u.ID.String(), "userName": u.UserName, "displayName": u.DisplayName,
		"name":   map[string]any{"formatted": u.DisplayName},
		"emails": []any{map[string]any{"value": u.UserName, "type": "work", "primary": true}},
		"active": u.Active, "meta": meta("User", m),
	}
	if u.Title != nil {
		out["title"] = *u.Title
	}
	if u.ExternalID != "" {
		out["externalId"] = u.ExternalID
	}
	return out
}

// GroupResource is g as SCIM writes it; without members when the request
// excludes them (excludedAttributes=members, as Entra asks).
func GroupResource(g Group, m Meta, userLocation func(uuid.UUID) string, members bool) map[string]any {
	out := map[string]any{"schemas": []any{SchemaGroup}, "id": g.ID.String(), "displayName": g.DisplayName, "meta": meta("Group", m)}
	if g.ExternalID != "" {
		out["externalId"] = g.ExternalID
	}
	if members {
		list := make([]any, len(g.Members))
		for i, id := range g.Members {
			list[i] = map[string]any{"value": id.String(), "$ref": userLocation(id), "type": "User"}
		}
		out["members"] = list
	}
	return out
}

func meta(kind string, m Meta) map[string]any {
	return map[string]any{
		"resourceType": kind, "created": m.Created.UTC().Format(time.RFC3339), "lastModified": m.Modified.UTC().Format(time.RFC3339),
		"location": m.Location,
	}
}

// UserOf reads a User resource: userName and externalId, required unless
// it is inactive (a deactivation changes neither; a create checks them
// itself), the name from displayName, name.formatted or the given and family names,
// active true unless it says false (a boolean or Entra's "False").
func UserOf(r map[string]any) (User, error) {
	u := User{DisplayName: displayName(r), Active: true}
	if v, _ := get(r, "title"); text(v) != "" {
		t := text(v)
		u.Title = &t
	}
	if v, ok := get(r, "active"); ok && v != nil {
		if u.Active, ok = boolean(v); !ok {
			return User{}, refuse(InvalidValue, "active: true or false")
		}
	}
	var err error
	if u.UserName, err = required(r, "userName"); err != nil && u.Active {
		return User{}, err
	}
	if u.ExternalID, err = required(r, "externalId"); err != nil && u.Active {
		return User{}, err
	}
	return u, nil
}

func required(r map[string]any, attr string) (string, error) {
	v, _ := get(r, attr)
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", refuse(InvalidValue, "%s: required", attr)
	}
	return s, nil
}

func displayName(r map[string]any) string {
	if v, _ := get(r, "displayName"); text(v) != "" {
		return text(v)
	}
	name, _ := get(r, "name")
	parts, _ := name.(map[string]any)
	if v, _ := get(parts, "formatted"); text(v) != "" {
		return text(v)
	}
	given, _ := get(parts, "givenName")
	family, _ := get(parts, "familyName")
	return strings.TrimSpace(text(given) + " " + text(family))
}

// boolean reads a boolean, or one Entra writes as a string.
func boolean(v any) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

// GroupOf reads a Group resource: displayName required, members by the
// ids of their User resources.
func GroupOf(r map[string]any) (Group, error) {
	var g Group
	var err error
	if g.DisplayName, err = required(r, "displayName"); err != nil {
		return Group{}, err
	}
	if v, _ := get(r, "externalId"); v != nil {
		g.ExternalID = text(v)
	}
	members, _ := get(r, "members")
	for _, el := range asList(members) {
		id, err := uuid.Parse(valueOf(el))
		if err != nil {
			return Group{}, refuse(InvalidValue, "members: each value is the id of a User")
		}
		g.Members = append(g.Members, id)
	}
	return g, nil
}
