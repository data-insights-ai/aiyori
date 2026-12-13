// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"maps"
	"slices"
	"testing"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The workspace tools and run read the conversation as the asker, so a
// key with chat:write but without chat:read is not offered them.
func TestAKeyWithoutChatReadIsNotOfferedTheWorkspace(t *testing.T) {
	offered := func(scopes ...string) []string {
		tools := map[string]Tool{
			"read_file":  {Spec: runs.ToolSpec{Name: "read_file"}, Needs: identity.ScopeChatRead, NeedsRead: true},
			"write_file": {Spec: runs.ToolSpec{Name: "write_file"}, Needs: identity.ScopeChatWrite, NeedsRead: true},
			"run":        {Spec: runs.ToolSpec{Name: "run"}, Needs: identity.ScopeChatWrite, NeedsRead: true},
			"web_fetch":  {Spec: runs.ToolSpec{Name: "web_fetch"}, Needs: identity.ScopeChatWrite},
		}
		ForAsker(identity.Principal{KeyID: uuid.NewV7(), Scopes: scopes}, tools)
		return slices.Sorted(maps.Keys(tools))
	}
	if got := offered(identity.ScopeChatWrite); !slices.Equal(got, []string{"web_fetch"}) {
		t.Errorf("chat:write alone: %v", got)
	}
	if got := offered(identity.ScopeChatWrite, identity.ScopeChatRead); len(got) != 4 {
		t.Errorf("chat:write and chat:read: %v", got)
	}
}
