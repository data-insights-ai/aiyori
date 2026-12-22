// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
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

// A deletion records what each part reads first, erases identity, then
// the parts that act in the person's name, chat, notify and the other
// parts, each with what it kept, and is in the audit log; one that stops
// half way is finished by the next sweep from what was recorded; a
// refused one erases nothing.
func TestDeletingAnAccountAndFinishingItLater(t *testing.T) {
	h := newHarness(t, nil)
	ctx := as(identity.RoleMember)
	h.modules.Fail = map[string]error{"notifications": errors.New("database down")}
	if _, err := h.service.DeleteMyAccount(ctx); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 1 || string(pending[0].Kept["data"]) != `["kept"]` {
		t.Fatalf("pending %+v, want the deletion kept with what the parts read", pending)
	}
	h.modules.Fail, h.data.Kept = nil, []byte(`["changed"]`)
	if _, err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 0 {
		t.Errorf("pending %v after the sweep", pending)
	}
	want := []string{"identity", "acting", "chat", "notifications", "identity", "acting", "chat", "notifications", "data"}
	if !slices.Equal(h.modules.Calls, want) {
		t.Errorf("calls %v, want %v", h.modules.Calls, want)
	}
	if len(h.data.Erased) != 1 || string(h.data.Erased[0]) != `["kept"]` {
		t.Errorf("the data part erased with %q, want what it read when the deletion began", h.data.Erased)
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.UserDeleted {
		t.Errorf("audit %+v", h.modules.Entries)
	}

	h.modules.Calls, h.modules.Refuse = nil, identity.ErrForbidden
	if _, err := h.service.DeleteAccount(ctx, uuid.NewV7()); !errors.Is(err, identity.ErrForbidden) || len(h.modules.Calls) != 0 {
		t.Errorf("a refused deletion: %v, calls %v", err, h.modules.Calls)
	}
	h.modules.Calls, h.data.Erased = nil, nil
	ctx = as(identity.RoleAdmin) // another person, whose account still is
	h.modules.Refuse, h.modules.Fail = nil, map[string]error{"identity": identity.ErrInvalidInput}
	if _, err := h.service.DeleteMyAccount(ctx); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("the last admin: %v", err)
	}
	if len(h.data.Erased) != 0 || !slices.Equal(h.modules.Calls, []string{"identity"}) {
		t.Errorf("a refused account deletion erased the parts (calls %v)", h.modules.Calls)
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 0 {
		t.Errorf("a refused erasure stays pending: %v", pending)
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

// An erasure of a person a legal hold covers names what it kept (GDPR
// Art. 17(3)(e)), and the audit entry says so; without a hold it keeps
// nothing more.
func TestAnErasureNamesWhatAHoldKeeps(t *testing.T) {
	person := uuid.NewV7()
	h := newHarness(t, compliancetest.Hold{
		Now:       chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{person}}},
		Custodian: 1,
	})
	h.modules.Held = records.HeldCounts{Messages: 4, Reactions: 2}
	kept, err := h.service.DeleteAccount(as(identity.RoleAdmin), person)
	if err != nil {
		t.Fatal(err)
	}
	want := []compliance.Kept{{Item: compliance.KeptMessages, Count: 4}, {Item: compliance.KeptReactions, Count: 2}, {Item: compliance.KeptCustodian, Count: 1}}
	if !slices.Equal(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
	if e := h.modules.Entries; len(e) != 1 || e[0].Details["kept.messages"] != "4" || e[0].Details["kept.custodian"] != "1" {
		t.Errorf("audit %+v", e)
	}

	free := newHarness(t, nil)
	free.modules.Held = records.HeldCounts{Messages: 4}
	if kept, err := free.service.DeleteAccount(as(identity.RoleAdmin), uuid.NewV7()); err != nil || len(kept) != 0 {
		t.Errorf("without a hold: %+v, %v", kept, err)
	}
}

// A run a person asked an assistant for is theirs in their export.
func TestAnExportNamesWhoAskedTheAssistant(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	e := audit.Event{Action: audit.ConnectorCalled, Actor: bot, Details: map[string]string{audit.RequestedBy: ada.String(), audit.HandedBy: "work"}}
	if !compliance.NamesAsActor(e, ada) {
		t.Error("the run Ada asked for names her as its target")
	}
}

// A deletion identity refuses is over with its answer: it leaves no record
// a later sweep would carry out, whatever the refusal says.
func TestARefusedDeletionLeavesNothingPending(t *testing.T) {
	for _, refusal := range []error{identity.ErrInvalidInput, identity.ErrConflict, waysin.ErrNoEmergencyAccess, identity.ErrForbidden, identity.ErrNotFound} {
		h := newHarness(t, nil)
		h.modules.Fail = map[string]error{"identity": refusal}
		_, err := h.service.DeleteAccount(as(identity.RoleAdmin), uuid.NewV7())
		if !errors.Is(err, refusal) {
			t.Errorf("refused with %v: %v", refusal, err)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if len(pending) != 0 || len(h.modules.Entries) != 0 {
			t.Errorf("refused with %v: pending %v, audit %+v", refusal, pending, h.modules.Entries)
		}
	}
}

// The sweep never ends an account: a recorded deletion whose account still
// is was refused (by a release that kept its record) or failed before it
// began, so the sweep drops it once no request can be at it, and names it
// in the log.
func TestTheSweepDropsADeletionThatEndedNothing(t *testing.T) {
	h := newHarness(t, nil)
	var log bytes.Buffer
	deps := h.modules.Deps(h.store, h.acting, h.data)
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }),
		compliance.WithLogger(slog.New(slog.NewTextHandler(&log, nil))))
	person := uuid.NewV7()
	err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-59*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, left := range []int{1, 0} {
		if _, err := service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if len(pending) != left || len(h.modules.Calls) != 0 {
			t.Fatalf("pending %v (want %d), calls %v (want none)", pending, left, h.modules.Calls)
		}
		h.now = h.now.Add(time.Minute)
	}
	if !strings.Contains(log.String(), person.String()) {
		t.Errorf("the log %q does not name the dropped deletion", log.String())
	}

	// While identity cannot say whether the account ended, nothing is dropped.
	err = h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	h.modules.Fail = map[string]error{"erased": errors.New("database down")}
	if _, err := service.Sweep(t.Context()); err == nil {
		t.Error("a failed lookup went unnoticed")
	}
	if pending, _ := h.store.PendingErasures(t.Context()); len(pending) != 1 {
		t.Errorf("pending %v, want the record kept", pending)
	}
}

