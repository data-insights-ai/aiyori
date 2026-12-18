// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

func names(list []module.SlashCommand) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Name
	}
	return out
}

func command(h *integrationstest.Harness, ctx context.Context, name string, v module.SlashVisibility) integrations.Issued {
	h.T.Helper()
	c, err := h.Commands.CreateCommand(ctx, integrations.NewCommand{
		Name: name, Description: "Run " + name, ArgumentHint: "<what>", URL: "https://cmd.example.org/" + name, Visibility: v,
	})
	if err != nil {
		h.T.Fatalf("create command: %v", err)
	}
	return c
}

func TestTheMenuListsBuiltinsThenIntegrationsThenOtherSourcesForWhatTheCallerMayUse(t *testing.T) {
	h := integrationstest.NewHarness(t, integrations.WithCommandSources(func() []module.SlashCommands { return []module.SlashCommands{assistantSource{}} }))
	admin, _ := h.Admin()
	command(h, admin, "deploy", module.SlashPublic)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Parts.AddMember(alice, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	owner, err := h.Commands.Commands(alice, c.ID)
	if err != nil || !slices.Equal(names(owner), []string{"me", "poll", "remind", "shrug", "topic", "deploy", "ask"}) {
		t.Errorf("owner's menu %v, %v", names(owner), err)
	}
	member, _ := h.Commands.Commands(bob, c.ID)
	if !slices.Equal(names(member), []string{"me", "poll", "remind", "shrug", "deploy", "ask"}) {
		t.Errorf("member's menu %v", names(member))
	}
	outsider, _ := h.Member()
	if _, err := h.Commands.Commands(outsider, c.ID); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a reader who is no member: %v", err)
	}
}

// assistantSource stands in for the assistants' commands; its "shrug" loses to
// the built-in one.
type assistantSource struct{}

func (assistantSource) Commands(context.Context, module.SlashContext) ([]module.SlashCommand, error) {
	return []module.SlashCommand{{Name: "ask", Source: module.SlashAssistant}, {Name: "shrug", Source: module.SlashAssistant}}, nil
}

func (assistantSource) Names(context.Context) ([]string, error) { return []string{"ask", "shrug"}, nil }

func (assistantSource) Run(_ context.Context, _ module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	return module.SlashResult{Visibility: module.SlashPrivate, Markdown: "42"}, run.Name == "ask", nil
}

func TestBuiltinCommandsPostAndSetTheTopic(t *testing.T) {
	h := integrationstest.NewHarness(t, integrations.WithCommandSources(func() []module.SlashCommands { return []module.SlashCommands{assistantSource{}} }))
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	r, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "/shrug", Arguments: "no idea"})
	if err != nil || r.Visibility != module.SlashPublic {
		t.Fatal(r, err)
	}
	if m := h.Messages(alice, c.ID)[0]; m.ID != r.MessageID || m.AuthorID != aliceID || m.Markdown != `no idea ¯\\\_(ツ)\_/¯` {
		t.Errorf("shrug %+v", m)
	}
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "topic", Arguments: "Releases"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Chats.Channel(alice, c.ID); got.Topic != "Releases" {
		t.Errorf("topic %q", got.Topic)
	}
	if r, _ := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "ask"}); r.Markdown != "42" {
		t.Errorf("another source's command %+v", r)
	}
	// The composer sets a reminder through the reminders module's API; here it is refused.
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "remind", Arguments: "me tea in 5 min"}); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("/remind: %v", err)
	}
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "nope"}); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("an unknown command: %v", err)
	}
}

// /poll posts a poll with chat's defaults, in the thread it is typed in;
// fewer than two options or more than the workspace's most answer with
// the usage, as invalid arguments.
func TestPollPostsAPollWithTheDefaults(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	root := h.Post(alice, c.ID, "Planning")
	r, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "/poll", Arguments: "Lunch? | Pizza | Sushi", ThreadRootID: root.ID})
	if err != nil || r.Visibility != module.SlashPublic {
		t.Fatal(r, err)
	}
	m, err := h.Parts.Message(alice, r.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if m.AuthorID != aliceID || m.Markdown != "Lunch?" || m.ThreadRootID != root.ID || m.Interaction == nil || m.Interaction.Poll == nil {
		t.Fatalf("poll %+v", m)
	}
	p := m.Interaction.Poll
	if p.Multiple || p.Votes != chat.VotesChangeable || p.Ballot != chat.BallotOpen || len(p.Options) != 2 || p.Options[1].Label != "Sushi" {
		t.Errorf("modes %+v", p)
	}
	many := "Lunch?"
	for i := range 21 {
		many += " | o" + strconv.Itoa(i)
	}
	for _, args := range []string{"Lunch? | Pizza", "Lunch?", many} {
		_, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "poll", Arguments: args})
		if !errors.Is(err, integrations.ErrInvalidInput) || !strings.Contains(err.Error(), "/poll Question | Option | Option") {
			t.Errorf("%q: %v", args, err)
		}
	}
}

