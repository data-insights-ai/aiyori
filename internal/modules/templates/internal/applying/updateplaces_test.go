// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// A channel's name and topic are written anew, its guests are neither
// stored nor asked for again, and an archived one is not restored.
func TestAChannelIsUpdatedWithoutItsGuests(t *testing.T) {
	w := newWorldOf(t, projectWith(t))
	a := w.apply(w.as(w.admin), w.project())
	w.ship(projectWith(t, "version: 1", "version: 2", "The project ", "All about "))
	room := partOf(a, definition.KindChannel).ID
	r := applying.UpdateRequest{Version: 2}
	p, err := w.s.PreviewUpdate(w.as(w.admin), a.ID, r)
	if err != nil || p.Parts[0].State != applying.StateChanged || p.Parts[0].Now.Topic != "The project acme" || !p.Applicable() {
		t.Fatalf("preview %+v %v", p, err)
	}
	if _, err := w.s.Update(w.as(w.admin), a.ID, r); err != nil || w.channels.topics[room] != "All about acme" {
		t.Errorf("%v, topic %q", err, w.channels.topics[room])
	}
	if _, raw := w.stored(a.ID); strings.Contains(strings.ToLower(raw), "client.example") || strings.Contains(raw, "guest@") {
		t.Errorf("stored %s", raw)
	}
	w.channels.archived = append(w.channels.archived, room)
	next, err := w.s.Update(w.as(w.admin), a.ID, applying.UpdateRequest{Version: 2, Values: map[string]any{"guests": []any{guest}}})
	if err != nil || len(next.Uninvited) != 0 {
		t.Errorf("guests of an archived channel %v, %v", next.Uninvited, err)
	}
	_, err = w.s.Update(w.as(w.admin), a.ID, applying.UpdateRequest{Version: 2, Restore: []uuid.UUID{room}})
	if !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("restoring an archived channel: %v", err)
	}
}

// The applier's own workflow keeps the number its name got, and its
// direct conversation is found again.
func TestAnOwnWorkflowKeepsItsNumber(t *testing.T) {
	raw, err := fs.ReadFile(definitions.FS, "weekly-digest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := newWorldOf(t, definitions.FS)
	r := applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String()}, "days": []any{"fri"}, "time": "15:00", "timeZone": "Europe/Vienna",
	}}
	w.apply(w.as(w.owner), r)
	a := w.apply(w.as(w.owner), r)
	direct := w.channels.direct
	if p := w.preview(a.ID, applying.UpdateRequest{}); len(only(p, applying.StateSame)) != 2 {
		t.Fatalf("preview %+v", states(p))
	}
	next := strings.NewReplacer("version: 1", "version: 2", "displayName: ", "displayName: New ").Replace(string(raw))
	w.ship(fstest.MapFS{"weekly-digest.yaml": {Data: []byte(next)}})
	w.update(a.ID, applying.UpdateRequest{})
	if got := w.flows.all[partOf(a, "workflow").ID]; got.Name != "Weekly digest: general (2)" || w.channels.direct != direct {
		t.Errorf("the workflow %q, direct %s, was %s", got.Name, w.channels.direct, direct)
	}
}

// An archived channel holds up no update that writes nothing in it, and a
// membership that is gone needs no right to add one.
func TestAnArchivedChannelHoldsUpNothingThatStays(t *testing.T) {
	w, a := withKit(t, "displayName: Kit", "displayName: Kit two")
	w.channels.archived = []uuid.UUID{w.channel}
	delete(w.channels.members[w.channel], a.Parts[0].ID)
	p := w.preview(a.ID, applying.UpdateRequest{})
	if !p.Applicable() || p.Parts[1].State != applying.StateGone || p.Parts[0].State != applying.StateChanged {
		t.Fatalf("preview %+v", p.Parts)
	}
	if p := w.preview(a.ID, applying.UpdateRequest{Restore: []uuid.UUID{w.channel}}); p.Applicable() || p.Parts[1].Refusal == nil {
		t.Errorf("restoring there %+v", p.Parts[1])
	}
	w.update(a.ID, applying.UpdateRequest{})
}
