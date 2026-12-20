// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"strings"
	"testing"
)

var (
	removedField = APIChange{ID: "response-required-property-removed", Text: "removed `items`", Level: LevelBreaking, Operation: "GET", Path: "/inbox"}
	addedRoute   = APIChange{ID: "endpoint-added", Text: "endpoint added", Level: LevelInfo, Operation: "GET", Path: "/pins"}
)

func TestParseAPIChanges(t *testing.T) {
	raw := `[{"id":"endpoint-added","text":"endpoint added","level":1,"operation":"GET","path":"/pins","section":"paths"}]`
	got, err := ParseAPIChanges([]byte(raw))
	if err != nil || len(got) != 1 || got[0] != addedRoute {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := ParseAPIChanges([]byte("not json")); err == nil {
		t.Error("garbage parses")
	}
}

func TestCheckAPI(t *testing.T) {
	plain := []Commit{{Hash: "a1", Text: "feat(chat): pin a thread", Files: []string{"api/modules/chat.yaml"}}}
	marked := []Commit{plain[0], {Hash: "b2", Text: "feat(inbox)!: list by thread\n\nBREAKING CHANGE: read items from threads",
		Files: []string{"api/core.yaml", "internal/chat/inbox.go"}}}
	elsewhere := []Commit{plain[0], {Hash: "c3", Text: "feat(deploy)!: one network\n\nBREAKING CHANGE: recreate the stack",
		Files: []string{"deploy/compose/compose.yaml"}}}
	for _, tc := range []struct {
		name    string
		changes []APIChange
		commits []Commit
		fails   bool
	}{
		{"no change", nil, plain, false},
		{"only additions", []APIChange{addedRoute}, plain, false},
		{"a break nobody marked", []APIChange{addedRoute, removedField}, plain, true},
		{"a break a commit of api/ marks", []APIChange{removedField}, marked, false},
		{"a break only a commit outside api/ marks", []APIChange{removedField}, elsewhere, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckAPI(tc.changes, tc.commits)
			if (err != nil) != tc.fails {
				t.Fatalf("err = %v", err)
			}
			if !tc.fails {
				return
			}
			msg := err.Error()
			if !strings.Contains(msg, "GET /inbox: removed `items`") || strings.Contains(msg, "/pins") || !strings.Contains(msg, apiRule) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestCheckVersion(t *testing.T) {
	breaking := []APIChange{removedField}
	plain := []Commit{{Hash: "a1", Text: "fix(web): keep the draft"}}
	// A break oasdiff cannot see (MCP, webhooks, A2A, federation) shows
	// only as the marked commit.
	marked := []Commit{{Hash: "b2", Text: "feat(mcp)!: one tool per module\n\nBREAKING CHANGE: call the module's tool"}}
	for _, tc := range []struct {
		changes       []APIChange
		commits       []Commit
		base, version string
		fails         bool
	}{
		{breaking, plain, "v0.1.34", "v0.1.35", true},
		{breaking, plain, "v0.1.34", "v0.2.0", false},
		{breaking, plain, "v0.1.34", "v1.0.0", false},
		{breaking, plain, "v1.2.3", "v1.3.0", true},
		{breaking, plain, "v1.2.3", "v2.0.0", false},
		{[]APIChange{addedRoute}, plain, "v0.1.34", "v0.1.35", false},
		{nil, marked, "v0.1.34", "v0.1.35", true},
		{nil, marked, "v0.1.34", "v0.2.0", false},
		{breaking, plain, "", "v0.1.0", false},
		{breaking, plain, "v0.1.34", "0.2", true},
		// A pre-release is checked as its release, against the last release.
		{breaking, plain, "v0.4.7", "v0.4.8-beta.1", true},
		{breaking, plain, "v0.4.7", "v0.5.0-beta.2", false},
		{breaking, plain, "v0.4.7", "v0.5.0-beta.0", true},
		{breaking, plain, "v0.4.7", "v0.4.8-rc.1", true},
		{nil, marked, "v0.4.7", "v0.4.8-rc.2", true},
		{breaking, plain, "v0.4.7", "v0.5.0-rc.1", false},
		{breaking, plain, "v1.2.3", "v2.0.0-rc.1", false},
		{breaking, plain, "v0.4.7", "v0.5.0-rc.0", true},
		{breaking, plain, "v0.4.7", "v0.5.0-alpha.1", true},
	} {
		err := CheckVersion(tc.changes, tc.commits, tc.base, tc.version)
		if (err != nil) != tc.fails {
			t.Errorf("%s → %s: %v", tc.base, tc.version, err)
		}
	}
}

func TestSectionListsAPIChangesBreakingFirst(t *testing.T) {
	warning := APIChange{Text: "removed `name` from the request", Level: LevelWarning, Operation: "PUT", Path: "/apps/{tool}"}
	schema := APIChange{Text: "removed the schema `Old<T>`", Level: LevelInfo}
	got, err := Section(Release{Version: "v0.2.0", Date: "2027-01-15", API: []APIChange{addedRoute, schema, warning, removedField}})
	if err != nil {
		t.Fatal(err)
	}
	want := "\n### API changes\n\n" +
		"- **Breaking:** `GET /inbox`: removed `items`\n" +
		"- **Warning:** `PUT /apps/{tool}`: removed `name` from the request\n" +
		"- `GET /pins`: endpoint added\n" +
		"- removed the schema `Old&lt;T&gt;`\n"
	if !strings.HasSuffix(got, want) {
		t.Errorf("section:\n%s", got)
	}
}