// A deletion that fails after identity ended the account is audited by
// whoever asked for it, and the sweep finishes it.
func TestADeletionThatFailsAfterTheAccountEndedIsAudited(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = halted{Modules: h.modules, cancel: func() {}, fail: errors.New("the avatar's files are left")}
	_, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(as(identity.RoleAdmin), person)
	if err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.UserDeleted {
		t.Errorf("audit %+v, want the deletion", h.modules.Entries)
	}
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, _ := h.store.PendingErasures(t.Context())
	if len(pending) != 0 || len(h.data.Erased) != 1 {
		t.Errorf("after the sweep: pending %v, the data part erased %d times", pending, len(h.data.Erased))
	}
}

// halted is a request whose connection drops while identity ends the
// account: the account ended, the request can do nothing more.
type halted struct {
	*compliancetest.Modules
	cancel context.CancelFunc
	fail   error
}

func (m halted) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if err := m.Modules.EraseAccount(ctx, id); err != nil {
		return err
	}
	m.cancel()
	return m.fail
}

func (m halted) Erased(ctx context.Context, id uuid.UUID) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return m.Modules.Erased(ctx, id)
}

// A request that is canceled while the account ends is still audited, and
// by it, once.
func TestACanceledDeletionIsAuditedOnce(t *testing.T) {
	h := newHarness(t, nil)
	ctx, cancel := context.WithCancel(as(identity.RoleAdmin))
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = halted{Modules: h.modules, cancel: cancel, fail: context.Canceled}
	person := uuid.NewV7()
	_, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(ctx, person)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the canceled request: %v", err)
	}
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if e := h.modules.Entries; len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Actor != p.UserID || e[0].Details["by"] != "" {
		t.Errorf("audit %+v, want the deletion by %s", e, p.UserID)
	}
}

// The api that stopped after identity ended the account recorded nothing:
// the sweep names the deletion then, once, by whoever asked for it, and
// says that it was the one that recorded it.
func TestTheSweepAuditsADeletionThatNobodyRecorded(t *testing.T) {
	h := newHarness(t, nil)
	person, admin, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	h.modules.Ended = []uuid.UUID{person}
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: admin, RequestedKey: key}, h.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Sweep(t.Context()); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	h.modules.Fail = nil
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := h.modules.Entries
	if len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Target != "users/"+person.String() || e[0].Actor != admin || e[0].KeyID != key ||
		e[0].Details["by"] != "sweep" || e[0].Details["requestedAt"] != h.now.Format(time.RFC3339) {
		t.Errorf("audit %+v, want one deletion asked for by %s", e, admin)
	}
}

