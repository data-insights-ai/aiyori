// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import (
	"context"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// shelf keeps the workflows of one channel; err is what it answers.
type shelf struct {
	list []workflows.Workflow
	err  error
}

func (s *shelf) List(context.Context, uuid.UUID) ([]workflows.Workflow, error) { return s.list, s.err }

// taken is a shelf that refuses what a channel has once, as the store
// does; meanwhile is what someone else creates right before.
type taken struct {
	shelf
	meanwhile *workflows.Workflow
}

func (s *taken) Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error) {
	if s.meanwhile != nil {
		s.list, s.meanwhile = append(s.list, *s.meanwhile), nil
	}
	for _, w := range s.list {
		if w.BuiltIn == r.BuiltIn {
			return workflows.Workflow{}, workflows.ErrBuiltInTaken
		}
		if w.Name == r.Name {
			return workflows.Workflow{}, workflows.ErrNameTaken
		}
	}
	return s.shelf.Create(ctx, r)
}

func (s *shelf) Create(_ context.Context, r workflows.Request) (workflows.Workflow, error) {
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, Name: r.Name, Definition: r.Definition, BuiltIn: r.BuiltIn,
		Version: 1, Enabled: true,
	}
	s.list = append(s.list, w)
	return w, s.err
}

func (s *shelf) Update(_ context.Context, id uuid.UUID, ch workflows.Change) (workflows.Workflow, error) {
	for i, w := range s.list {
		if w.ID == id && w.Version == ch.Version && ch.BuiltIn {
			w.Version, w.Enabled, w.Definition = w.Version+1, *ch.Enabled, ch.Definition
			s.list[i] = w
			return w, nil
		}
	}
	return workflows.Workflow{}, workflows.ErrNotFound
}

// written is the digest of one assistant.
type written uuid.UUID

func (d written) ChannelDigest(_ context.Context, assistant, _ uuid.UUID) (module.ChannelDigest, bool, error) {
	if assistant != uuid.UUID(d) {
		return module.ChannelDigest{}, false, nil
	}
	return module.ChannelDigest{Text: "We ship on Friday.", WrittenAt: time.Now()}, true, nil
}

// A channel has one upkeep: setting it again writes its next version and
// turns it on, and leaves the channel's other workflows.
func TestAChannelHasOneUpkeep(t *testing.T) {
	channel, first, second := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	other := workflows.Workflow{ID: uuid.NewV7(), Name: "Standup", Version: 1}
	store := &shelf{list: []workflows.Workflow{other}}
	s := New(store, written(second))
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7()})
	if _, agent, found, err := s.Digest(ctx, channel); err != nil || found || agent != (uuid.UUID{}) {
		t.Fatalf("without one: %v %v %v", agent, found, err)
	}
	w, err := s.Set(t.Context(), Settings{ChannelID: channel, AgentID: first, QuietMinutes: 20})
	if err != nil || w.BuiltIn != workflows.BuiltInUpkeep || w.ChannelID != channel || w.Scope != workflows.ScopeChannel {
		t.Fatalf("%+v %v", w, err)
	}
	var def struct {
		Trigger map[string]any `json:"trigger"`
	}
	err = json.Unmarshal(w.Definition, &def)
	if err != nil || len(def.Trigger) != 2 || def.Trigger["kind"] != "quiet" || def.Trigger["quietMinutes"] != 20.0 {
		t.Errorf("trigger %v %v", def.Trigger, err)
	}
	if _, agent, found, err := s.Digest(ctx, channel); err != nil || found || agent != first {
		t.Errorf("before a run: %v %v %v", agent, found, err)
	}
	store.list[1].Enabled = false
	next, err := s.Set(t.Context(), Settings{ChannelID: channel, AgentID: second})
	if err != nil || next.ID != w.ID || next.Version != 2 || !next.Enabled || len(store.list) != 2 {
		t.Errorf("again: %+v %v", next, err)
	}
	d, agent, found, err := s.Digest(ctx, channel)
	if err != nil || !found || agent != second || d.Text == "" {
		t.Errorf("digest: %+v %v %v %v", d, agent, found, err)
	}
}

// A channel's workflow of the same name leaves the upkeep a numbered one,
// and of two people who switch it on at once the second changes the
// first's.
func TestATakenNameDoesNotStopTheUpkeep(t *testing.T) {
	channel := uuid.NewV7()
	in := Settings{ChannelID: channel, AgentID: uuid.NewV7()}
	store := &taken{list: []workflows.Workflow{{ID: uuid.NewV7(), ChannelID: channel, Name: name, Version: 1}}}
	w, err := New(store, written{}).Set(t.Context(), in)
	if err != nil || w.Name != name+" (2)" || w.BuiltIn != workflows.BuiltInUpkeep {
		t.Errorf("beside another workflow: %+v %v", w, err)
	}
	theirs := workflows.Workflow{ID: uuid.NewV7(), ChannelID: channel, Name: name, BuiltIn: workflows.BuiltInUpkeep, Version: 1}
	store = &taken{meanwhile: &theirs}
	w, err = New(store, written{}).Set(t.Context(), in)
	if err != nil || w.ID != theirs.ID || w.Version != 2 || len(store.list) != 1 {
		t.Errorf("at the same moment: %+v %v, stored %+v", w, err, store.list)
	}
}

// A digest tells what messages said: a key that reads workflows alone gets
// none.
func TestAKeyWithoutChatsScopeReadsNoDigest(t *testing.T) {
	s := New(&shelf{}, written{})
	keyed := func(scopes ...string) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Scopes: scopes})
	}
	_, _, _, err := s.Digest(keyed("workflow:read"), uuid.NewV7())
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("without chat:read: %v", err)
	}
	_, _, _, err = s.Digest(keyed("workflow:read", identity.ScopeChatRead), uuid.NewV7())
	if err != nil {
		t.Errorf("with it: %v", err)
	}
}

// A problem of the definition names the request's field.
func TestAProblemNamesTheRequestsField(t *testing.T) {
	s := New(failing{&shelf{}}, written{})
	_, err := s.Set(t.Context(), Settings{ChannelID: uuid.NewV7(), AgentID: uuid.NewV7()})
	invalid, ok := errors.AsType[*workflows.Invalid](err)
	if !ok || len(invalid.Problems) != 2 || invalid.Problems[0].Path != "/agentId" || invalid.Problems[1].Path != "/maxWaitMinutes" {
		t.Errorf("%v", err)
	}
}

// failing refuses to create a workflow.
type failing struct{ *shelf }

func (failing) Create(context.Context, workflows.Request) (workflows.Workflow, error) {
	return workflows.Workflow{}, &workflows.Invalid{Problems: []workflows.Problem{
		{Path: "/definition/steps/0/agentId"}, {Path: "/definition/trigger/maxWaitMinutes"},
	}}
}
