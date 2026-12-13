// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol_test

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/protocol"
)

func TestPathsAsTheProvidersWriteThem(t *testing.T) {
	cases := map[string]protocol.Path{
		"active":                       {Attr: "active"},
		"name.givenName":               {Attr: "name", Sub: "givenName"},
		`emails[type eq "work"].value`: {Attr: "emails", Sub: "value", Filter: &protocol.Filter{Attr: "type", Value: "work"}},
		`members[value eq "2819c223"]`: {Attr: "members", Filter: &protocol.Filter{Attr: "value", Value: "2819c223"}},
		"urn:ietf:params:scim:schemas:core:2.0:User:userName": {Attr: "userName"},
		"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department": {
			Attr: "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department", Extension: true},
	}
	for raw, want := range cases {
		got, err := protocol.ParsePath(raw)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v; want %+v", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "emails[type eq \"work\"", "emails[type sw \"w\"]", "a b", "emails[type eq \"work\"]x"} {
		if _, err := protocol.ParsePath(bad); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}

func TestOnlyEqFiltersAreRead(t *testing.T) {
	f, err := protocol.ParseFilter(`userName eq "dana@example.org"`)
	if err != nil || f != (protocol.Filter{Attr: "userName", Value: "dana@example.org"}) {
		t.Fatalf("%+v, %v", f, err)
	}
	for _, bad := range []string{`userName sw "d"`, `userName eq "d" and active eq true`, `userName eq d`, `eq "x"`} {
		if _, err := protocol.ParseFilter(bad); err == nil {
			t.Errorf("%q was read", bad)
		} else if e, ok := protocol.AsError(err); !ok || e.Type != protocol.InvalidFilter {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func patch(t *testing.T, resource map[string]any, ops string) {
	t.Helper()
	parsed, err := protocol.ParsePatch([]byte(`{"schemas":["` + protocol.SchemaPatch + `"],"Operations":` + ops + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.Apply(resource, parsed); err != nil {
		t.Fatal(err)
	}
}

func TestEntrasOperationsApply(t *testing.T) {
	r := decode(t, `{"userName":"eva@contoso.example","externalId":"x","active":true,"name":{"formatted":"Eva","givenName":"Eva"},
		"emails":[{"value":"eva@contoso.example","type":"work"}]}`)
	patch(t, r, `[{"op":"Replace","value":{"active":"False","displayName":"Eva E.","name.familyName":"E."}},
		{"op":"Add","path":"emails[type eq \"home\"].value","value":"eva@home.example"},
		{"op":"Replace","path":"name","value":{"givenName":"Evie"}}]`)
	u, err := protocol.UserOf(r)
	if err != nil || u.Active || u.DisplayName != "Eva E." {
		t.Fatalf("%+v, %v", u, err)
	}
	if emails := r["emails"].([]any); len(emails) != 2 {
		t.Fatalf("a filtered add appends: %v", emails)
	}
	if name := r["name"].(map[string]any); name["familyName"] != "E." || name["givenName"] != "Evie" || name["formatted"] != "Eva" {
		t.Fatalf("a complex replace keeps the other sub-attributes: %v", name)
	}
}

func TestMembersAreAddedOnceAndRemovedByValueOrFilter(t *testing.T) {
	r := decode(t, `{"displayName":"Sales","members":[{"value":"a"}]}`)
	patch(t, r, `[{"op":"add","path":"members","value":[{"value":"a"},{"value":"b"},{"value":"c"}]},
		{"op":"remove","path":"members","value":[{"value":"a"}]},
		{"op":"remove","path":"members[value eq \"b\"]"}]`)
	if got := r["members"].([]any); len(got) != 1 || got[0].(map[string]any)["value"] != "c" {
		t.Fatalf("members %v", got)
	}
	patch(t, r, `[{"op":"replace","path":"members","value":[{"value":"d"}]}]`)
	if got := r["members"].([]any); len(got) != 1 || got[0].(map[string]any)["value"] != "d" {
		t.Fatalf("a replace sets the list: %v", got)
	}
}

func TestARemoveNeedsAPathAndAnUnknownOpIsRefused(t *testing.T) {
	for _, ops := range []string{`[{"op":"remove","value":{"active":false}}]`, `[{"op":"move","path":"active"}]`} {
		parsed, err := protocol.ParsePatch([]byte(`{"Operations":` + ops + `}`))
		if err == nil {
			err = protocol.Apply(map[string]any{}, parsed)
		}
		if _, ok := protocol.AsError(err); !ok {
			t.Errorf("%s: %v", ops, err)
		}
	}
	if _, err := protocol.ParsePatch([]byte(`{"Operations":[]}`)); err == nil {
		t.Error("an empty PatchOp was read")
	}
}

func TestAUserNeedsItsNameAndIdAndAGroupItsMembersIds(t *testing.T) {
	if _, err := protocol.UserOf(decode(t, `{"userName":"a@example.org"}`)); err == nil {
		t.Error("a user without externalId")
	}
	if _, err := protocol.UserOf(decode(t, `{"userName":"a@example.org","externalId":"1","active":"maybe"}`)); err == nil {
		t.Error("active maybe")
	}
	u, err := protocol.UserOf(decode(t, `{"userName":"a@example.org","externalId":"1","name":{"givenName":"Ann","familyName":"Lee"}}`))
	if err != nil || u.DisplayName != "Ann Lee" || !u.Active {
		t.Errorf("%+v, %v", u, err)
	}
	if _, err := protocol.GroupOf(decode(t, `{"displayName":"x","members":[{"value":"not-an-id"}]}`)); err == nil {
		t.Error("a member that is no id")
	}
}

func TestTheDiscoveryNamesOnlyWhatIsSupported(t *testing.T) {
	c := protocol.ServiceProviderConfig("https://chat.example/api/v1/scim/v2", "")
	if c["patch"].(map[string]any)["supported"] != true || c["bulk"].(map[string]any)["supported"] != false || c["etag"].(map[string]any)["supported"] != false {
		t.Fatalf("config %v", c)
	}
	if types := protocol.ResourceTypes("b"); len(types) != 2 || types[0]["endpoint"] != "/Users" {
		t.Fatalf("types %v", types)
	}
	if schemas := protocol.Schemas("b"); len(schemas) != 2 || schemas[0]["id"] != protocol.SchemaUser {
		t.Fatalf("schemas %v", schemas)
	}
}
