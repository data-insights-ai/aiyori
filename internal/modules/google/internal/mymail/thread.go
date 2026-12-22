// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive/extract"
)

// MaxThread is the most mails of a thread read, its newest.
const MaxThread = 50

// MaxAttachment bounds an attachment read, in bytes: about a long report.
const MaxAttachment = extract.MaxFile

// Attachment is the text of a mail's file, cut at drive.MaxText (Cut).
type Attachment struct {
	google.MailAttachment
	Text string
	Cut  bool
	// Account is the mailbox its mail is in.
	Account string
}

// Thread is one of the caller's mail threads with its mails' text. A read
// by API key is audited by the thread's id, never its content.
func (s *Service) Thread(ctx context.Context, account, id string) ([]Mail, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.ThreadOf(ctx, p.UserID, account, id)
	if err == nil && p.ViaKey() {
		s.Record(ctx, audit.MyMailRead, "users/"+p.UserID.String(), map[string]string{"threadId": id})
	}
	return out, err
}

// ThreadOf is Thread for person, for their assistant: the newest
// MaxThread mails, oldest first, their texts within MaxText together.
func (s *Service) ThreadOf(ctx context.Context, person uuid.UUID, account, id string) ([]Mail, error) {
	if err := checkID("threadId", id); err != nil {
		return nil, err
	}
	var out []Mail
	err := s.with(ctx, person, account, func(g google.Gmail, access, address string) error {
		mails, err := g.MailThread(ctx, access, address, id)
		if err != nil {
			return err
		}
		mails = mails[max(0, len(mails)-MaxThread):]
		left := MaxText
		for _, m := range mails {
			mail := Mail{Mail: m, Link: link(address, m.ID), Account: address}
			if n := utf8.RuneCountInString(m.Text); n > left {
				mail.Text, mail.Cut = string([]rune(m.Text)[:left]), true
			}
			left -= utf8.RuneCountInString(mail.Text)
			out = append(out, mail)
		}
		return nil
	})
	return out, err
}

// AttachmentText is the text of one of the caller's mails' files. A read
// by API key is audited by the mail's id, never its content.
func (s *Service) AttachmentText(ctx context.Context, account, mailID, attachmentID string) (Attachment, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Attachment{}, err
	}
	out, err := s.AttachmentOf(ctx, p.UserID, account, mailID, attachmentID)
	if err == nil && p.ViaKey() {
		s.Record(ctx, audit.MyMailRead, "users/"+p.UserID.String(), map[string]string{"mailId": mailID, "attachment": out.Name})
	}
	return out, err
}

// AttachmentOf is AttachmentText for person, for their assistant: a text,
// PDF or Office file of at most MaxAttachment bytes, read as Drive's
// files are, its parser outside the api.
func (s *Service) AttachmentOf(ctx context.Context, person uuid.UUID, account, mailID, attachmentID string) (Attachment, error) {
	if err := checkID("mailId", mailID); err != nil {
		return Attachment{}, err
	}
	if attachmentID == "" || len(attachmentID) > 1024 || strings.ContainsFunc(attachmentID, func(r rune) bool { return !idRune(r) && r != '-' && r != '_' }) {
		return Attachment{}, google.Invalid("attachmentId", "an attachment's id from the mail")
	}
	var out Attachment
	err := s.with(ctx, person, account, func(g google.Gmail, access, address string) error {
		m, err := g.Mail(ctx, access, address, mailID)
		if err != nil {
			return err
		}
		// FetchID too: the id given for an attachment before it was named by
		// its part.
		i := slices.IndexFunc(m.Attachments, func(a google.MailAttachment) bool { return a.ID == attachmentID || a.FetchID == attachmentID })
		if i < 0 {
			return google.ErrNotFound
		}
		out.MailAttachment, out.Account = m.Attachments[i], address
		if !drive.Readable(out.Type) || out.Size > MaxAttachment {
			return google.Invalid("attachmentId", "a text, PDF or Office file of at most 20 MiB")
		}
		content, err := g.MailAttachment(ctx, access, address, mailID, out.FetchID)
		if err != nil {
			return err
		}
		out.Text, out.Cut, err = drive.TextOf(ctx, content, out.Type, s.ex)
		return err
	})
	return out, err
}
