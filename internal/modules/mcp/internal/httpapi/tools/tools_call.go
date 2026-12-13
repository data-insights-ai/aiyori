// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// The video call tool (internal/modules/meetings: createMeetingCall).

type callIn struct {
	To     string `json:"to,omitempty" jsonschema:"#channel or @person or an id; may be left out with thread"`
	Title  string `json:"title,omitempty" jsonschema:"max=200,The call's title in its card"`
	Thread string `json:"thread,omitempty" jsonschema:"Post the card in the thread of this message"`
}

type callOut struct {
	Conversation string `json:"conversation"`
	Join         string `json:"join"`
	Message      string `json:"message"`
}

func (o *ops) startCall(ctx context.Context, in callIn) (callOut, error) {
	l := newLookup(ctx, o)
	c, err := l.target(in.To, in.Thread)
	if err != nil {
		return callOut{}, err
	}
	body := map[string]any{}
	if in.Title != "" {
		body["title"] = in.Title
	}
	if in.Thread != "" {
		body["threadRootId"] = in.Thread
	}
	call, err := fetch[api.MeetingCall](ctx, o, "createMeetingCall", map[string]any{"channelId": c.Id.String(), "body": body})
	if err != nil {
		return callOut{}, err
	}
	return callOut{Conversation: l.label(c), Join: call.JoinUrl, Message: call.MessageId.String()}, nil
}