// Where only admins create polls, /poll is in an admin's menu and not in
// a member's.
func TestPollIsListedToWhoMayCreatePolls(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Workspace.W.PollCreation = identity.WhoAdmins
	admin, adminID := h.Admin()
	alice, aliceID := h.Member()
	c := h.Channel(admin, "ops", chat.KindPublic)
	if _, err := h.Parts.AddMember(admin, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[uuid.UUID]context.Context{adminID: admin, aliceID: alice} {
		list, err := h.Commands.Commands(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(names(list), "poll"); got != (name == adminID) {
			t.Errorf("%v lists /poll: %v", names(list), got)
		}
	}
	_, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "poll", Arguments: "Lunch? | Pizza | Sushi"})
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member's /poll: %v", err)
	}
}

func TestOnlyAdminsRegisterCommandsUnderFreeNames(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	alice, _ := h.Member()
	in := integrations.NewCommand{Name: "deploy", Description: "Deploy", URL: "https://cmd.example.org/", Visibility: module.SlashPublic}
	if _, err := h.Commands.CreateCommand(alice, in); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	command(h, admin, "deploy", module.SlashPublic)
	if _, err := h.Commands.CreateCommand(admin, in); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a taken name: %v", err)
	}
	in.Name = "remind"
	if _, err := h.Commands.CreateCommand(admin, in); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a built-in's name: %v", err)
	}
	for _, bad := range []integrations.NewCommand{
		{Name: "Has Space", Description: "x", URL: "https://a.example/", Visibility: module.SlashPublic},
		{Name: "ok", Description: "", URL: "https://a.example/", Visibility: module.SlashPublic},
		{Name: "ok", Description: "x", URL: "https://a.example/", Visibility: "loud"},
	} {
		if _, err := h.Commands.CreateCommand(admin, bad); !errors.Is(err, integrations.ErrInvalidInput) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != integrations.CommandsChanged || ev[0].Topic != chat.PublicChannels {
		t.Errorf("events %+v", ev)
	}
}

func TestAPublicCommandAnswersInTheChannelAsItsAccount(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"markdown":"Deploying **prod**"}`)}, nil
	}
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPrivate)
	r, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy", Arguments: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	m := h.Messages(alice, c.ID)[0]
	if r.Visibility != module.SlashPublic || m.ID != r.MessageID || m.AuthorID != cmd.AccountID || m.Markdown != "Deploying **prod**" {
		t.Errorf("result %+v, message %+v", r, m)
	}
	req := h.Sender.Requests()[0]
	if err := egress.Verify(cmd.Secret, req.Body, req.Headers[egress.HeaderTimestamp], req.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("signature: %v", err)
	}
	var payload map[string]any
	_ = json.Unmarshal(req.Body, &payload)
	if payload["command"] != "deploy" || payload["arguments"] != "prod" || payload["userId"] != aliceID.String() {
		t.Errorf("payload %v", payload)
	}
	if log, _ := h.Commands.CommandDeliveries(admin, cmd.ID, uuid.UUID{}, 10); len(log.Items) != 1 || log.Items[0].Status != egress.DeliveryDelivered {
		t.Errorf("log %+v", log.Items)
	}
}

func TestAPrivateCommandAnswersOnlyTheCaller(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"text":"Sunny"}`)}, nil
	}
	admin, _ := h.Admin()
	command(h, admin, "weather", module.SlashPrivate)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	r, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "weather", Arguments: "Vienna"})
	if err != nil || r.Visibility != module.SlashPrivate || r.Markdown != "Sunny" {
		t.Fatalf("result %+v, %v", r, err)
	}
	if len(h.Messages(alice, c.ID)) != 0 {
		t.Error("a private answer was posted")
	}
}

func TestACommandWhoseServiceFailsIsLoggedAndReported(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{}, egress.ErrBlocked
	}
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"}); !errors.Is(err, integrations.ErrUnavailable) {
		t.Errorf("run: %v", err)
	}
	log, _ := h.Commands.CommandDeliveries(admin, cmd.ID, uuid.UUID{}, 10)
	if len(log.Items) != 1 || log.Items[0].Status != egress.DeliveryFailed || log.Items[0].Error != "address refused by the egress rules" {
		t.Errorf("log %+v", log.Items)
	}
}

func TestAdminsChangeAndRemoveCommands(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	private := module.SlashPrivate
	changed, err := h.Commands.UpdateCommand(admin, cmd.ID, integrations.CommandChange{Visibility: &private})
	if err != nil || changed.Visibility != module.SlashPrivate || changed.Description != "Run deploy" {
		t.Fatalf("update %+v, %v", changed, err)
	}
	rotated, err := h.Commands.RotateCommandSecret(admin, cmd.ID)
	if err != nil || rotated.Secret == cmd.Secret {
		t.Fatalf("rotate %v", err)
	}
	if err := h.Commands.DeleteCommand(admin, cmd.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Commands.RegisteredCommands(admin); len(list) != 0 {
		t.Errorf("commands %+v", list)
	}
}

// A command registered under a name another source has, such as an
// enabled workflow's command, is refused: the menu would run the
// integration's from then on and the other never again.
func TestACommandIsNoOtherSourcesName(t *testing.T) {
	h := integrationstest.NewHarness(t, integrations.WithCommandSources(func() []module.SlashCommands { return []module.SlashCommands{assistantSource{}} }))
	admin, _ := h.Admin()
	_, err := h.Commands.CreateCommand(admin, integrations.NewCommand{
		Name: "ask", Description: "Ask", URL: "https://cmd.example.org/ask", Visibility: module.SlashPublic,
	})
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("/ask: %v", err)
	}
	command(h, admin, "deploy", module.SlashPublic)
}
