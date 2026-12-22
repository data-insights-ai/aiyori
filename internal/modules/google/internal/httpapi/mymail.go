// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// GetMyMailConnection implements api.StrictServerInterface.
func (h *Handlers) GetMyMailConnection(ctx context.Context, _ api.GetMyMailConnectionRequestObject) (api.GetMyMailConnectionResponseObject, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := h.myMail.Connected(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	drafts := false
	if ok {
		if drafts, err = h.myMail.Drafting(ctx, p.UserID); err != nil {
			return nil, err
		}
	}
	return api.GetMyMailConnection200JSONResponse{Connected: ok, Drafts: drafts}, nil
}

// SearchMyMail implements api.StrictServerInterface.
func (h *Handlers) SearchMyMail(ctx context.Context, r api.SearchMyMailRequestObject) (api.SearchMyMailResponseObject, error) {
	found, err := h.myMail.Search(ctx, maybe.Value(r.Params.Account), maybe.Value(r.Params.Q))
	if err != nil {
		return nil, err
	}
	return api.SearchMyMail200JSONResponse{Account: maybe.Of(found.Account), Items: mapped(found.Mails, toMyMail)}, nil
}

// ReadMyMail implements api.StrictServerInterface.
func (h *Handlers) ReadMyMail(ctx context.Context, r api.ReadMyMailRequestObject) (api.ReadMyMailResponseObject, error) {
	m, err := h.myMail.Read(ctx, maybe.Value(r.Params.Account), r.MailId)
	if err != nil {
		return nil, err
	}
	return api.ReadMyMail200JSONResponse{Account: maybe.Of(m.Account), Mail: toMyMail(m), Text: m.Text, Cut: m.Cut}, nil
}

func toMyMail(m mymail.Mail) api.MyMail {
	out := api.MyMail{
		Id: m.ID, ThreadId: m.ThreadID, From: toParty(m.From), To: toParties(m.To), Subject: m.Subject,
		Snippet: maybe.Of(m.Snippet), Link: m.Link,
	}
	if len(m.ReplyTo) > 0 {
		out.ReplyTo = new(toParties(m.ReplyTo))
	}
	if len(m.Cc) > 0 {
		out.Cc = new(toParties(m.Cc))
	}
	if !m.Date.IsZero() {
		out.Date = new(m.Date.UTC())
	}
	if len(m.Attachments) > 0 {
		files := make([]api.MyMailAttachment, len(m.Attachments))
		for i, a := range m.Attachments {
			files[i] = toAttachment(a)
		}
		out.Attachments = &files
	}
	return out
}

func toParty(a google.MailAddress) api.MyMailParty {
	return api.MyMailParty{Name: maybe.Of(a.Name), Email: a.Email}
}

func toParties(as []google.MailAddress) []api.MyMailParty {
	out := make([]api.MyMailParty, len(as))
	for i, a := range as {
		out[i] = toParty(a)
	}
	return out
}

// ReadMyMailThread implements api.StrictServerInterface.
func (h *Handlers) ReadMyMailThread(ctx context.Context, r api.ReadMyMailThreadRequestObject) (api.ReadMyMailThreadResponseObject, error) {
	mails, err := h.myMail.Thread(ctx, maybe.Value(r.Params.Account), r.ThreadId)
	if err != nil {
		return nil, err
	}
	out := api.ReadMyMailThread200JSONResponse{Items: make([]api.MyMailText, len(mails))}
	for i, m := range mails {
		out.Items[i] = api.MyMailText{Account: maybe.Of(m.Account), Mail: toMyMail(m), Text: m.Text, Cut: m.Cut}
	}
	return out, nil
}

// ReadMyMailAttachment implements api.StrictServerInterface.
func (h *Handlers) ReadMyMailAttachment(ctx context.Context, r api.ReadMyMailAttachmentRequestObject) (api.ReadMyMailAttachmentResponseObject, error) {
	a, err := h.myMail.AttachmentText(ctx, maybe.Value(r.Params.Account), r.MailId, r.AttachmentId)
	if err != nil {
		return nil, err
	}
	return api.ReadMyMailAttachment200JSONResponse{Account: maybe.Of(a.Account), Attachment: toAttachment(a.MailAttachment), Text: a.Text, Cut: a.Cut}, nil
}

func toAttachment(a google.MailAttachment) api.MyMailAttachment {
	return api.MyMailAttachment{Id: a.ID, Name: a.Name, Type: a.Type, Size: a.Size}
}

// outgoingOf is the mail a request names.
func outgoingOf(b api.MyMailOutgoing) mymail.Outgoing {
	emails := func(list *[]types.Email) []string {
		var out []string
		if list != nil {
			for _, a := range *list {
				out = append(out, string(a))
			}
		}
		return out
	}
	return mymail.Outgoing{
		Account: maybe.Value(b.Account), MailID: maybe.Value(b.MailId), ReplyAll: maybe.Value(b.ReplyAll), To: emails(b.To), Cc: emails(b.Cc),
		Subject: maybe.Value(b.Subject), Text: b.Text,
	}
}

func toComposed(d mymail.Composed) api.MyMailComposed {
	out := api.MyMailComposed{Id: d.ID, ThreadId: maybe.Of(d.ThreadID), To: toParties(d.To), Subject: d.Subject, Link: d.Link, Account: d.Account}
	if len(d.Cc) > 0 {
		out.Cc = new(toParties(d.Cc))
	}
	return out
}

// CreateMyMailDraft implements api.StrictServerInterface.
func (h *Handlers) CreateMyMailDraft(ctx context.Context, r api.CreateMyMailDraftRequestObject) (api.CreateMyMailDraftResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.myMail.Draft(ctx, w, outgoingOf(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateMyMailDraft201JSONResponse(toComposed(d)), nil
}

// SendMyMail implements api.StrictServerInterface.
func (h *Handlers) SendMyMail(ctx context.Context, r api.SendMyMailRequestObject) (api.SendMyMailResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.myMail.Send(ctx, w, outgoingOf(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.SendMyMail201JSONResponse(toComposed(d)), nil
}

// ChangeMyMailLabels implements api.StrictServerInterface.
func (h *Handlers) ChangeMyMailLabels(ctx context.Context, r api.ChangeMyMailLabelsRequestObject) (api.ChangeMyMailLabelsResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	b := r.Body
	done, err := h.myMail.Modify(ctx, w, mymail.LabelChange{
		Account: maybe.Value(b.Account), MailID: maybe.Value(b.MailId), ThreadID: maybe.Value(b.ThreadId), Add: maybe.Value(b.Add), Remove: maybe.Value(b.Remove),
	})
	if err != nil {
		return nil, err
	}
	return api.ChangeMyMailLabels200JSONResponse{Account: done.Account, Link: done.Link}, nil
}
