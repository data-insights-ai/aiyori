// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/compliance/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity"
	idrecords "github.com/data-insights-ai/aiyori/internal/identity/records"
)

func setup() (*httpapi.Handlers, *compliancetest.Modules, context.Context, uuid.UUID) {
	modules := &compliancetest.Modules{Channels: map[uuid.UUID]chat.ChannelView{}}
	drafts := &compliancetest.Part{Name: "later", M: modules, Field: "drafts", Items: []any{api.ExportedDraft{Text: "not sent yet"}}}
	service := compliance.NewService(modules.Deps(compliancetest.NewStore(), drafts), compliance.Fixed{AuditRetention: 365 * compliance.Day})
	me := uuid.NewV7()
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: me, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	return httpapi.NewHandlers(service), modules, ctx, me
}

// The export streams one JSON object that the contract's type reads, with
// the entries naming the person marked as actor or target, and the address
// only where they acted: as a target the address is the admin's.
func TestTheExportIsOneJSONDocumentOfTheContractsShape(t *testing.T) {
	h, modules, ctx, me := setup()
	modules.Events = []audit.Event{
		{Action: audit.SessionSignedIn, Actor: me, Target: "sessions/x", Outcome: audit.OutcomeSuccess, IP: "198.51.100.7"},
		{Action: audit.UserDisabled, Actor: uuid.NewV7(), Target: "users/" + me.String(), Outcome: audit.OutcomeSuccess, IP: "203.0.113.9"},
	}
	grok := identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Grok", OwnerID: &me, Disabled: true}
	modules.Access = idrecords.Access{ServiceAccounts: []idrecords.OwnedAccount{
		{Account: grok, APIKeys: []identity.APIKey{{Name: "tool", Scopes: []string{identity.ScopeChatRead}}}},
	}}
	modules.Chat = records.PersonalData{
		Memberships: []chat.Member{{ChannelID: uuid.NewV7(), UserID: me, Role: chat.RoleOwner}},
		Status:      &presence.Status{UserID: me, Emoji: "🌴", Text: "away"},
		Files:       []chat.Attachment{{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), UploaderID: me, Name: "notes.txt", ContentType: "text/plain", Size: 5}},
		Voted:       []records.PollVote{{MessageID: uuid.NewV7(), ChannelID: uuid.NewV7()}},
	}
	// Without the modules' parts the export lacks their fields; the
	// api's routes test (internal/app) checks the whole one against the
	// contract.
	resp, err := h.ExportMyData(ctx, api.ExportMyDataRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := resp.VisitExportMyDataResponse(rec); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", rec.Header())
	}
	var got api.PersonalDataExport
	if err := json.Unmarshal(rec.Body.Bytes(), &got, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("%v in %s", err, rec.Body.String())
	}
	if uuid.UUID(got.Account.Id) != me || len(got.Messages) != 1 || got.Messages[0].Text != "hello" || len(got.AuditEvents) != 2 {
		t.Errorf("export %+v", got)
	}
	if len(got.ChannelMemberships) != 1 || got.ChannelMemberships[0].Role != api.ChannelRole("owner") || got.Status == nil || got.Status.Text != "away" ||
		len(got.Files) != 1 || got.Files[0].MessageId != nil || got.Sessions == nil || got.SavedMessages == nil {
		t.Errorf("access and chat: %+v %+v %+v", got.ChannelMemberships, got.Status, got.Files)
	}
	if owned := *got.ServiceAccounts; len(owned) != 1 || uuid.UUID(owned[0].Id) != grok.ID || !owned[0].Disabled ||
		len(owned[0].ApiKeys) != 1 || owned[0].ApiKeys[0].Name != "tool" {
		t.Errorf("own service accounts: %+v", owned)
	}
	if got.AnonymousVotes == nil || len(*got.AnonymousVotes) != 1 || uuid.UUID((*got.AnonymousVotes)[0].MessageId) != modules.Chat.Voted[0].MessageID {
		t.Errorf("anonymous votes %+v", got.AnonymousVotes)
	}
	if len(got.Drafts) != 1 || got.Drafts[0].Text != "not sent yet" {
		t.Errorf("a part's field: %+v", got.Drafts)
	}
	if got.AuditEvents[0].As != "actor" || got.AuditEvents[1].As != "target" || *got.AuditEvents[0].Ip != "198.51.100.7" || got.AuditEvents[1].Ip != nil {
		t.Errorf("audit entries %+v", got.AuditEvents)
	}
}

// The policy reads with the server's fixed periods; errors map to statuses.
func TestThePolicyAndItsErrors(t *testing.T) {
	h, _, ctx, _ := setup()
	got, err := h.GetRetentionPolicy(ctx, api.GetRetentionPolicyRequestObject{})
	apitest.Answer(t, got)
	p, ok := got.(api.GetRetentionPolicy200JSONResponse)
	if err != nil || !ok || p.AuditDays != 365 || p.AssistantRunDays != int(compliance.DefaultRunRetention/compliance.Day) {
		t.Errorf("policy %+v, %v", got, err)
	}
	if status, ok := httpapi.Status(compliance.ErrInvalidInput); !ok || status != http.StatusUnprocessableEntity || !httpapi.Detail(compliance.ErrInvalidInput) {
		t.Errorf("invalid input: %d", status)
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("an unknown error has a status")
	}
	deleteMyAccount, err := h.DeleteMyAccount(ctx, api.DeleteMyAccountRequestObject{})
	apitest.Answer(t, deleteMyAccount)
	if err != nil {
		t.Errorf("delete: %v", err)
	}
}
