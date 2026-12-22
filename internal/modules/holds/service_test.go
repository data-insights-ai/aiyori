// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holds_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
)

// Only a compliance account lists, creates or reads holds and settings;
// an admin does not.
func TestOnlyAComplianceAccountManagesHolds(t *testing.T) {
	h := holdstest.NewHarness(t)
	admin, _ := h.Person(identity.RoleAdmin, "Ada")
	_, bob := h.Person(identity.RoleMember, "Bob")
	if _, err := h.Holds.Create(admin, holds.Definition{Matter: "m", Custodians: []uuid.UUID{bob}}, "why"); !errors.Is(err, holds.ErrForbidden) {
		t.Errorf("an admin created a hold: %v", err)
	}
	if _, err := h.Holds.Holds(admin, uuid.Max(), 10); !errors.Is(err, holds.ErrForbidden) {
		t.Errorf("an admin listed holds: %v", err)
	}
	if _, err := h.Holds.Settings(admin); !errors.Is(err, holds.ErrForbidden) {
		t.Errorf("an admin read the settings: %v", err)
	}
	if _, err := h.Exports.Request(admin, uuid.NewV7(), "why"); !errors.Is(err, holds.ErrForbidden) {
		t.Errorf("an admin asked for an export: %v", err)
	}
}

