// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"cmp"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// PriorityFromAPI is a message's priority as the API names it
// (MessagePriority), for chat's postMessage and a module that posts later
// (scheduled messages); none is standard.
func PriorityFromAPI(in *api.MessagePriority) chat.Priority {
	if in == nil {
		return chat.Priority{}
	}
	out := chat.Priority{RequestAck: in.RequestAck != nil && *in.RequestAck}
	if in.Level != api.MessagePriorityLevelStandard {
		out.Level = chat.PriorityLevel(in.Level)
	}
	return out
}

// PriorityToAPI is a priority as the API shows it, nil for a standard one
// that asks for no acknowledgement.
func PriorityToAPI(p chat.Priority) *api.MessagePriority {
	if p == (chat.Priority{}) {
		return nil
	}
	return &api.MessagePriority{Level: api.MessagePriorityLevel(cmp.Or(string(p.Level), "standard")), RequestAck: new(p.RequestAck)}
}
