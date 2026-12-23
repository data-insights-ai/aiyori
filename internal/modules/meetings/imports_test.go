// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// onlyImport is the one import stored.
func (m *setup) onlyImport() meetings.Import {
	m.t.Helper()
	list := m.store.AllImports()
	if len(list) != 1 {
		m.t.Fatalf("imports %+v", list)
	}
	return list[0]
}

// A failure of Aiyori itself, such as a database that restarts, passes: the
// import is tried again, as when the tool does not answer.
func TestAPassingFailureIsRetried(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	m.tool.Fail = errors.New("connection reset")
	if _, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-1"); err != nil {
		t.Fatal(err)
	}
	m.importDue()
	got := m.onlyImport()
	if got.Status != meetings.ImportPending || got.NextAttemptAt == nil || !got.NextAttemptAt.After(m.now) {
		t.Fatalf("after a passing failure: %+v", got)
	}
	m.tool.Fail = nil
	m.now = *got.NextAttemptAt
	m.importDue()
	if got := m.onlyImport(); got.Status != meetings.ImportImported || got.Error != "" {
		t.Errorf("tried again: %+v", got)
	}
}

// A meeting asked for again is the import that is stored: queued again,
// for the key that asks now, when it did not work out, and left alone while
// it runs or once it is here.
func TestAMeetingIsAskedForAgain(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	ask := func() meetings.Import {
		t.Helper()
		i, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-1")
		if err != nil {
			t.Fatal(err)
		}
		if i.ID != m.onlyImport().ID {
			t.Fatalf("answered %+v, stored %+v", i, m.onlyImport())
		}
		return i
	}
	m.tool.Fail = meetings.ErrNoTranscript
	first := ask()
	if again := ask(); again.ID != first.ID || again.Status != meetings.ImportPending {
		t.Fatalf("asked twice: %+v, then %+v", first, again)
	}
	m.importDue()
	failed := m.onlyImport()
	if failed.Status != meetings.ImportFailed {
		t.Fatalf("no transcript: %+v", failed)
	}
	m.tool.Fail = nil
	key := uuid.NewV7()
	again, err := m.imports.ImportMeeting(
		identity.WithPrincipal(t.Context(), identity.Principal{UserID: m.ownerID, Role: identity.RoleMember, KeyID: key}), f.ID, "inst-1")
	if err != nil || again.ID != first.ID || again.Status != meetings.ImportPending || again.Error != "" || again.KeyID != key ||
		again.MessageID != failed.MessageID {
		t.Fatalf("asked again: %+v, %v", again, err)
	}
	m.importDue()
	if got := ask(); got.Status != meetings.ImportImported {
		t.Errorf("once it is here: %+v", got)
	}
}
