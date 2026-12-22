// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Since 0.5.0 no operation creates a webhook or a slash command: the rows
// a test needs are those release 0.4.9 left, which the upgrade copies
// into workflows and whose receive URL and calls stay (ADR 0037).

// NewWebhook is an incoming or outgoing webhook as 0.4.9 stored it.
type NewWebhook struct {
	Kind         integrations.Kind
	Name         string
	URL          string
	TriggerWords []string
	Overrides    bool
	BearerToken  *string
}

// NewCommand is a registered slash command as 0.4.9 stored it.
type NewCommand struct {
	Name         string
	Description  string
	ArgumentHint string
	URL          string
	Visibility   module.SlashVisibility
	BearerToken  *string
}

// Webhook stores a webhook of the channel as 0.4.9 created it for the
// caller of ctx: its account joins the channel, and one an admin created
// is privileged.
func (h *Harness) Webhook(ctx context.Context, channelID uuid.UUID, in NewWebhook) integrations.Issued {
	h.T.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		h.T.Fatal(err)
	}
	i := integrations.Integration{
		Kind: in.Kind, Name: in.Name, ChannelID: channelID, URL: in.URL, TriggerWords: in.TriggerWords, Overrides: in.Overrides,
		Privileged: p.ActsAsAdmin(),
	}
	return h.legacy(ctx, i, in.BearerToken, integrations.WebhooksEvent(channelID))
}

// Command stores a registered slash command as 0.4.9 did for the admin
// of ctx; every command is privileged.
func (h *Harness) Command(ctx context.Context, in NewCommand) integrations.Issued {
	h.T.Helper()
	i := integrations.Integration{
		Kind: integrations.KindCommand, Name: in.Name, Description: in.Description, ArgumentHint: in.ArgumentHint, URL: in.URL,
		Visibility: in.Visibility, Privileged: true,
	}
	return h.legacy(ctx, i, in.BearerToken, integrations.CommandsEvent())
}

func (h *Harness) legacy(ctx context.Context, i integrations.Integration, bearer *string, e integrations.Event) integrations.Issued {
	h.T.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		h.T.Fatal(err)
	}
	account := uuid.NewV7()
	h.Accounts[account] = true // its service account, as identity created it
	i.ID, i.AccountID, i.CreatedBy, i.CreatedAt = uuid.NewV7(), account, p.UserID, h.Now
	if i.ChannelID != (uuid.UUID{}) {
		if _, err := h.Parts.AddMember(ctx, i.ChannelID, i.AccountID); err != nil {
			h.T.Fatal(err)
		}
	}
	if _, err := h.Service.ChangeBearer(ctx, &i, i.URL, bearer); err != nil {
		h.T.Fatal(err)
	}
	issued, err := h.Service.Issue(&i)
	if err != nil {
		h.T.Fatal(err)
	}
	if err := h.Service.Insert(ctx, e, i); err != nil {
		h.T.Fatal(err)
	}
	return issued
}
