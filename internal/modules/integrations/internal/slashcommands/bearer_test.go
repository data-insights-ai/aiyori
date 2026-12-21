// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A command's bearer token goes with each call, beside the signature.
func TestACommandsBearerTokenGoesWithEachCall(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 200}, nil }
	admin, _ := h.Admin()
	key := "cmd-key"
	h.Command(admin, integrationstest.NewCommand{
		Name: "deploy", Description: "Deploy", URL: "https://cmd.example.org/deploy", Visibility: module.SlashPrivate, BearerToken: &key,
	})
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	_, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	reqs := h.Sender.Requests()
	if len(reqs) != 1 || reqs[0].Headers["Authorization"] != "Bearer cmd-key" || reqs[0].Headers[egress.HeaderSignature] == "" {
		t.Errorf("requests %+v", reqs)
	}
}
