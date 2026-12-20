// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// A script's run key reads its channel through MCP and is refused another
// channel, every write and every admin right, by the same operations as
// any key (docs/explanation/agent-tools.md); once deleted it reaches nothing.
func TestARunKeyReadsItsChannelThroughMCPAndNothingElse(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	if _, err := w.app.chatParts.Messages.Post(session, w.allowed, chat.NewMessage{Markdown: "the month's news"}); err != nil {
		t.Fatal(err)
	}
	run := uuid.NewV7()
	issued, err := w.app.parts.ServiceAccounts.IssueRunKey(t.Context(), serviceaccounts.RunKey{
		RunID: run, PersonID: w.owner, ChannelID: w.allowed, ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	// An admin's run key reads as the person, never as an admin.
	if slices.ContainsFunc(issued.Key.Scopes, identity.IsAdminScope) || len(issued.Key.Scopes) == 0 {
		t.Errorf("run key scopes %v", issued.Key.Scopes)
	}
	key := issued.Token
	read := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#allowed"})
	if msgs, _ := read["messages"].([]any); len(msgs) != 1 || !strings.Contains(msgs[0].(map[string]any)["text"].(string), "news") {
		t.Errorf("its channel: %v", read)
	}
	if other := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#other"}); other["error"] == nil {
		t.Errorf("another channel: %v, want an error", other)
	}
	listed := w.listed(t, key)
	for _, write := range []string{"send_message", "upload_file", "schedule_message", "remind_me", "set_status"} {
		if listed[write] {
			t.Errorf("a run key is offered %s", write)
		}
	}
	posted := w.tool(t, key, "call_api", map[string]any{"operation": "postMessage",
		"arguments": map[string]any{"channelId": w.allowed.String(), "body": map[string]any{"markdown": "x"}}})
	if posted["status"] != 403.0 {
		t.Errorf("a write in its channel: %v, want 403", posted)
	}
	if rec := w.callWith(t, key, http.MethodPost, "/channels/"+w.allowed.String()+"/messages", `{"markdown":"x"}`); rec.Code != http.StatusForbidden {
		t.Errorf("a write over HTTP: %d, want 403", rec.Code)
	}
	if err := w.app.parts.ServiceAccounts.DeleteRunKey(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	if code, _ := w.rpc(t, "Bearer "+key, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("after the run: %d, want 401", code)
	}
}