// A held channel's and a held person's messages survive retention and a
// deletion; released, the next sweep removes them. Every step takes the
// holds lock, tells the compliance accounts and keeps its reason with the
// hold, for compliance alone; the audit entry names the step, not the
// reason.
func TestAHoldKeepsWhatItCoversUntilReleased(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	ada, adaID := h.Person(identity.RoleMember, "Ada")
	bob, _ := h.Person(identity.RoleMember, "Bob")
	held := h.Channel(bob, "deal", chat.KindPublic)
	general := h.Channel(ada, "general", chat.KindPublic)
	inHeld, adas, other := h.Post(bob, held.ID, "in the held channel"), h.Post(ada, general.ID, "ada's"), h.Post(ada, general.ID, "deleted soon")
	matter := holds.Definition{Matter: "Acme v. Example", Custodians: []uuid.UUID{adaID}, Channels: []uuid.UUID{held.ID}}
	hold, err := h.Holds.Create(clara, matter, "litigation expected")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(ada, other.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(48 * time.Hour)
	if n, err := h.Records.ExpireMessages(t.Context(), records.Expiry{Before: h.Now}); err != nil || n != 0 {
		t.Fatalf("retention under the hold removed %d, %v", n, err)
	}
	kept := heldIDs(t, h, hold)
	if !slices.Equal(kept, sortedIDs(inHeld.ID, adas.ID, other.ID)) {
		t.Fatalf("the hold keeps %v", kept)
	}
	if _, err := h.Holds.Release(clara, hold.ID, "case closed"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Records.ReleaseUnheld(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n, err := h.Records.ExpireMessages(t.Context(), records.Expiry{Before: h.Now}); err != nil || n != 3 {
		t.Fatalf("after the release retention removed %d, %v", n, err)
	}
	checkSteps(t, h, clara, hold.ID, []audit.Action{audit.HoldCreated, audit.HoldReleased}, []string{"litigation expected", "case closed"})
	if h.Store.Locks() != 2 || len(h.Store.Told()) != 2 {
		t.Errorf("locks %d, told %v", h.Store.Locks(), h.Store.Told())
	}
}

func heldIDs(t *testing.T, h *holdstest.Harness, hold holds.Hold) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for m, err := range h.Records.HeldMessages(t.Context(), hold.Rule(), uuid.UUID{}, uuid.UUID{}) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m.ID)
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

func sortedIDs(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

// checkSteps checks the hold's audit entries, in order, each naming its
// step and no reason, and the steps' reasons as compliance reads them.
func checkSteps(t *testing.T, h *holdstest.Harness, compliance context.Context, id uuid.UUID, want []audit.Action, reasons []string) {
	t.Helper()
	steps, err := h.Holds.Steps(compliance, id)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(steps)
	var got []audit.Action
	var why []string
	for _, e := range h.Audit.Entries() {
		if e.Target != holds.Target(id) {
			continue
		}
		got = append(got, e.Action)
		if _, said := e.Details["reason"]; said || len(why) == len(steps) || e.Details["step"] != steps[len(why)].ID.String() {
			t.Errorf("audit entry %v names no step of %d or a reason", e.Details, len(steps))
			continue
		}
		why = append(why, steps[len(why)].Reason)
	}
	if !slices.Equal(got, want) || !slices.Equal(why, reasons) {
		t.Errorf("audited %v with steps of %v, want %v with %v", got, why, want, reasons)
	}
}

// A change names the version it read: a hold changed meanwhile or
// released refuses it.
func TestAnUpdateNamesTheVersionItRead(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	_, bob := h.Person(identity.RoleMember, "Bob")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := h.Holds.Update(clara, hold.ID, holds.Definition{Matter: "m2", Custodians: []uuid.UUID{ada, bob}}, hold.Version, "more people")
	if err != nil || changed.Version != 2 || len(changed.Custodians) != 2 {
		t.Fatalf("update %+v, %v", changed, err)
	}
	_, err = h.Holds.Update(clara, hold.ID, holds.Definition{Matter: "m3", Custodians: []uuid.UUID{ada}}, hold.Version, "stale")
	if !errors.Is(err, holds.ErrConflict) {
		t.Errorf("a stale update: %v", err)
	}
	if _, err := h.Holds.Release(clara, hold.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Holds.Release(clara, hold.ID, "again"); !errors.Is(err, holds.ErrConflict) {
		t.Errorf("a second release: %v", err)
	}
	if got, _ := h.Holds.Held(t.Context()); len(got) != 0 {
		t.Errorf("a released hold is in force: %v", got)
	}
}

// A hold needs a reason and names people's accounts and channels that
// exist, never a direct conversation, within a range that is one.
func TestAHoldsDefinitionIsChecked(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	ada, adaID := h.Person(identity.RoleMember, "Ada")
	_, bobID := h.Person(identity.RoleMember, "Bob")
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	now := h.Now
	for name, c := range map[string]struct {
		d      holds.Definition
		reason string
	}{
		"no reason":   {holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}}, ""},
		"nobody":      {holds.Definition{Matter: "m"}, "r"},
		"no matter":   {holds.Definition{Custodians: []uuid.UUID{adaID}}, "r"},
		"unknown":     {holds.Definition{Matter: "m", Custodians: []uuid.UUID{uuid.NewV7()}}, "r"},
		"direct":      {holds.Definition{Matter: "m", Channels: []uuid.UUID{direct.ID}}, "r"},
		"twice":       {holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID, adaID}}, "r"},
		"empty range": {holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}, From: now, To: now}, "r"},
	} {
		if _, err := h.Holds.Create(clara, c.d, c.reason); !errors.Is(err, holds.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An erasure names the custodian an active hold keeps, and the hold
// keeps their name; released, it erases what it recorded of an account
// erased meanwhile.
func TestAnErasureKeepsTheCustodianOfAnActiveHold(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := h.Holds.CustodianIn(t.Context(), ada); err != nil || kept != 1 {
		t.Fatalf("kept %v, %v", kept, err)
	}
	h.People.Erase(ada)
	if err := h.Holds.ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Store.Hold(t.Context(), hold.ID); got.Custodians[0].Name != "Ada" {
		t.Fatalf("an active hold lost its custodian: %+v", got.Custodians)
	}
	if custody, err := h.Holds.Custodies(t.Context(), ada); err != nil || len(custody) != 1 || custody[0].Matter != "m" {
		t.Errorf("custodies %+v, %v", custody, err)
	}
	if _, err := h.Holds.Release(clara, hold.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Store.Hold(t.Context(), hold.ID); got.Custodians[0].Name != "" || got.Custodians[0].Email != "" {
		t.Errorf("a released hold kept an erased custodian: %+v", got.Custodians)
	}
	if kept, _ := h.Holds.CustodianIn(t.Context(), ada); kept != 0 {
		t.Errorf("a released hold keeps %v", kept)
	}
}

// A custodian erased while a release runs, after it read who was erased
// and before it committed, is erased from the released hold too: the
// erasure kept them, as the hold was still active.
func TestACustodianErasedDuringTheReleaseIsErased(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	h.People.Read = func() {
		h.People.Erase(ada)
		if err := h.Holds.ErasePerson(t.Context(), ada); err != nil {
			t.Error(err)
		}
	}
	if _, err := h.Holds.Release(clara, hold.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Store.Hold(t.Context(), hold.ID); got.Custodians[0].Name != "" || got.Custodians[0].Email != "" {
		t.Errorf("a released hold kept a custodian erased during the release: %+v", got.Custodians)
	}
}

// A release whose erasure after the commit fails reports it, although
// the hold is released; releasing again finishes the erasure and reports
// the hold as released already.
func TestReleasingAgainFinishesAFailedErasure(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	h.People.Read = func() {
		h.People.Erase(ada)
		if err := h.Holds.ErasePerson(t.Context(), ada); err != nil {
			t.Error(err)
		}
		h.People.Down = errors.New("identity down")
	}
	if _, err := h.Holds.Release(clara, hold.ID, "done"); err == nil {
		t.Error("a release whose erasure failed reported nothing")
	}
	got, _ := h.Store.Hold(t.Context(), hold.ID)
	if got.Active() || got.Custodians[0].Name != "Ada" {
		t.Fatalf("after the failed erasure: %+v", got)
	}
	h.People.Down = nil
	if _, err := h.Holds.Release(clara, hold.ID, "done"); !errors.Is(err, holds.ErrConflict) {
		t.Errorf("releasing again: %v", err)
	}
	if got, _ := h.Store.Hold(t.Context(), hold.ID); got.Custodians[0].Name != "" || got.Custodians[0].Email != "" {
		t.Errorf("releasing again left the erased custodian: %+v", got.Custodians)
	}
}

// The organization may forbid encrypted channels; the ban holds only
// while a hold is active.
func TestEncryptedChannelsAreForbiddenOnlyUnderAnActiveHold(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	if _, err := h.Holds.SetSettings(clara, true, "policy"); err != nil {
		t.Fatal(err)
	}
	if forbidden, _ := h.Holds.ForbidsEncryptedChannels(t.Context()); forbidden {
		t.Error("forbidden without a hold")
	}
	if _, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r"); err != nil {
		t.Fatal(err)
	}
	if forbidden, _ := h.Holds.ForbidsEncryptedChannels(t.Context()); !forbidden {
		t.Error("allowed under an active hold")
	}
	if got := h.Audit.Actions(); !slices.Contains(got, audit.HoldSettingsUpdated) {
		t.Errorf("audited %v", got)
	}
}
