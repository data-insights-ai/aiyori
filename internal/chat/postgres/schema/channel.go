// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// Channel is a channel row as chat's type.
func Channel(c gen.ChatChannel) chat.Channel {
	return chat.Channel{
		ID: c.ID, Kind: chat.Kind(c.Kind), Name: maybe.Value(c.Name), Topic: c.Topic, DirectKey: maybe.Value(c.DirectKey),
		Encrypted: c.Encrypted, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, ArchivedAt: c.ArchivedAt,
		Description: c.Description, Default: c.IsDefault, AssistantMode: chat.AssistantMode(c.AssistantMode), ObserverID: maybe.Value(c.ObserverID),
		ObservePause:         chat.ObservePause{Until: maybe.Value(c.ObservePausedUntil), Reason: chat.PauseReason(maybe.Value(c.ObservePauseReason))},
		ObservePauseLiftedAt: maybe.Value(c.ObservePauseLiftedAt),
		Posting:              chat.Posting{Mode: chat.PostingMode(c.PostingMode), ReaderReactions: c.ReaderReactions, ReaderReplies: c.ReaderReplies},
		LinkPreviews:         c.LinkPreviews,
		Autonomy:             identity.Autonomy(maybe.Value(c.Autonomy)),
	}
}

// Channels are channel rows as chat's type, or err.
func Channels(rows []gen.ChatChannel, err error) ([]chat.Channel, error) {
	if err != nil {
		return nil, err
	}
	out := make([]chat.Channel, len(rows))
	for i, r := range rows {
		out[i] = Channel(r)
	}
	return out, nil
}

// Attachment is a file row as chat's type.
func Attachment(a gen.ChatAttachment) chat.Attachment {
	out := chat.Attachment{
		ID: a.ID, ChannelID: a.ChannelID, UploaderID: a.UploaderID, Name: a.Name, ContentType: a.ContentType,
		Size: a.Size, State: chat.AttachmentState(a.State), CreatedAt: a.CreatedAt, DeletedAt: a.DeletedAt,
		KeptUntil: a.KeptUntil,
	}
	if a.MessageID != nil {
		out.MessageID = *a.MessageID
	}
	if a.ThumbWidth.Valid && a.ThumbHeight.Valid {
		out.Thumbnail = chat.Size{Width: int(a.ThumbWidth.Int32), Height: int(a.ThumbHeight.Int32)}
	}
	if a.Scan != nil {
		out.Scan = chat.Scan(*a.Scan)
	}
	if a.Threat != nil {
		out.Threat = *a.Threat
	}
	out.ScanAttempts = int(a.ScanAttempts)
	return out
}

// Attachments are file rows as chat's type.
func Attachments(rows []gen.ChatAttachment) []chat.Attachment {
	out := make([]chat.Attachment, len(rows))
	for i, r := range rows {
		out[i] = Attachment(r)
	}
	return out
}
