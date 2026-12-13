// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

const channelID = "0199a5a4-0000-7000-8000-000000000001"

func messageID(n int) string { return fmt.Sprintf("0199a5a4-0000-7000-8001-%012d", n) }

// conversationAPI is a channel of n messages, listed newest first in
// pages, and counts the operations a call makes.
func conversationAPI(n int, calls *int) http.HandlerFunc {
	message := func(i int) map[string]any {
		return map[string]any{"id": messageID(i), "channelId": channelID, "authorId": "0199a5a4-0000-7000-8000-000000000002",
			"authorKind": "person", "createdAt": "2026-11-27T10:00:00Z", "deleted": false, "markdown": "m" + strconv.Itoa(i),
			"replyCount": 0, "attachments": []any{}, "reactions": []any{}}
	}
	channel := map[string]any{"id": channelID, "kind": "public", "name": "general", "topic": "", "encrypted": false,
		"createdBy": "0199a5a4-0000-7000-8000-000000000002", "createdAt": "2026-11-01T10:00:00Z", "archived": false, "unreadCount": 3}
	return func(w http.ResponseWriter, r *http.Request) {
		*calls++
		w.Header().Set("Content-Type", "application/json")
		var answer any = map[string]any{"items": []any{}}
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/messages"):
			from, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			var items []any
			for i := n - 1 - from; i >= 0 && len(items) < limit; i-- {
				items = append(items, message(i))
			}
			page := map[string]any{"items": items}
			if next := from + len(items); next < n {
				page["nextCursor"] = strconv.Itoa(next)
			}
			answer = page
		case strings.HasPrefix(p, "/api/v1/messages/"):
			i, _ := strconv.Atoi(p[len(p)-12:])
			answer = message(i)
		case p == "/api/v1/channels/"+channelID:
			answer = channel
		case p == "/api/v1/channels":
			answer = map[string]any{"items": []any{channel}}
		}
		_ = json.MarshalWrite(w, answer)
	}
}

var wide = httpapi.Settings{MaxAnswer: 4 << 20, MaxFile: 1 << 10, MaxCalls: 20}

// around finds a message far back, page by page, and shows the window
// around it, oldest first.
func TestReadingAroundAMessageFarBack(t *testing.T) {
	calls := 0
	res := rpcWith(t, wide, catalog(t), conversationAPI(1500, &calls), nil, "tools/call",
		map[string]any{"name": "read_conversation", "arguments": map[string]any{"around": messageID(700), "limit": 4}})
	got := answer(res)
	msgs, _ := got["messages"].([]any)
	var ids []string
	for _, m := range msgs {
		ids = append(ids, m.(map[string]any)["id"].(string))
	}
	if want := []string{messageID(699), messageID(700), messageID(701), messageID(702)}; fmt.Sprint(ids) != fmt.Sprint(want) {
		t.Errorf("around 700: %v, want %v (%v)", ids, want, got)
	}
}

// A call that would need more operations than its budget stops and says
// how to narrow it.
func TestACallStaysWithinItsBudget(t *testing.T) {
	calls := 0
	tight := wide
	tight.MaxCalls = 3
	res := rpcWith(t, tight, catalog(t), conversationAPI(1500, &calls), nil, "tools/call",
		map[string]any{"name": "read_conversation", "arguments": map[string]any{"around": messageID(10), "limit": 4}})
	got := answer(res)
	if msg, _ := got["error"].(string); !strings.Contains(msg, "narrow it") || calls > 3 {
		t.Errorf("%d operations: %v", calls, got)
	}
}

// Each operation of a call counts against the rate limits: over one, the
// call stops and says when to try again.
func TestEachOperationCountsAgainstTheRateLimit(t *testing.T) {
	calls, asked := 0, 0
	limited := wide
	limited.Limits = []kitmcp.CallLimit{func(*http.Request) (bool, time.Duration, error) {
		asked++
		return asked <= 2, 30 * time.Second, nil
	}}
	res := rpcWith(t, limited, catalog(t), conversationAPI(1500, &calls), nil, "tools/call",
		map[string]any{"name": "read_conversation", "arguments": map[string]any{"around": messageID(10), "limit": 4}})
	got := answer(res)
	if msg, _ := got["error"].(string); !strings.Contains(msg, "rate limit; try again in 30s") || calls != 2 {
		t.Errorf("%d operations: %v", calls, got)
	}
}
