// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// writeIn is a writing tool's input.
type writeIn struct {
	Account  string   `json:"account"`
	MailID   string   `json:"mailId"`
	ThreadID string   `json:"threadId"`
	ReplyAll bool     `json:"replyAll"`
	To       []string `json:"to"`
	Cc       []string `json:"cc"`
	Subject  string   `json:"subject"`
	Text     string   `json:"text"`
	Add      []string `json:"add"`
	Remove   []string `json:"remove"`
}

// write drafts, sends or labels a mail for the run's person, who
// confirmed the call (the assistant module asks them first), in the
// mailbox the input or a Gmail link names.
func (t Tools) write(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	var in writeIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "the mail's fields as the schema names them"))
	}
	w := google.ToolWriter(at)
	account := cmp.Or(in.Account, google.MailAccountOf(in.MailID))
	if name == ModifyTool {
		done, err := t.s.Modify(ctx, w, LabelChange{Account: account, MailID: in.MailID, ThreadID: in.ThreadID, Add: in.Add, Remove: in.Remove})
		if err != nil {
			return module.ToolResult{}, explained(err)
		}
		b, err := json.Marshal(map[string]any{"account": done.Account, "link": done.Link, "changed": true})
		return module.ToolResult{Text: string(b)}, err
	}
	out := Outgoing{Account: account, MailID: in.MailID, ReplyAll: in.ReplyAll, To: in.To, Cc: in.Cc, Subject: in.Subject, Text: in.Text}
	var done Composed
	var err error
	if name == DraftTool {
		done, err = t.s.Draft(ctx, w, out)
	} else {
		done, err = t.s.Send(ctx, w, out)
	}
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	b, err := json.Marshal(map[string]any{
		"account": done.Account, "id": done.ID, "threadId": done.ThreadID, "to": parties(done.To), "cc": parties(done.Cc),
		"subject": done.Subject, "link": done.Link, "sent": name == SendTool,
	})
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: done.Subject, Link: done.Link}}}, err
}

// Recipients implements module.AssistantRecipients: whom my_mail_send
// reaches, the people of the mail a reply answers with those its input
// names, as the assistant's rules check them before it runs (docs/explanation/trust-rules.md).
// module.ErrUnknownTool for another tool.
func (t Tools) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	if name != SendTool {
		return nil, module.ErrUnknownTool
	}
	var in writeIn
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, explained(google.Invalid("input", "the mail's fields as the schema names them"))
	}
	out := Outgoing{
		Account: cmp.Or(in.Account, google.MailAccountOf(in.MailID)), MailID: in.MailID, ReplyAll: in.ReplyAll,
		To: in.To, Cc: in.Cc, Subject: in.Subject, Text: in.Text,
	}
	to, err := t.s.Recipients(ctx, google.ToolWriter(at), out)
	if err != nil {
		return nil, explained(err)
	}
	return to, nil
}
