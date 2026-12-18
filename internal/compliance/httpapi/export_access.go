// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
	idrecords "github.com/data-insights-ai/aiyori/internal/identity/records"
)

// writeAccess writes how the account signs in and what it is part of,
// with the person's own service accounts and their keys, never a token,
// secret or credential.
func writeAccess(o *writer, e compliance.Export) {
	a := e.Account.Access
	array(o, "sessions", all(a.Sessions), func(s identity.Session) api.ExportedSession {
		return api.ExportedSession{CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt, UserAgent: s.UserAgent}
	})
	array(o, "passkeys", all(a.Passkeys), func(p identity.Passkey) api.ExportedPasskey {
		return api.ExportedPasskey{Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
	})
	array(o, "apiKeys", all(a.APIKeys), apiKey)
	array(o, "signOnLinks", all(a.SignOnLinks), func(l identity.SignOnLink) api.ExportedSignOnLink {
		return api.ExportedSignOnLink{Issuer: l.Issuer, Subject: l.Subject, CreatedAt: l.CreatedAt, LastUsedAt: l.LastUsedAt}
	})
	array(o, "serviceAccounts", all(a.ServiceAccounts), func(owned idrecords.OwnedAccount) api.ExportedServiceAccount {
		u := owned.Account
		keys := make([]api.ExportedApiKey, len(owned.APIKeys))
		for i, k := range owned.APIKeys {
			keys[i] = apiKey(k)
		}
		return api.ExportedServiceAccount{Id: types.UUID(u.ID), DisplayName: u.DisplayName, CreatedAt: u.CreatedAt, Disabled: u.Disabled, ApiKeys: keys}
	})
}

func apiKey(k identity.APIKey) api.ExportedApiKey {
	out := api.ExportedApiKey{Name: k.Name, Scopes: k.Scopes, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt}
	if k.Scopes == nil {
		out.Scopes = []string{}
	}
	if k.Channels != nil {
		out.ChannelIds = new(uuids(k.Channels))
	}
	return out
}

// writeChat writes the person's status, channels, saves, pins,
// acknowledgements, files and answers to buttons and forms.
func writeChat(o *writer, d records.PersonalData) {
	if d.Status != nil {
		o.field("status")
		o.value(api.ExportedStatus{Emoji: d.Status.Emoji, Text: d.Status.Text, Until: d.Status.Until, UpdatedAt: d.Status.UpdatedAt})
	}
	array(o, "channelMemberships", all(d.Memberships), func(m chat.Member) api.ExportedMembership {
		out := api.ExportedMembership{ChannelId: types.UUID(m.ChannelID), Role: api.ChannelRole(m.Role), JoinedAt: m.JoinedAt}
		if groups := d.Through[m.ChannelID]; len(groups) > 0 {
			out.GroupIds = new(uuids(groups))
		}
		return out
	})
	array(o, "channelRemovals", all(d.HandRemovals), func(r records.HandRemoval) api.ExportedChannelRemoval {
		return api.ExportedChannelRemoval{ChannelId: types.UUID(r.ChannelID), RemovedAt: r.At}
	})
	array(o, "channelPosting", all(d.Posting), func(p records.PosterMark) api.ExportedChannelPosting {
		return api.ExportedChannelPosting{ChannelId: types.UUID(p.ChannelID), Since: p.Since}
	})
	array(o, "savedMessages", all(d.Saved), mark)
	array(o, "pins", all(d.Pins), mark)
	array(o, "acknowledgedMessages", all(d.Acknowledged), mark)
	array(o, "files", all(d.Files), func(f chat.Attachment) api.ExportedFile {
		return api.ExportedFile{
			Id: types.UUID(f.ID), ChannelId: types.UUID(f.ChannelID), MessageId: optional(f.MessageID),
			Name: f.Name, ContentType: f.ContentType, Size: f.Size, CreatedAt: f.CreatedAt,
		}
	})
	array(o, "interactionAnswers", all(d.Answers), func(a chat.InteractionAnswer) api.ExportedInteractionAnswer {
		out := api.ExportedInteractionAnswer{MessageId: types.UUID(a.MessageID), Action: a.Action, AnsweredAt: a.AnsweredAt, Values: api.InteractionValues{}}
		for name, v := range a.Values {
			out.Values[name] = exportedValue(v)
		}
		return out
	})
	array(o, "anonymousVotes", all(d.Voted), func(v records.PollVote) api.ExportedAnonymousVote {
		return api.ExportedAnonymousVote{MessageId: types.UUID(v.MessageID), ChannelId: types.UUID(v.ChannelID)}
	})
	array(o, "sealedBallots", all(d.Ballots), func(b records.Ballot) api.ExportedSealedBallot {
		return api.ExportedSealedBallot{MessageId: types.UUID(b.MessageID), ChannelId: types.UUID(b.ChannelID), Ciphertext: b.Ciphertext, CastAt: b.CastAt}
	})
}

func mark(m records.MessageMark) api.ExportedMessageMark {
	return api.ExportedMessageMark{MessageId: types.UUID(m.MessageID), ChannelId: types.UUID(m.ChannelID), At: m.At}
}

// exportedValue is a field's answer with only what it holds.
func exportedValue(v rich.FieldValue) api.InteractionValue {
	var out api.InteractionValue
	if v.Text != "" {
		out.Text = &v.Text
	}
	if v.Checked {
		out.Checked = &v.Checked
	}
	if len(v.Selected) > 0 {
		out.Selected = &v.Selected
	}
	return out
}

func uuids(ids []uuid.UUID) []types.UUID {
	out := make([]types.UUID, len(ids))
	for i, id := range ids {
		out[i] = types.UUID(id)
	}
	return out
}
