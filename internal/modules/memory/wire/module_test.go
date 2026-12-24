// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// core is a core of fakes with the reminders module's service, which the
// module needs.
func core(t *testing.T) module.Core {
	c := moduletest.Core(t)
	c.Needed = map[string]any{reminders.ModuleName: reminders.NewService(reminderstest.NewStore(time.Now), nil, nil)}
	chats := chattest.NewStore()
	c.ChatParts.Records = records.New(chat.NewService(chats, chattest.Accounts{}, membackend.New()), chats)
	return c
}

// The module answers its operations, declares its personal data and
// offers its service, in the api and in the work role.
func TestTheModuleOffersItsServiceInBothRoles(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(core(t))
	if _, ok := p.Offers.(*memory.Service); err != nil || !ok || p.API == nil || !p.Personal.Keeps() || p.Texts == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
	w, err := m.Work(&module.Env{})(core(t))
	if _, ok := w.Offers.(*memory.Service); err != nil || !ok || w.Texts == nil {
		t.Errorf("works %+v, %v", w, err)
	}
}

// The decision on a workflow's proposal is the module's event for the
// modules alone, which the workflows module hears.
func TestTheModuleEmitsADecisionForTheModules(t *testing.T) {
	p, err := wire.On(func(module.Core) memory.Store { return memorytest.NewStore() }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Emits[module.CoreEvent(memory.EntryDecided)]; got != identity.ServerTopic {
		t.Errorf("emits %v; want channel-entry.decided on the server topic", p.Emits)
	}
}

// The module hears a closed poll, whose decision the record keeps
// (record.Service.PollClosed), with no other module built.
func TestTheModuleHearsAClosedPoll(t *testing.T) {
	p, err := wire.On(func(module.Core) memory.Store { return memorytest.NewStore() }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.Hears[module.CoreEvent(chat.PollClosed)] == nil {
		t.Errorf("hears %v; want poll.closed", slices.Collect(maps.Keys(p.Hears)))
	}
}

// A deleted message takes its proposals, heard as message.deleted; hearing
// it again changes nothing.
func TestTheModuleForgetsADeletedMessage(t *testing.T) {
	store := memorytest.NewStore()
	message := uuid.NewV7()
	proposal := memory.Entry{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Kind: memory.KindDecision, State: memory.StateProposed,
		Text: "Ship on Friday", MessageID: message, MessageAt: time.Now(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.InsertEntry(t.Context(), proposal); err != nil {
		t.Fatal(err)
	}
	p, err := wire.On(func(module.Core) memory.Store { return store }).Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	hear := p.Hears[module.CoreEvent(chat.MessageDeleted)]
	payload := []byte(`{"channelId":"` + proposal.ChannelID.String() + `","messageId":"` + message.String() + `"}`)
	for range 2 {
		if err := hear(t.Context(), payload); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Entry(t.Context(), proposal.ID); err == nil {
		t.Error("the proposal of a deleted message stays")
	}
}
