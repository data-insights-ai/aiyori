// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls_test

import (
	"errors"
	"fmt"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
)

// A key that may run commands but not create calls neither sees nor runs
// /meet: the command runs under the integrations tag.
func TestAKeyWithoutTheMeetingsScopeMayNotMeet(t *testing.T) {
	s := newSetup(t)
	s.connect()
	commands := calls.NewCommands(s.calls)
	at := s.at()
	at.Caller.KeyID, at.Caller.Scopes = uuid.NewV7(), []string{identity.ScopeIntegrationsWrite}
	if list, err := commands.Commands(s.person, at); err != nil || len(list) != 0 {
		t.Errorf("menu %+v %v", list, err)
	}
	if _, _, err := commands.Run(s.person, at, module.SlashRun{Name: "meet"}); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("run: %v", err)
	}
	at.Caller.Scopes = append(at.Caller.Scopes, identity.ScopeMeetingsWrite)
	if list, _ := commands.Commands(s.person, at); len(list) != 1 {
		t.Errorf("with meetings:write: %+v", list)
	}
	if len(s.tool.Calls()) != 0 {
		t.Error("a call was made")
	}
}

// Only a member of a conversation that takes new messages starts a call
// there, in a thread of it, and that is checked before Google is asked.
func TestACallNeedsAPlaceThatTakesIt(t *testing.T) {
	s := newSetup(t)
	s.connect()
	other := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	open, err := s.chats.CreateChannel(other, channels.NewChannel{Name: "elsewhere", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.calls.CreateCall(s.person, open.ID, calls.CallInput{}); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("not a member: %v", err)
	}
	elsewhere, err := s.chats.Post(other, open.ID, chat.NewMessage{Markdown: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{ThreadRootID: elsewhere.ID}); err == nil {
		t.Error("a thread of another conversation")
	}
	if _, err := s.chats.UpdateChannel(s.person, s.channel.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !errors.Is(err, meetings.ErrConflict) || meetings.IsNotConnected(err) {
		t.Errorf("archived: %v", err)
	}
	if len(s.tool.Calls()) != 0 {
		t.Errorf("Google was asked: %+v", s.tool.Calls())
	}
}

// Google's policy refusing the call says why and keeps the connection;
// a refused grant asks the person to connect again.
func TestAPolicySaysWhyAndARefusalAsksToConnect(t *testing.T) {
	s := newSetup(t)
	c := s.connect()
	s.tool.CallError = fmt.Errorf("%w: Meet is off", meetings.ErrUnavailable)
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !errors.Is(err, meetings.ErrUnavailable) || meetings.IsNotConnected(err) {
		t.Errorf("policy: %v", err)
	}
	s.tool.CallError = nil
	s.kept.Refuse(c)
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !meetings.IsNotConnected(err) {
		t.Fatalf("refused: %v", err)
	}
}
