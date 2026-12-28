// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// core is a test core that offers the modules the workflows need.
func core(t *testing.T) module.Core {
	c := moduletest.Core(t)
	c.Needed = map[string]any{
		connectors.ModuleName:   connectors.NewService(connectors.Ports{States: oauth2.NewMemoryStateStore()}),
		documents.ModuleName:    documents.NewService(documentstest.NewStore(), nil, nil, nil),
		memory.ModuleName:       memory.NewService(memorytest.NewStore(), nil, nil, nil),
		reminders.ModuleName:    reminders.NewService(reminderstest.NewStore(time.Now), nil, nil),
		integrations.ModuleName: integrationsOf(t),
		datasets.ModuleName:     datasets.NewService(datasetstest.NewStore(), nil, nil, nil),
		invocations.ModuleName:  invocations.NewService(invocations.Ports{Store: invocationstest.NewStore()}),
	}
	return c
}

// integrationsOf is the integrations module's service on its fakes.
func integrationsOf(t *testing.T) *integrations.Service {
	t.Helper()
	s, err := integrations.NewService(integrations.Deps{
		Store: integrationstest.NewStore(), Hosts: integrationstest.Hosts{}, Sealer: integrationstest.NewSealer(),
		SecretOf: func([]byte) string { return "secret" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The module answers its operations and its workflows' slash commands,
// and keeps a person's workflows, which it pauses before chat erases the
// person.
func TestTheModuleAnswersItsOperationsAndKeepsWhatAPersonOwns(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(core(t))
	if err != nil || p.API == nil || p.SlashCommands == nil || !p.Personal.Keeps() || p.Personal.Stage != module.StageActing {
		t.Errorf("provides %+v, %v", p, err)
	}
}

// wakes is a store that records the steps it is asked to wake, by their
// effect id.
type wakes struct {
	*workflowstest.Store
	woken []uuid.UUID
}

func (w *wakes) WakeStep(ctx context.Context, effectID uuid.UUID, now time.Time) (bool, error) {
	w.woken = append(w.woken, effectID)
	return w.Store.WakeStep(ctx, effectID, now)
}

// What a waiting step waits for reaches the engine, which wakes the step
// by its message, the step's effect id: a decision on a record step's
// proposal (memory's event), a poll step's poll that closed (chat's).
func TestTheModuleHearsWhatAWaitingStepWaitsFor(t *testing.T) {
	for event, other := range map[string]string{
		memory.EntryDecided:     `"entryId":"` + uuid.NewV7().String() + `"`,
		string(chat.PollClosed): `"channelId":"` + uuid.NewV7().String() + `"`,
	} {
		store := &wakes{Store: &workflowstest.Store{}}
		m := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store })
		p, err := m.Configure(&module.Env{})(core(t))
		if err != nil {
			t.Fatal(err)
		}
		hear := p.Hears[module.CoreEvent(event)]
		if hear == nil {
			t.Fatalf("the module does not hear %s", event)
		}
		message := uuid.NewV7()
		err = hear(t.Context(), []byte(`{"type":"`+event+`",`+other+`,"messageId":"`+message.String()+`"}`))
		if err != nil || len(store.woken) != 1 || store.woken[0] != message {
			t.Errorf("%s: %v, woken %v; want the step of message %v", event, err, store.woken, message)
		}
	}
}

// A connector's call that settled wakes the step that waits for it, by
// the call's id, the step's effect id.
func TestTheModuleHearsASettledConnectorCall(t *testing.T) {
	store := &wakes{Store: &workflowstest.Store{}}
	m := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store })
	p, err := m.Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	call := uuid.NewV7()
	payload, err := connectors.CallSettledPayload(call)
	if err != nil {
		t.Fatal(err)
	}
	err = p.Hears[connectors.CallSettled](t.Context(), payload)
	if err != nil || len(store.woken) != 1 || store.woken[0] != call {
		t.Errorf("%v, woken %v; want the step of call %v", err, store.woken, call)
	}
}

// A deleted message reaches the engine, which ends a poll step whose poll
// it was (runs' tests).
func TestTheModuleHearsADeletedMessage(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.Hears[module.CoreEvent(chat.MessageDeleted)] == nil {
		t.Error("the module does not hear message.deleted")
	}
}

// joins records the channels whose workspace workflows the engine looked
// up.
type joins struct {
	*workflowstest.Store
	asked []uuid.UUID
}

func (j *joins) JoinedIn(ctx context.Context, channelID uuid.UUID) ([]workflows.Workflow, error) {
	j.asked = append(j.asked, channelID)
	return j.Store.JoinedIn(ctx, channelID)
}

// A label put on or taken off a channel, or a channel archived (chat's
// channel.updated), reaches the engine, which looks for the workspace
// workflows' accounts there.
func TestTheModuleHearsAChannelsLabelsAndArchiving(t *testing.T) {
	for _, event := range []chat.EventType{chat.ChannelLabelsChanged, chat.ChannelUpdated} {
		store := &joins{Store: &workflowstest.Store{}}
		m := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store })
		p, err := m.Configure(&module.Env{})(core(t))
		if err != nil {
			t.Fatal(err)
		}
		hear := p.Hears[module.CoreEvent(event)]
		if hear == nil {
			t.Errorf("the module does not hear %s", event)
			continue
		}
		channel := uuid.NewV7()
		err = hear(t.Context(), []byte(`{"type":"`+string(event)+`","channelId":"`+channel.String()+`"}`))
		if err != nil || !slices.Equal(store.asked, []uuid.UUID{channel}) {
			t.Errorf("%s: %v, asked %v; want %v", event, err, store.asked, channel)
		}
	}
}

