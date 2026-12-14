// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A command's bearer token goes with each call; only an admin, who sets
// its URL, sets it, and a new URL needs it again.
func TestACommandsBearerTokenGoesWithEachCall(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 200}, nil }
	admin, _ := h.Admin()
	key := "cmd-key"
	cmd, err := h.Commands.CreateCommand(admin, integrations.NewCommand{
		Name: "deploy", Description: "Deploy", URL: "https://cmd.example.org/deploy", Visibility: module.SlashPrivate, BearerToken: &key,
	})
	if err != nil || cmd.Bearer == nil {
		t.Fatalf("create: %+v, %v", cmd, err)
	}
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	_, err = h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	reqs := h.Sender.Requests()
	if len(reqs) != 1 || reqs[0].Headers["Authorization"] != "Bearer cmd-key" || reqs[0].Headers[egress.HeaderSignature] == "" {
		t.Errorf("requests %+v", reqs)
	}
	none := ""
	_, err = h.Commands.UpdateCommand(alice, cmd.ID, integrations.CommandChange{BearerToken: &none})
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member removed the token: %v", err)
	}
	moved := "https://cmd2.example.org/deploy"
	_, err = h.Commands.UpdateCommand(admin, cmd.ID, integrations.CommandChange{URL: &moved})
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("a new URL without the token: %v", err)
	}
}
