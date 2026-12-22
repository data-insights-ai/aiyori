// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"context"
	"fmt"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// QuoteRequest is where a quote goes and what the caller writes after it;
// the rest is as in [NewMessage].
type QuoteRequest struct {
	ChannelID     uuid.UUID
	Markdown      string
	ThreadRootID  uuid.UUID
	AlsoInChannel bool
	AttachmentIDs []uuid.UUID
	Once          chat.Once
}

// Quote posts a message that quotes another: a quote-reply in the
// message's own channel, or a forward to another channel or a person's
// direct conversation. Access is checked at both ends: the caller reads
// the original (ErrNotFound otherwise, so its id reveals nothing) and
// posts in the target as Post does. The quoted words are a copy of the
// original's current text, with its mentions escaped so that a quote
// notifies nobody again; the message's Quote names the original for the
// link back to it. A forward out of its channel goes to the audit log.
func (s *Service) Quote(ctx context.Context, messageID uuid.UUID, in QuoteRequest) (chat.MessageView, error) {
	if done, ok, err := s.once(ctx, in.ChannelID, in.Once); err != nil || ok {
		return done, err
	}
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if a.Channel.Encrypted {
		return chat.MessageView{}, chat.ErrEncrypted
	}
	if m.Deleted() {
		return chat.MessageView{}, fmt.Errorf("%w: messageId: the message is deleted", chat.ErrInvalidInput)
	}
	views, err := s.k.WithText(ctx, a.Channel, []chat.Message{m})
	if err != nil {
		return chat.MessageView{}, err
	}
	if strings.TrimSpace(views[0].Markdown) == "" {
		return chat.MessageView{}, fmt.Errorf("%w: messageId: the message has no text to quote", chat.ErrInvalidInput)
	}
	markdown := quoteText(views[0].Markdown, in.Markdown)
	posted, err := s.post(ctx, in.ChannelID, chat.NewMessage{
		Markdown: markdown, ThreadRootID: in.ThreadRootID, AlsoInChannel: in.AlsoInChannel, AttachmentIDs: in.AttachmentIDs,
		Once: in.Once,
	}, chat.Quote{MessageID: m.ID, AuthorID: m.AuthorID, CreatedAt: m.CreatedAt})
	if err != nil {
		return chat.MessageView{}, err
	}
	if in.ChannelID != m.ChannelID { // words leave their conversation (A.5.14)
		s.k.Record(ctx, a.Caller, audit.MessageForwarded, "messages/"+posted.ID.String(), map[string]string{
			"from": m.ID.String(), "fromChannelId": m.ChannelID.String(), "channelId": in.ChannelID.String(),
		})
	}
	return posted, nil
}

// quoteText is the text of a quote: original as a Markdown quote, then
// the caller's comment. Every token in the quote that would mention
// someone is escaped with a backslash (mentions.Escape): it still names
// them, and the web app shows the name, but it mentions nobody. Which
// tokens count is read from the quote as quoted, not the original, since
// quoting changes the parse (an indented line, a tab, a code span across
// lines). The comment, after a blank line, cannot make a token of the
// quote count: it ends the quote's blocks, and a reference it defines
// only turns quoted text into a link's, whose tokens count all the same.
func quoteText(original, comment string) string {
	lines := strings.Split(strings.ReplaceAll(original, "\t", "    "), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("> "+line, " ")
	}
	quote := mentions.Escape(strings.Join(lines, "\n"))
	if strings.TrimSpace(comment) == "" {
		return quote
	}
	return quote + "\n\n" + comment
}

// keepsQuote refuses a new text of a quote that changes the quoted words:
// they stay under the original author's name, so the quoting person edits
// only their comment after them. The words are the first version's up to
// its first blank line, which quoteText never puts inside a quote;
// versions are m's, oldest first. An empty text keeps the current one.
func keepsQuote(m chat.Message, versions []chat.Version, text string) error {
	if m.Quote.AuthorID == (uuid.UUID{}) || text == "" || len(versions) == 0 {
		return nil
	}
	quoted, _, _ := strings.Cut(versions[0].Markdown, "\n\n")
	if text == quoted || strings.HasPrefix(text, quoted+"\n\n") {
		return nil
	}
	return fmt.Errorf("%w: markdown: the quoted words stay as quoted; edit only the text after them", chat.ErrInvalidInput)
}