// A record of the release before names nobody and does not tell whether
// its request was audited: the audit log does, and an entry the sweep
// writes for it names no one.
func TestADeletionOfTheReleaseBeforeIsAuditedOnlyWhenTheLogLacksIt(t *testing.T) {
	for name, logged := range map[string]bool{"in the log": true, "not in the log": false} {
		h := newHarness(t, nil)
		person := uuid.NewV7()
		h.modules.Ended = []uuid.UUID{person}
		if logged {
			h.modules.Events = []audit.Event{{Action: audit.UserDeleted, Target: "users/" + person.String()}}
		}
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		e, want := h.modules.Entries, 1
		if logged {
			want = 0
		}
		if len(e) != want || want == 1 && e[0].Actor != (uuid.UUID{}) {
			t.Errorf("%s: audit %+v", name, e)
		}
	}
}

// meanwhile is a store on which someone asks for the deletion again while
// the sweep looks at the old, abandoned record.
type meanwhile struct {
	compliance.Store
	again func()
}

func (s meanwhile) PendingErasures(ctx context.Context) ([]compliance.Erasure, error) {
	out, err := s.Store.PendingErasures(ctx)
	s.again()
	return out, err
}

// The sweep drops only the record it read: a deletion asked for anew at
// that moment keeps its own, to be finished if it stops half way.
func TestTheSweepLeavesADeletionAskedForAnew(t *testing.T) {
	h := newHarness(t, nil)
	person, admin := uuid.NewV7(), uuid.NewV7()
	if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Store = meanwhile{Store: h.store, again: func() {
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: admin}, h.now); err != nil {
			t.Error(err)
		}
	}}
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	if _, err := service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, err := h.store.PendingErasures(t.Context())
	if err != nil || len(pending) != 1 || !pending[0].RequestedAt.Equal(h.now) || pending[0].RequestedBy != admin {
		t.Errorf("pending %+v, %v; want the new request's", pending, err)
	}
}

// The sweep names who asked last also when they asked while it ran: the
// entry is made of the record as it is marked, not as the sweep read it.
func TestTheSweepNamesWhoAskedAnewMeanwhile(t *testing.T) {
	h := newHarness(t, nil)
	person, first, second, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: first}, h.now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Store = meanwhile{Store: h.store, again: func() {
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: second, RequestedKey: key}, h.now); err != nil {
			t.Error(err)
		}
		h.modules.Ended = append(h.modules.Ended, person)
	}}
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	if _, err := service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := h.modules.Entries; len(e) != 1 || e[0].Actor != second || e[0].KeyID != key || e[0].Details["requestedAt"] != h.now.Format(time.RFC3339) {
		t.Errorf("audit %+v, want one deletion asked for by %s", e, second)
	}
}

// overlapping is identity for two requests to delete one account: the
// first runs the second's at the moment it names, and the second is
// refused with refusal.
type overlapping struct {
	*compliancetest.Modules
	// before runs when the first is about to end the account, after when
	// it has ended it.
	before, after func()
	refusal       error
	calls         int
}

func (o *overlapping) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if o.calls++; o.calls > 1 {
		return o.refusal
	}
	for _, step := range []func() error{
		func() error { o.before(); return nil },
		func() error { return o.Modules.EraseAccount(ctx, id) },
		func() error { o.after(); return nil },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// Two requests delete one account at once and the second is refused,
// before the first ended the account or after: the deletion is in the audit
// log once, by the first, and its record stays until the erasure is done.
func TestOfTwoDeletionsAtOnceTheOneThatEndedTheAccountIsAudited(t *testing.T) {
	nothing := func() {}
	t.Run("refused before", func(t *testing.T) {
		refusedBeside(t, identity.ErrConflict, func(o *overlapping, second func()) { o.before, o.after = second, nothing })
	})
	t.Run("refused after", func(t *testing.T) {
		refusedBeside(t, identity.ErrNotFound, func(o *overlapping, second func()) { o.before, o.after = nothing, second })
	})
}

// refusedBeside runs a deletion that fails in chat, with a second one,
// refused, at the moment at sets, and then the sweep.
func refusedBeside(t *testing.T, refusal error, at func(*overlapping, func())) {
	h := newHarness(t, nil)
	first, second, person := as(identity.RoleAdmin), as(identity.RoleAdmin), uuid.NewV7()
	identities := &overlapping{Modules: h.modules, refusal: refusal}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = identities
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time {
		h.now = h.now.Add(time.Second)
		return h.now
	}))
	at(identities, func() {
		_, err := service.DeleteAccount(second, person)
		if !errors.Is(err, refusal) {
			t.Errorf("the second request: %v, want %v", err, refusal)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if slices.Contains(h.modules.Ended, person) != (len(pending) == 1) {
			t.Errorf("after the refusal pending %+v, want the record only of an account that ended", pending)
		}
	})
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	if _, err := service.DeleteAccount(first, person); err == nil {
		t.Error("a failed step went unnoticed")
	}
	if pending, err := h.store.PendingErasures(t.Context()); err != nil || len(pending) != 1 {
		t.Errorf("pending %+v, %v; want the erasure to finish", pending, err)
	}
	h.modules.Fail = nil
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(first)
	if e := h.modules.Entries; len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Actor != p.UserID {
		t.Errorf("audit %+v, want one deletion by %s", e, p.UserID)
	}
	if len(h.data.Erased) != 1 {
		t.Errorf("the data part erased %d times, want once", len(h.data.Erased))
	}
}

