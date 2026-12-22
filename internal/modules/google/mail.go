// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"time"
)

// MailAddress is a mail's party: its name as the mail gives it, and its
// address in lower case.
type MailAddress struct {
	Name  string
	Email string
}

// MailAttachment is a file a mail carries. ID names it for as long as the
// mail exists: its part of the mail, which never changes. FetchID is the
// tool's name for its content (Gmail's attachmentId), read with
// Gmail.MailAttachment; Google does not say that it stays the same, so it
// is good only for the answer it came with.
type MailAttachment struct {
	ID      string
	FetchID string
	Name    string
	Type    string
	Size    int64
}

// Mail is one mail of a mailbox as the tool keeps it: ID and ThreadID
// are the tool's, MessageID, InReplyTo and References the mail's own
// headers that thread it. Bcc is known only on a copy the mailbox sent.
// Text is the mail's text (from its HTML when it has no plain text);
// Sent says the mailbox sent it, Received when the mailbox got it (the
// tool's time, not the sender's). ReplyTo is where the sender wants
// answers, none when that is From. Mail is false for a draft, spam,
// trash, a chat, and anything neither in the inbox nor sent.
type Mail struct {
	ID          string
	ThreadID    string
	MessageID   string
	InReplyTo   string
	References  []string
	From        MailAddress
	ReplyTo     []MailAddress
	To, Cc, Bcc []MailAddress
	Subject     string
	Date        time.Time
	Text        string
	Snippet     string
	Sent        bool
	Mail        bool
	Received    time.Time
	Attachments []MailAttachment
}

// Gmail reads and sends a mailbox's mail at a tool with a token acting as
// its address (internal/google).
type Gmail interface {
	// MailAddress is the address of the mailbox access is for.
	MailAddress(ctx context.Context, access string) (string, error)
	Mail(ctx context.Context, access, user, id string) (Mail, error)
	MailAttachment(ctx context.Context, access, user, mailID, attachmentID string) ([]byte, error)
	// MailThread are a thread's mails with their text, oldest first;
	// ErrNotFound for none.
	MailThread(ctx context.Context, access, user, threadID string) ([]Mail, error)
	// SendMail sends raw, an RFC 5322 mail, in threadID ("" for a new
	// thread); it answers the sent mail's ids.
	SendMail(ctx context.Context, access, user string, raw []byte, threadID string) (id, thread string, err error)
	// CreateDraft keeps raw as a draft in threadID, never sending it; it
	// answers the draft's id and its mail's id.
	CreateDraft(ctx context.Context, access, user string, raw []byte, threadID string) (draftID, mailID string, err error)
	// SearchMail are the mails Gmail's search query finds, newest first,
	// at most limit, without their text.
	SearchMail(ctx context.Context, access, user, query string, limit int) ([]Mail, error)
	// MailLabels are the mailbox's labels, Gmail's own and the person's.
	MailLabels(ctx context.Context, access, user string) ([]MailLabel, error)
	// ModifyMail adds and removes labels (by id) of a mail, or of every
	// mail of a thread when thread.
	ModifyMail(ctx context.Context, access, user, id string, thread bool, add, remove []string) error
}

// MailLabel is a mailbox's label: Gmail's own (INBOX, UNREAD, STARRED,
// IMPORTANT, kind system) or one the person made (kind user).
type MailLabel struct {
	ID, Name, Kind string
}

// Limiter bounds how often a key may act: the api's keyed rate limiter.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// LimiterDrafts is the api's keyed limiter of the reply drafts a person
// puts into their Gmail (internal/app/limits).
const LimiterDrafts = "mail-drafts"

// LimiterMailSenders is the api's keyed limiter of the mails a person
// sends through Aiyori (internal/app/limits): at most 60 an hour.
const LimiterMailSenders = "mail-reply-senders"
