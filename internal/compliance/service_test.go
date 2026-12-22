// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

type harness struct {
	store   *compliancetest.Store
	modules *compliancetest.Modules
	// acting and data are two modules' parts, one of each stage.
	acting, data *compliancetest.Part
	service      *compliance.Service
	now          time.Time
}

func newHarness(t *testing.T, hold compliance.Hold) *harness {
	t.Helper()
	h := &harness{
		store: compliancetest.NewStore(), modules: &compliancetest.Modules{Channels: map[uuid.UUID]chat.ChannelView{}},
		now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
	}
	h.acting = &compliancetest.Part{Name: "acting", Stage: module.StageActing, M: h.modules, Field: "acting", Items: []any{1}}
	h.data = &compliancetest.Part{Name: "data", M: h.modules, Kept: []byte(`["kept"]`), Field: "data", Items: []any{2}}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Hold = hold
	h.service = compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	return h
}

func as(role identity.Role) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: role, SessionID: uuid.NewV7()})
}

func (h *harness) channel(kind chat.Kind, role chat.Role) uuid.UUID {
	id := uuid.NewV7()
	h.modules.Channels[id] = chat.ChannelView{ID: id, Kind: kind, Role: role}
	return id
}

// Only admins set the workspace's policy, within its bounds, and every
// change is in the audit log; everyone signed in reads it.
func TestTheWorkspacePolicy(t *testing.T) {
	h := newHarness(t, nil)
	p, err := h.service.Policy(as(identity.RoleMember))
	if err != nil || p != compliance.DefaultPolicy {
		t.Fatalf("default: %+v, %v", p, err)
	}
	want := compliance.Policy{MessageDays: 365, NotificationReadDays: 30, NotificationDays: 90}
	if _, err := h.service.SetPolicy(as(identity.RoleMember), want); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member set the policy: %v", err)
	}
	for _, bad := range []compliance.Policy{
		{MessageDays: -1, NotificationReadDays: 1, NotificationDays: 1}, {NotificationReadDays: 10, NotificationDays: 5}, {NotificationReadDays: 1},
	} {
		if _, err := h.service.SetPolicy(as(identity.RoleAdmin), bad); !errors.Is(err, compliance.ErrInvalidInput) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if got, err := h.service.SetPolicy(as(identity.RoleAdmin), want); err != nil || got != want {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.RetentionUpdated {
		t.Errorf("audit %+v", h.modules.Entries)
	}
	if len(h.store.Events()) != 1 || h.store.Events()[0] != (compliance.Event{Type: compliance.RetentionUpdated, Topic: chat.PublicChannels}) {
		t.Errorf("events %+v, want the change told to everyone", h.store.Events())
	}
}

// A channel's owner shortens its retention, never beyond the workspace's;
// a direct conversation and a mere member may not.
func TestAChannelOnlyShortensItsRetention(t *testing.T) {
	h := newHarness(t, nil)
	admin := as(identity.RoleAdmin)
	if _, err := h.service.SetPolicy(admin, compliance.Policy{MessageDays: 90, NotificationReadDays: 30, NotificationDays: 90}); err != nil {
		t.Fatal(err)
	}
	owned := h.channel(chat.KindPublic, chat.RoleOwner)
	joined := h.channel(chat.KindPublic, chat.RoleMember)
	direct := h.channel(chat.KindDirect, chat.RoleMember)
	owner := as(identity.RoleMember)
	if _, err := h.service.SetChannelRetention(owner, owned, 120); !errors.Is(err, compliance.ErrInvalidInput) {
		t.Errorf("longer than the workspace: %v", err)
	}
	got, err := h.service.SetChannelRetention(owner, owned, 30)
	if err != nil || got.MessageDays != 30 || got.EffectiveDays != 30 {
		t.Errorf("shorter: %+v, %v", got, err)
	}
	last := h.store.Events()[len(h.store.Events())-1]
	if last != (compliance.Event{Type: compliance.ChannelRetentionUpdated, Topic: chat.ChannelTopic(owned), ChannelID: owned}) {
		t.Errorf("event %+v, want the change told to the channel", last)
	}
	if _, err := h.service.SetChannelRetention(owner, joined, 30); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := h.service.SetChannelRetention(admin, direct, 30); !errors.Is(err, compliance.ErrInvalidInput) {
		t.Errorf("a direct conversation: %v", err)
	}
	if got, _ := h.service.ChannelRetention(owner, joined); got.MessageDays != 0 || got.EffectiveDays != 90 {
		t.Errorf("a channel that follows the workspace: %+v", got)
	}
	if _, err := h.service.ChannelRetention(owner, uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a channel the caller cannot read: %v", err)
	}
}

// The sweep applies the workspace's and each channel's period (chat keeps
// what legal holds cover), keeps notifications no longer than messages,
// lets the purge take what holds no longer keep, and hands every part the
// same expiries.
func TestTheSweepAppliesEveryPolicy(t *testing.T) {
	h := newHarness(t, nil)
	h.modules.Released = 3
	h.modules.PrunedChanges = 5
	admin := as(identity.RoleAdmin)
	if _, err := h.service.SetPolicy(admin, compliance.Policy{MessageDays: 60, NotificationReadDays: 30, NotificationDays: 365}); err != nil {
		t.Fatal(err)
	}
	short := h.channel(chat.KindPrivate, chat.RoleOwner)
	if _, err := h.service.SetChannelRetention(admin, short, 7); err != nil {
		t.Fatal(err)
	}
	swept, err := h.service.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := h.modules
	if len(m.Expired) != 2 || !m.Expired[0].Before.Equal(h.now.Add(-60*compliance.Day)) || m.Expired[0].Channel != (uuid.UUID{}) {
		t.Errorf("workspace expiry %+v", m.Expired)
	}
	if m.Expired[1].Channel != short || !slices.Equal(m.ChannelPruned, []uuid.UUID{short}) {
		t.Errorf("channel expiry %+v, notifications %v", m.Expired[1:], m.ChannelPruned)
	}
	if len(m.Pruned) != 1 || m.Pruned[0].All != 60*compliance.Day || m.Pruned[0].Read != 30*compliance.Day {
		t.Errorf("notifications %+v, want none older than messages", m.Pruned)
	}
	for _, part := range []*compliancetest.Part{h.acting, h.data} {
		if len(part.Retained) != 1 || !part.Retained[0].Now.Equal(h.now) || !slices.EqualFunc(part.Retained[0].Expiries, m.Expired, func(x, y records.Expiry) bool {
			return x.Before.Equal(y.Before) && x.Channel == y.Channel
		}) {
			t.Errorf("%s retained %+v, want the messages' expiries %+v", part.Name, part.Retained, m.Expired)
		}
	}
	if swept["messages"] != 2 || swept["releasedFromHolds"] != 3 || swept["changes"] != 5 || swept["acting"] != 1 || swept["data"] != 1 {
		t.Errorf("swept %v", swept)
	}
}

// The export is the caller's own, with every part's fields, and goes to
// the audit log.
func TestTheExportIsTheCallersOwn(t *testing.T) {
	h := newHarness(t, nil)
	ctx := as(identity.RoleMember)
	p, _ := identity.PrincipalFrom(ctx)
	e, err := h.service.Export(ctx)
	if err != nil || e.Account.User.ID != p.UserID {
		t.Fatalf("export %+v, %v", e.Account, err)
	}
	for m, err := range e.Messages {
		if err != nil {
			t.Fatal(err)
		}
		if m.AuthorID != p.UserID {
			t.Errorf("someone else's message %+v", m)
		}
	}
	w := fields{}
	for _, write := range e.Parts {
		write(w)
	}
	if len(w) != 2 || !slices.Equal(w["acting"], []any{1}) || !slices.Equal(w["data"], []any{2}) {
		t.Errorf("the parts wrote %v", w)
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.PersonalDataExported {
		t.Errorf("audit %+v", h.modules.Entries)
	}
	if _, err := h.service.Export(context.Background()); err == nil {
		t.Error("an export without a caller")
	}
}

// fields is an export's fields by name.
type fields map[string][]any

func (f fields) Items(name string, items iter.Seq2[any, error]) {
	var all []any
	for v, err := range items {
		if err != nil { // the writer has no test to fail: a read error must not count as an item
			panic(fmt.Sprintf("%s: %v", name, err))
		}
		all = append(all, v)
	}
	f[name] = all
}

// A run a person asked an assistant for is theirs in their export.
func TestAnExportNamesWhoAskedTheAssistant(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	e := audit.Event{Action: audit.ConnectorCalled, Actor: bot, Details: map[string]string{audit.RequestedBy: ada.String(), audit.HandedBy: "work"}}
	if !compliance.NamesAsActor(e, ada) {
		t.Error("the run Ada asked for names her as its target")
	}
}
