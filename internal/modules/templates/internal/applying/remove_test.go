// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// outcomes are the removed parts' outcomes by kind.
func outcomes(parts []applying.RemovedPart) map[string]applying.Outcome {
	out := map[string]applying.Outcome{}
	for _, p := range parts {
		out[p.Kind] = p.Outcome
	}
	return out
}

func (w *world) apply(ctx context.Context, r applying.Request) applying.Applied {
	w.t.Helper()
	a, err := w.s.Apply(ctx, r)
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

// Removing deletes the workflow, takes the assistant out of the channel
// and disables it; the applied template, its event and an audit entry
// follow.
func TestRemovingTakesBackWhatApplyingCreated(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	bot := a.Parts[0].ID
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]applying.Outcome{"agent": applying.Disabled, "membership": applying.Removed, "workflow": applying.Removed}
	if got := outcomes(parts); len(got) != 3 || got["agent"] != want["agent"] || got["membership"] != want["membership"] ||
		got["workflow"] != want["workflow"] {
		t.Errorf("outcomes %v", got)
	}
	if _, in := w.channels.role(w.channel, bot); in || len(w.flows.deleted) != 1 || !slices.Contains(w.assistants.disabled, bot) {
		t.Errorf("removed %v, deleted %v, disabled %v", w.channels.removed, w.flows.deleted, w.assistants.disabled)
	}
	if w.store.Len() != 0 || len(w.store.Events()) != 2 || !slices.Contains(w.audit.actions(), audit.AssistantTemplateRemoved) {
		t.Errorf("stored %d, events %v, audit %v", w.store.Len(), w.store.Events(), w.audit.actions())
	}
	if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
}

// keepAssistant leaves the assistant the template created enabled.
func TestRemovingKeepsTheAssistantWhenAsked(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{KeepAssistant: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := outcomes(parts); got["agent"] != applying.Kept || got["workflow"] != applying.Removed || len(w.assistants.disabled) != 0 {
		t.Errorf("outcomes %v, disabled %v", got, w.assistants.disabled)
	}
}

// Parts deleted by hand since are gone, and removing goes on.
func TestRemovingFindsPartsDeletedByHandGone(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	bot := a.Parts[0].ID
	if err := w.flows.Delete(context.Background(), a.Parts[2].ID); err != nil {
		t.Fatal(err)
	}
	delete(w.channels.members[w.channel], bot)
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outcomes(parts); got["workflow"] != applying.Gone || got["membership"] != applying.Gone || got["agent"] != applying.Disabled {
		t.Errorf("outcomes %v", got)
	}
}

// A template applied before its parts named their channel is removed by
// their ids alone: a workflow that is there no more is gone, one out of the
// caller's sight keeps the applied template.
func TestRemovingATemplateWhosePartsNameNoChannel(t *testing.T) {
	for name, c := range map[string]struct {
		deleted, outside bool
		want             applying.Outcome
	}{
		"in the channel":  {want: applying.Removed},
		"deleted by hand": {deleted: true, want: applying.Gone},
		"gone outside":    {deleted: true, want: applying.Gone},
		"outside":         {outside: true},
	} {
		w := newWorld(t)
		a := w.apply(w.as(w.owner), w.standup())
		if err := w.store.Delete(t.Context(), a.ID, time.Time{}, templates.AppliedEvent{}); err != nil {
			t.Fatal(err)
		}
		for i := range a.Parts {
			a.Parts[i].ChannelID = uuid.UUID{}
		}
		if err := w.store.Insert(t.Context(), a, templates.AppliedEvent{}); err != nil {
			t.Fatal(err)
		}
		if c.deleted {
			w.flows.deleted = append(w.flows.deleted, partOf(a, "workflow").ID)
		}
		if c.outside {
			w.flows.unseen = append(w.flows.unseen, partOf(a, "workflow").ID)
		}
		parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
		if c.outside {
			if !errors.Is(err, workflows.ErrForbidden) || w.store.Len() != 1 {
				t.Errorf("%s: %v, %d stored", name, err, w.store.Len())
			}
			continue
		}
		if err != nil || outcomes(parts)["workflow"] != c.want || w.store.Len() != 0 {
			t.Errorf("%s: %v %v", name, outcomes(parts), err)
		}
	}
}

// An existing assistant that was in the channel before stays in it and
// enabled: removing takes back only what applying created.
func TestAnAssistantInTheChannelBeforeStaysAfterRemoving(t *testing.T) {
	w := newWorld(t)
	bot := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", Provider: "anthropic", Model: "claude-sonnet-5-5"}
	w.assistants.all[bot.ID] = bot
	w.channels.members[w.channel][bot.ID] = chat.RoleMember
	r := w.standup()
	r.Assistant = applying.Choice{ID: bot.ID}
	a := w.apply(w.as(w.owner), r)
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outcomes(parts); got["agent"] != applying.Kept || got["membership"] != applying.Kept || got["workflow"] != applying.Removed {
		t.Errorf("outcomes %v", got)
	}
	if _, in := w.channels.role(w.channel, bot.ID); !in || len(w.assistants.disabled) != 0 {
		t.Errorf("removed %v, disabled %v", w.channels.removed, w.assistants.disabled)
	}
}

// A membership someone else added again since is theirs: it stays.
func TestAMembershipAddedAgainSinceStays(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	bot := a.Parts[0].ID
	delete(w.channels.members[w.channel], bot)
	if _, _, err := w.channels.AddNewMember(w.as(w.member), w.channel, bot); err != nil {
		t.Fatal(err)
	}
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	if err != nil {
		t.Fatal(err)
	}
	if _, in := w.channels.role(w.channel, bot); !in || outcomes(parts)["membership"] != applying.Kept {
		t.Errorf("outcomes %v", outcomes(parts))
	}
}

// The applier who left the channel removes the applied template keeping
// the assistant: its membership is kept, not reported gone, as it is
// still there.
func TestRemovingAfterLeavingTheChannelKeepsTheMembership(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	bot := a.Parts[0].ID
	delete(w.channels.members[w.channel], w.owner)
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{KeepAssistant: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := outcomes(parts); got["membership"] != applying.Kept || got["agent"] != applying.Kept {
		t.Errorf("outcomes %v", got)
	}
	if _, in := w.channels.role(w.channel, bot); !in {
		t.Error("the assistant left")
	}
}

// Only who sees the applied template removes it, and an API key needs
// each part's scope: a refused part stops the removal and the applied
// template stays.
func TestRemovingIsTheCallersOwn(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), w.standup())
	if _, err := w.s.Remove(w.as(w.member), a.ID, applying.Removal{}); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("another person: %v", err)
	}
	_, err := w.s.Remove(w.withKey(w.owner, identity.ScopeWorkflowWrite), a.ID, applying.Removal{})
	var part *templates.PartError
	if !errors.As(err, &part) || !part.Removing || part.Kind != "membership" || !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a key without chat:write: %v", err)
	}
	if w.store.Len() != 1 || len(w.flows.deleted) != 1 {
		t.Errorf("stored %d, deleted %v", w.store.Len(), w.flows.deleted)
	}
	parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	if err != nil || outcomes(parts)["workflow"] != applying.Gone {
		t.Errorf("removing again: %v %v", outcomes(parts), err)
	}
}
