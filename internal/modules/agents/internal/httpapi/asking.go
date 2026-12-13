// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"strings"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// conversation is where an agent talks to the assistant: a channel, a
// thread of one, or, when the agent names neither, the key's account's
// direct conversation with the assistant.
type conversation struct {
	channel, root string
}

// The forms of a conversation's id (A2A's contextId, AG-UI's threadId).
const (
	channelPrefix = "channel:"
	threadPrefix  = "thread:"
)

// conversationOf reads a conversation's id. Anything else, an id the
// client made up among them, is the direct conversation.
func conversationOf(id string) conversation {
	switch {
	case strings.HasPrefix(id, channelPrefix):
		if ch, err := uuid.Parse(strings.TrimPrefix(id, channelPrefix)); err == nil {
			return conversation{channel: ch.String()}
		}
	case strings.HasPrefix(id, threadPrefix):
		ch, root, _ := strings.Cut(strings.TrimPrefix(id, threadPrefix), ":")
		c, err1 := uuid.Parse(ch)
		r, err2 := uuid.Parse(root)
		if err1 == nil && err2 == nil {
			return conversation{channel: c.String(), root: r.String()}
		}
	}
	return conversation{}
}

// id is the conversation's id as the agent names it next time.
func (c conversation) id() string {
	if c.root != "" {
		return threadPrefix + c.channel + ":" + c.root
	}
	return channelPrefix + c.channel
}

// conversationOfReply is where an answer is: its thread, or the channel
// for one in a direct conversation's main line.
func conversationOfReply(m api.Message) conversation {
	c := conversation{channel: m.ChannelId.String()}
	if m.ThreadRootId != nil {
		c.root = m.ThreadRootId.String()
	}
	return c
}

// errNotAsked is a message that did not ask the assistant: it is not a
// member of the conversation, disabled, or the channel's assistant mode
// is off. Its text is the agent's to read.
var errNotAsked = errors.New("the message did not ask the assistant: it is not a member of this conversation, it is disabled, or assistants are off there")

// asker posts what an agent says, asking the assistant.
type asker struct{ ops ops }

// ask posts text as the caller in c, asking assistant: a mention in a
// channel or thread, any message in the direct conversation, declaring
// the hops that led to it (agentHops), so the answer's run starts that
// deep in the chain of agents. It returns the answer.
func (a asker) ask(ctx context.Context, assistant api.DirectoryEntry, c conversation, text string, hops int) (api.Message, error) {
	if c.channel == "" {
		dm, err := a.ops.direct(ctx, assistant.Id)
		if err != nil {
			return api.Message{}, err
		}
		c.channel = dm.Id.String()
	} else {
		text = "<@" + assistant.Id.String() + "> " + text
	}
	in := api.NewMessage{Markdown: text}
	if hops > 0 {
		in.AgentHops = &hops
	}
	if c.root != "" {
		root, err := uuid.Parse(c.root)
		if err != nil {
			return api.Message{}, err
		}
		in.ThreadRootId = new(types.UUID(root))
	}
	posted, err := a.ops.post(ctx, c.channel, in)
	if err != nil {
		return api.Message{}, err
	}
	if posted.Answers == nil {
		return api.Message{}, errNotAsked
	}
	for _, reply := range *posted.Answers {
		m, err := a.ops.message(ctx, reply.String())
		if err != nil {
			return api.Message{}, err
		}
		if m.AuthorId == assistant.Id {
			return m, nil
		}
	}
	return api.Message{}, errNotAsked
}

// pending is the confirmation an answer waits for, if any.
func pending(ctx context.Context, o ops, reply api.Message) (*api.AssistantConfirmation, error) {
	list, err := o.confirmations(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range list.Items {
		if c.ReplyId == reply.Id && c.State == api.AssistantConfirmationStatePending {
			return &c, nil
		}
	}
	return nil, nil
}

// settled says an answer needs nothing more from Aiyori to be told: it
// closed, or it waits for the person to confirm a call.
func settled(m api.Message) bool {
	if m.Answer == nil {
		return true
	}
	switch m.Answer.State {
	case api.AnswerStateDone, api.AnswerStateFailed:
		return true
	case api.AnswerStateWaiting:
		return m.Answer.WaitingFor != nil && *m.Answer.WaitingFor == api.AnswerWaitingForConfirmation
	}
	return false
}
