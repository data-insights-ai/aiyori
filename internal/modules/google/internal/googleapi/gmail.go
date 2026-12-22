// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/url"
	"strconv"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The Gmail scopes of a person's own connection: reading their mail
// (AccessPersonalMail), sending it (AccessPersonalMailSend), and their
// reply drafts (AccessPersonalMailDrafts). All are restricted:
// an internal app needs no review by Google.
const (
	ScopeMailRead = "https://www.googleapis.com/auth/gmail.readonly"
	ScopeMailSend = "https://www.googleapis.com/auth/gmail.send"
	// ScopeMailCompose writes drafts; Aiyori only creates them.
	ScopeMailCompose = "https://www.googleapis.com/auth/gmail.compose"
	// ScopeMailModify reads the mailbox and changes its mails' labels
	// (archive, read, star); Aiyori deletes nothing with it.
	ScopeMailModify = "https://www.googleapis.com/auth/gmail.modify"
)

// user is the path of a mailbox's API.
func (c *Client) user(address string) string {
	return c.gmail + "/gmail/v1/users/" + url.PathEscape(address)
}

// MailAddress implements google.Gmail: the address of the mailbox the
// token is for, from its profile, which gmail.readonly and gmail.compose
// both may read.
func (c *Client) MailAddress(ctx context.Context, access string) (string, error) {
	var p struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.get(ctx, access, c.user("me")+"/profile", &p); err != nil {
		return "", err
	}
	if p.EmailAddress == "" {
		return "", errors.New("google: the mailbox's profile names no address")
	}
	return p.EmailAddress, nil
}

// Mail implements google.Gmail.
func (c *Client) Mail(ctx context.Context, access, user, id string) (google.Mail, error) {
	var m gmailMessage
	if err := c.get(ctx, access, c.user(user)+"/messages/"+url.PathEscape(id)+"?format=full", &m); err != nil {
		return google.Mail{}, err
	}
	return m.mail(), nil
}

// MailAttachment implements google.Gmail.
func (c *Client) MailAttachment(ctx context.Context, access, user, mailID, attachmentID string) ([]byte, error) {
	var a struct {
		Data string `json:"data"`
	}
	if err := c.get(ctx, access, c.user(user)+"/messages/"+url.PathEscape(mailID)+"/attachments/"+url.PathEscape(attachmentID), &a); err != nil {
		return nil, err
	}
	return decode64(a.Data)
}

// MailThread implements google.Gmail.
func (c *Client) MailThread(ctx context.Context, access, user, id string) ([]google.Mail, error) {
	var t struct {
		Messages []gmailMessage `json:"messages"`
	}
	if err := c.get(ctx, access, c.user(user)+"/threads/"+url.PathEscape(id)+"?format=full", &t); err != nil {
		return nil, err
	}
	out := make([]google.Mail, len(t.Messages))
	for i, m := range t.Messages {
		out[i] = m.mail()
	}
	return out, nil
}

// SendMail implements google.Gmail.
func (c *Client) SendMail(ctx context.Context, access, user string, raw []byte, threadID string) (string, string, error) {
	in := map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)}
	if threadID != "" {
		in["threadId"] = threadID
	}
	body, err := json.Marshal(in)
	if err != nil {
		return "", "", err
	}
	var sent struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if err := c.post(ctx, access, c.user(user)+"/messages/send", body, &sent); err != nil {
		return "", "", err
	}
	return sent.ID, sent.ThreadID, nil
}

// CreateDraft implements google.Gmail.
func (c *Client) CreateDraft(ctx context.Context, access, user string, raw []byte, threadID string) (string, string, error) {
	message := map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)}
	if threadID != "" {
		message["threadId"] = threadID
	}
	body, err := json.Marshal(map[string]any{"message": message})
	if err != nil {
		return "", "", err
	}
	var draft struct {
		ID      string `json:"id"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	if err := c.post(ctx, access, c.user(user)+"/drafts", body, &draft); err != nil {
		return "", "", err
	}
	return draft.ID, draft.Message.ID, nil
}

// SearchMail implements google.Gmail: each found mail's headers and
// snippet.
func (c *Client) SearchMail(ctx context.Context, access, user, query string, limit int) ([]google.Mail, error) {
	q := url.Values{"q": {query}, "maxResults": {strconv.Itoa(limit)}}
	var found struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := c.get(ctx, access, c.user(user)+"/messages?"+q.Encode(), &found); err != nil {
		return nil, err
	}
	// Each mail's headers are one call; a few at a time, in the order found.
	out := make([]google.Mail, len(found.Messages))
	errs := make([]error, len(found.Messages))
	meta := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "Reply-To", "To", "Cc", "Subject", "Date", "Message-ID"}}
	slots := make(chan struct{}, metadataReads)
	var wg sync.WaitGroup
	for i, f := range found.Messages {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var m gmailMessage
			errs[i] = c.get(ctx, access, c.user(user)+"/messages/"+url.PathEscape(f.ID)+"?"+meta.Encode(), &m)
			out[i] = m.mail()
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// metadataReads bounds the calls a search makes at once.
const metadataReads = 5

var _ google.Gmail = (*Client)(nil)
