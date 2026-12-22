// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The tools' names (google.AssistantToolSpecs).
const (
	SearchTool     = google.ToolMyMailSearch
	ReadTool       = google.ToolMyMailRead
	ThreadTool     = google.ToolMyMailThread
	AttachmentTool = google.ToolMyMailAttachment
	DraftTool      = google.ToolMyMailDraft
	SendTool       = google.ToolMyMailSend
	ModifyTool     = google.ToolMyMailModify
)

// toolResults bounds a search the model reads.
const toolResults = 15

// Tools are the person's mail tools, which the connectors module offers a
// run of a person who connected their mail (Google, a built-in connector
// there) and the module's provider calls.
type Tools struct{ s *Service }

// NewTools offers the person's mail through s.
func NewTools(s *Service) Tools { return Tools{s} }

type toolIn struct {
	Account      string `json:"account"`
	Query        string `json:"query"`
	MailID       string `json:"mailId"`
	ThreadID     string `json:"threadId"`
	AttachmentID string `json:"attachmentId"`
}

// file is a mail's attachment as the model reads it.
type file struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// party is a mail's sender or recipient as the model reads it.
type party struct {
	Name  string `json:"name,omitzero"`
	Email string `json:"email"`
}

// shownMail is a mail as the model reads it.
type shownMail struct {
	ID      string    `json:"id"`
	Thread  string    `json:"threadId"`
	From    party     `json:"from"`
	ReplyTo []party   `json:"replyTo,omitzero"`
	To      []party   `json:"to,omitzero"`
	Cc      []party   `json:"cc,omitzero"`
	Subject string    `json:"subject"`
	Date    time.Time `json:"date"`
	Snippet string    `json:"snippet,omitzero"`
	Link    string    `json:"link"`
	Text    string    `json:"text,omitzero"`
	Cut     bool      `json:"cut,omitzero"`
	Files   []file    `json:"attachments,omitzero"`
	Account string    `json:"account,omitzero"`
}

func parties(as []google.MailAddress) []party {
	out := make([]party, len(as))
	for i, a := range as {
		out[i] = party(a)
	}
	return out
}

func shown(m Mail) shownMail {
	out := shownMail{
		ID: m.ID, Thread: m.ThreadID, From: party(m.From), To: parties(m.To), Cc: parties(m.Cc),
		Subject: m.Subject, Date: m.Date, Snippet: m.Snippet, Link: m.Link,
		Account: m.Account,
	}
	if len(m.ReplyTo) > 0 {
		out.ReplyTo = parties(m.ReplyTo)
	}
	for _, a := range m.Attachments {
		out.Files = append(out.Files, file{ID: a.ID, Name: a.Name, Type: a.Type, Size: a.Size})
	}
	return out
}

// shownText is a mail as the model reads it, with its text.
func shownText(m Mail) shownMail {
	s := shown(m)
	s.Text, s.Cut = m.Text, m.Cut
	return s
}

// Call calls one of the tools: it acts for the run's person whatever the
// input names, in the mailbox of theirs it names (or a Gmail link with
// it names), their first with mail when none; each mail names its
// mailbox. module.ErrUnknownTool for another tool.
func (t Tools) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	if name == DraftTool || name == SendTool || name == ModifyTool {
		return t.write(ctx, at, name, input)
	}
	var in toolIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "query, mailId, threadId or attachmentId"))
	}
	switch name {
	case SearchTool:
		return t.search(ctx, at, in.Account, in.Query)
	case ReadTool:
		return t.read(ctx, at, cmp.Or(in.Account, google.MailAccountOf(in.MailID)), in.MailID)
	case ThreadTool:
		return t.thread(ctx, at, in.Account, in.ThreadID)
	case AttachmentTool:
		return t.attachment(ctx, at, cmp.Or(in.Account, google.MailAccountOf(in.MailID)), in.MailID, in.AttachmentID)
	}
	return module.ToolResult{}, module.ErrUnknownTool
}

// search finds the person's mails.
func (t Tools) search(ctx context.Context, at module.AssistantToolContext, account, query string) (module.ToolResult, error) {
	found, err := t.s.SearchOf(ctx, at.PersonID, account, query, toolResults)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	list := make([]shownMail, len(found.Mails))
	for i, m := range found.Mails {
		list[i] = shown(m)
	}
	b, err := json.Marshal(map[string]any{"account": found.Account, "mails": list})
	return module.ToolResult{Text: string(b)}, err
}

// read reads one of the person's mails.
func (t Tools) read(ctx context.Context, at module.AssistantToolContext, account, mail string) (module.ToolResult, error) {
	id := google.MailIDOf(mail)
	m, err := t.s.ReadOf(ctx, at.PersonID, account, id)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	b, err := json.Marshal(shownText(m))
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: m.Subject, Link: m.Link}}}, err
}

// thread reads one of the person's threads.
func (t Tools) thread(ctx context.Context, at module.AssistantToolContext, account, id string) (module.ToolResult, error) {
	mails, err := t.s.ThreadOf(ctx, at.PersonID, account, id)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	list := make([]shownMail, len(mails))
	read := make([]module.ToolSource, len(mails))
	for i, m := range mails {
		list[i], read[i] = shownText(m), module.ToolSource{Name: m.Subject, Link: m.Link}
	}
	b, err := json.Marshal(map[string]any{"mails": list})
	return module.ToolResult{Text: string(b), Read: read}, err
}

// attachment reads a file of one of the person's mails.
func (t Tools) attachment(ctx context.Context, at module.AssistantToolContext, account, mail, attachmentID string) (module.ToolResult, error) {
	id := google.MailIDOf(mail)
	a, err := t.s.AttachmentOf(ctx, at.PersonID, account, id, attachmentID)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	b, err := json.Marshal(map[string]any{"account": a.Account, "name": a.Name, "type": a.Type, "text": a.Text, "cut": a.Cut})
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: a.Name}}}, err
}

// explained is err as the model may read it: a wrong input, a mail not
// found, or what an admin must do first; any other error stays the
// api's to log.
func explained(err error) error {
	for _, known := range []error{google.ErrInvalidInput, google.ErrConflict, google.ErrNotFound, google.ErrForbidden, identity.ErrRateLimited} {
		if errors.Is(err, known) {
			return &module.ToolProblem{Err: err}
		}
	}
	return err
}