// Without a module its steps need, the module does not start.
func TestTheModuleNeedsTheModulesItsStepsUse(t *testing.T) {
	m := wire.Module()
	if len(m.Needs) == 0 {
		t.Fatal("the module needs nothing")
	}
	_, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err == nil || !strings.Contains(err.Error(), "Module.Needs") {
		t.Errorf("built without them: %v", err)
	}
}

// A label put on or taken off a channel tells every composer's menu, as
// a workspace workflow's command comes or goes there; without such a
// workflow the menus hear nothing.
func TestALabelChangeTellsTheMenusOfAWorkspaceCommand(t *testing.T) {
	store := &workflowstest.Store{}
	p, err := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	hear := p.Hears[module.CoreEvent(chat.ChannelLabelsChanged)]
	payload := []byte(`{"type":"channel_labels.changed","channelId":"` + uuid.NewV7().String() + `"}`)
	err = hear(t.Context(), payload)
	if err != nil || slices.ContainsFunc(store.Events(), func(e workflows.Event) bool { return e.Commands }) {
		t.Fatalf("without a command: %v %+v", err, store.Events())
	}
	triage := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), Name: "Triage", Enabled: true, Version: 1,
		Definition: []byte(`{"trigger":{"kind":"command","command":"triage"},"steps":[{"id":"a","kind":"post","text":"Triage"}]}`),
	}
	if err := store.Insert(t.Context(), triage, 10, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	err = hear(t.Context(), payload)
	if err != nil || !slices.ContainsFunc(store.Events(), func(e workflows.Event) bool { return e.Commands }) {
		t.Errorf("with a command: %v %+v", err, store.Events())
	}
}

// An entry's change, memory's event, reaches the engine, which looks for
// the recordChanged triggers of its channel.
func TestTheModuleHearsAnEntrysChange(t *testing.T) {
	store := &joins{Store: &workflowstest.Store{}}
	p, err := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	hear := p.Hears[module.CoreEvent(memory.EntriesChanged)]
	if hear == nil {
		t.Fatal("the module does not hear channel-entries.changed")
	}
	payload := `{"type":"channel-entries.changed","channelId":"` + uuid.NewV7().String() + `","entryId":"` + uuid.NewV7().String() + `","change":"done"}`
	err = hear(t.Context(), []byte(payload))
	if err != nil {
		t.Error(err)
	}
	err = hear(t.Context(), []byte(`{"channelId":1}`))
	if err == nil {
		t.Error("a payload that is no event was heard")
	}
}

// A version of a document kept, the documents module's event, reaches the
// engine as well.
func TestTheModuleHearsADocumentsVersion(t *testing.T) {
	store := &joins{Store: &workflowstest.Store{}}
	p, err := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	hear := p.Hears[documents.DocumentSaved]
	if hear == nil {
		t.Fatal("the module does not hear document.saved")
	}
	saved := documents.Event{
		ChannelID: uuid.NewV7(), DocumentID: uuid.NewV7(), Version: 3,
		Causes: &documents.Causes{RunDepth: new(1), WorkflowID: uuid.NewV7()},
	}
	payload, err := saved.Payload()
	if err != nil {
		t.Fatal(err)
	}
	err = hear(t.Context(), payload)
	if err != nil {
		t.Error(err)
	}
	err = hear(t.Context(), []byte(`{"channelId":1}`))
	if err == nil {
		t.Error("a payload that is no event was heard")
	}
}

// owners records whose workflows the engine looked up.
type owners struct {
	*workflowstest.Store
	asked []uuid.UUID
}

func (o *owners) OwnedBy(ctx context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	o.asked = append(o.asked, userID)
	return o.Store.OwnedBy(ctx, userID)
}

// An account disabled (identity's event) and a member gone from a channel
// (chat's) reach the engine, which looks for the workflows they own.
func TestTheModuleHearsThatAnOwnerIsLost(t *testing.T) {
	store := &owners{Store: &workflowstest.Store{}}
	p, err := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return store }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	person := uuid.NewV7()
	for _, event := range []module.CoreEvent{module.CoreEvent(identity.AccountDisabled), module.CoreEvent(chat.MemberRemoved)} {
		hear := p.Hears[event]
		if hear == nil {
			t.Fatalf("the module does not hear %s", event)
		}
		err := hear(t.Context(), []byte(`{"channelId":"`+uuid.NewV7().String()+`","userId":"`+person.String()+`"}`))
		if err != nil {
			t.Errorf("%s: %v", event, err)
		}
	}
	if !slices.Equal(store.asked, []uuid.UUID{person, person}) {
		t.Errorf("asked %v", store.asked)
	}
}
