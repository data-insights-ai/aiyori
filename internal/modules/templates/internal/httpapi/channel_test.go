// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A channel part's operations, each succeeding.

func (members) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return chat.ChannelView{ID: id, Name: "general"}, nil
}
func (members) CheckNewChannel(_ context.Context, r channels.NewChannel) (chat.Channel, error) {
	return chat.Channel{Name: r.Name, Kind: r.Kind, Topic: r.Topic}, nil
}
func (members) CheckNewMembers(context.Context, []uuid.UUID, []uuid.UUID) error { return nil }
func (m members) CreateChannel(_ context.Context, r channels.NewChannel) (chat.ChannelView, error) {
	return chat.ChannelView{ID: uuid.NewV7(), Name: r.Name, Kind: r.Kind}, nil
}
func (members) AddMember(context.Context, uuid.UUID, uuid.UUID) (chat.Member, error) {
	return chat.Member{}, nil
}
func (members) OpenDirect(context.Context, []uuid.UUID) (chat.ChannelView, error) {
	return chat.ChannelView{ID: uuid.NewV7()}, nil
}
func (members) FindDirect(context.Context, []uuid.UUID) (chat.ChannelView, error) {
	return chat.ChannelView{}, chat.ErrNotFound
}
func (members) DiscardChannel(context.Context, uuid.UUID) error { return nil }
func (members) UpdateChannel(context.Context, uuid.UUID, channels.ChannelChange) (chat.ChannelView, error) {
	return chat.ChannelView{}, nil
}

func (flows) ValidateInNewChannel(context.Context, workflows.Request) (workflows.Validation, error) {
	return workflows.Validation{}, nil
}

type customerLabel struct{}

func (customerLabel) Labels(context.Context) ([]labels.Label, error) {
	return []labels.Label{{ID: uuid.NewV7(), Name: "customer"}}, nil
}
func (customerLabel) Add(context.Context, uuid.UUID, uuid.UUID) error { return nil }

// errRow is a failure that is no refusal of a row's.
var errRow = errors.New("the database is gone")

// guestList invites every address but broken@, whose row fails.
type guestList struct{}

func (guestList) Invites(_ context.Context, rows []invitations.InviteRequest) ([]invitations.InviteResult, error) {
	out := make([]invitations.InviteResult, len(rows))
	for i, r := range rows {
		out[i].Email = r.Email
		if strings.HasPrefix(r.Email, "broken@") {
			out[i].Err = errRow
			continue
		}
		out[i].Issued = invitations.IssuedInvite{Invite: identity.Invite{ID: uuid.NewV7(), Email: r.Email}, Link: "https://aiyori.example/invite#x"}
	}
	return out, nil
}

// inviteResult stands for identity's adapter (module.Core.InviteResult).
func inviteResult(ctx context.Context, r invitations.InviteResult) (api.InviteResult, error) {
	if r.Err != nil {
		p := api.ProblemInternal.Problem(ctx, "")
		return api.InviteResult{Email: r.Email, Problem: &api.InviteProblem{Type: p.Type, Title: p.Title, Status: p.Status}}, r.Err
	}
	return api.InviteResult{Email: r.Email, Invite: &api.Invite{
		Id: types.UUID(r.Issued.Invite.ID), Email: types.Email(r.Email), Role: api.RoleGuest,
		ExpiresAt: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), Link: &r.Issued.Link,
	}}, nil
}

func projectBody() api.AgentTemplateApplication {
	body := standupBody()
	body.TemplateId = "project-channel"
	body.Values = map[string]any{
		"project": "acme", "team": []any{uuid.NewV7().String()}, "topics": []any{"customer"},
		"guests": []any{"eve@client.example"},
	}
	return body
}

func guestsOf(part int, addresses ...string) *api.AppliedAgentTemplateGuests {
	body := &api.AppliedAgentTemplateGuests{}
	body.Channels = append(body.Channels, struct {
		Addresses []string `json:"addresses"`
		Part      int      `json:"part"`
	}{addresses, part})
	return body
}

// Applying lists the guests' addresses, inviting them answers with each
// link, a row's failure beside them, and reading the applied template again shows neither, only the
// invitations' ids.
func TestTheGuestsAreInvitedOnceTheTemplateIsApplied(t *testing.T) {
	h := handlersOf(t, templatestest.Project)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	body := projectBody()
	preview, err := h.PreviewAgentTemplate(ctx, api.PreviewAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, preview)
	p := preview.(api.PreviewAgentTemplate200JSONResponse)
	if c := p.Parts[0].Channel; !p.Applicable || c == nil || !c.Invites || len(c.Guests) != 1 || p.Parts[2].ChannelPart == nil || p.Parts[2].ChannelId != nil {
		t.Fatalf("preview %+v", p)
	}
	applied, err := h.ApplyAgentTemplate(ctx, api.ApplyAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, applied)
	a := applied.(api.ApplyAgentTemplate201JSONResponse)
	if room := a.Parts[0]; room.Uninvited == nil || !slices.Equal(*room.Uninvited, []string{"eve@client.example"}) || room.InvitationIds != nil {
		t.Errorf("applied %+v", room)
	}
	invited, err := h.InviteAppliedAgentTemplateGuests(ctx, api.InviteAppliedAgentTemplateGuestsRequestObject{
		AppliedId: a.Id, Body: guestsOf(2, "broken@client.example", (*a.Parts[0].Uninvited)[0]),
	})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, invited)
	if items := invited.(api.InviteAppliedAgentTemplateGuests200JSONResponse).Items; len(items) != 2 ||
		items[0].Problem == nil || items[0].Problem.Status != http.StatusInternalServerError || items[1].Invite == nil || items[1].Invite.Link == nil {
		t.Errorf("invited %+v", items)
	}
	got, err := h.GetAppliedAgentTemplate(ctx, api.GetAppliedAgentTemplateRequestObject{AppliedId: a.Id})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if room := got.(api.GetAppliedAgentTemplate200JSONResponse).Parts[0]; room.InvitationIds == nil || strings.Contains(string(raw), "client.example") {
		t.Errorf("read again %s", raw)
	}
	removed, err := h.RemoveAppliedAgentTemplate(ctx, api.RemoveAppliedAgentTemplateRequestObject{
		AppliedId: a.Id, Params: api.RemoveAppliedAgentTemplateParams{ArchiveChannels: new(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, removed)
	if parts := removed.(api.RemoveAppliedAgentTemplate200JSONResponse).Parts; parts[0].Outcome != api.AppliedAgentTemplateRemovedPartOutcomeArchived {
		t.Errorf("removed %+v", parts)
	}
}