// late is identity for a request during whose check, or whose ending of
// the account, another one runs.
type late struct {
	*compliancetest.Modules
	check, erase func() error
}

func (l *late) CheckDeletion(ctx context.Context, id uuid.UUID) error {
	if err := l.Modules.CheckDeletion(ctx, id); err != nil {
		return err
	}
	return l.once(&l.check)
}

func (l *late) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if err := l.once(&l.erase); err != nil {
		return err
	}
	return l.Modules.EraseAccount(ctx, id)
}

func (*late) once(f *func() error) error {
	run := *f
	*f = nil
	if run == nil {
		return nil
	}
	return run()
}

// A request that was checked before another one ended the account, and is
// recorded after it, ended nothing: it is refused, audits nothing and
// changes no record, whether the other one's erasure is done or not.
func TestADeletionThatComesTooLateAuditsNothing(t *testing.T) {
	for name, fail := range map[string]map[string]error{"the other is done": nil, "the other stopped half way": {"chat": errors.New("chat down")}} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil)
			first, person := as(identity.RoleAdmin), uuid.NewV7()
			identities := &late{Modules: h.modules}
			deps := h.modules.Deps(h.store, h.acting, h.data)
			deps.Accounts = identities
			service := compliance.NewService(deps, compliance.Fixed{})
			h.modules.Fail = fail
			var before []compliance.Erasure
			identities.check = func() error {
				_, err := service.DeleteAccount(first, person)
				if (err != nil) != (fail != nil) {
					t.Errorf("the first request: %v", err)
				}
				before, err = h.store.PendingErasures(t.Context())
				return err
			}
			if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); !errors.Is(err, identity.ErrNotFound) {
				t.Errorf("the late request: %v, want ErrNotFound", err)
			}
			p, _ := identity.PrincipalFrom(first)
			if e := h.modules.Entries; len(e) != 1 || e[0].Actor != p.UserID {
				t.Errorf("audit %+v, want one deletion by %s", e, p.UserID)
			}
			after, err := h.store.PendingErasures(t.Context())
			if err != nil || len(after) != len(fail) || !reflect.DeepEqual(after, before) {
				t.Errorf("pending %+v, %v; want it as the first left it: %+v", after, err, before)
			}
		})
	}
}

// A request refused once another one ended the account keeps the record of
// the erasure, which is not done yet.
func TestADeletionRefusedOnceTheAccountEndedKeepsTheRecord(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	identities := &late{Modules: h.modules}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = identities
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	identities.erase = func() error {
		if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); err == nil {
			t.Error("a failed step went unnoticed")
		}
		return identity.ErrConflict
	}
	if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("the refused request: %v", err)
	}
	if pending, err := h.store.PendingErasures(t.Context()); err != nil || len(pending) != 1 || len(h.modules.Entries) != 1 {
		t.Errorf("pending %+v, %v, audit %+v; want the erasure to finish and one entry", pending, err, h.modules.Entries)
	}
}

// A deletion that another request or the sweep recorded and finished
// already is not recorded again by the request that comes late.
func TestADeletionFinishedByAnotherIsNotAuditedTwice(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = &overlapping{Modules: h.modules, before: func() {}, after: func() {
		h.modules.Events = []audit.Event{{Action: audit.UserDeleted, Target: "users/" + person.String()}}
		if err := h.store.FinishErasure(t.Context(), person); err != nil {
			t.Error(err)
		}
	}}
	if _, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(as(identity.RoleAdmin), person); err != nil {
		t.Fatal(err)
	}
	pending, _ := h.store.PendingErasures(t.Context())
	if len(h.modules.Entries) != 0 || len(pending) != 0 {
		t.Errorf("audit %+v, pending %+v; want none", h.modules.Entries, pending)
	}
}
