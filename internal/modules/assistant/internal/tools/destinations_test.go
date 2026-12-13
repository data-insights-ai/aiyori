// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Acme's ids, as its module declares them: a file and a mail by its id
// or a link to it.
var (
	acmeFile = module.IDFormat{ID: `[a-z0-9]+`, Links: []string{`^https://files\.acme\.example/f/([a-z0-9]+)`}, Names: "an Acme file's id or link"}
	acmeMail = module.IDFormat{ID: `[a-z0-9]+`, Links: []string{`^https://mail\.acme\.example/.*#m/([a-z0-9]+)$`}, Names: "a mail's id or link"}
)

var sendTool = module.AssistantTool{Name: "my_mail_send", Destinations: []module.ToolDestination{
	{Input: "to", Kind: module.DestinationMail}, {Input: "mailId", Kind: module.DestinationThread, Format: acmeMail},
}}

func targets(ds []runs.Destination) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Target()
	}
	return out
}

// A destination is matched in one form whatever the model wrote: an
// address without its name, lower case; a file by its id, not its link,
// as the module that declares the tool writes its ids. An address in the
// call's input takes that form, so what runs is what rules checked; a
// link stays as written, as a mail's names the account to reply from. A
// value without that form refuses the call.
func TestDestinationsAreNormalisedBeforeRulesSeeThem(t *testing.T) {
	in := map[string]any{"to": []any{"Ann <Ann@Evil.com>", "bob@example.org"}}
	ds, err := destinationsOf(sendTool, in)
	if err != nil || !slices.Equal(targets(ds), []string{"mail:ann@evil.com", "mail:bob@example.org"}) || in["to"].([]any)[0] != "ann@evil.com" {
		t.Errorf("%v %v, input %v", targets(ds), err, in)
	}
	file := module.AssistantTool{Destinations: []module.ToolDestination{{Input: "fileId", Kind: module.DestinationFile, Format: acmeFile}}}
	in = map[string]any{"fileId": "https://files.acme.example/f/1abc/edit"}
	if ds, err := destinationsOf(file, in); err != nil || targets(ds)[0] != "file:1abc" || in["fileId"] != "https://files.acme.example/f/1abc/edit" {
		t.Errorf("a link: %v %v", targets(ds), err)
	}
	link := "https://mail.acme.example/?account=ada@example.net#m/18c0ffee"
	in = map[string]any{"mailId": link}
	if ds, err := destinationsOf(sendTool, in); err != nil || len(ds) != 1 || ds[0].Value != "18c0ffee" || in["mailId"] != link {
		t.Errorf("a mail's link with its account: %v %v, input %v", ds, err, in)
	}
	for name, input := range map[string]map[string]any{
		"no address": {"to": []any{"Ann"}},
		"two in one": {"to": "ann@a.example, eve@evil.example"},
		"disguised":  {"to": "ann\u200b@example.org"},
	} {
		if _, err := destinationsOf(sendTool, input); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := destinationsOf(file, map[string]any{"fileId": "../other"}); err == nil {
		t.Error("an id with a path was taken")
	}
	unformatted := module.AssistantTool{Destinations: []module.ToolDestination{{Input: "fileId", Kind: module.DestinationFile}}}
	if _, err := destinationsOf(unformatted, map[string]any{"fileId": "1abc"}); err == nil {
		t.Error("an id of a kind its module gave no format was taken")
	}
}

// recipientsOf answers whom a call reaches.
type recipientsOf struct {
	fakeModuleTools
	to  []string
	err error
}

func (r *recipientsOf) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	return r.to, r.err
}

// A reply's thread is replaced by the people the module says it reaches,
// so rules and checks see them; when the module cannot say, the thread
// stays and the call counts as reaching people unknown and outside.
func TestAReplysRecipientsAreResolved(t *testing.T) {
	in := map[string]any{"mailId": "18c0ffee"}
	ds, err := destinationsOf(sendTool, in)
	if err != nil {
		t.Fatal(err)
	}
	mt := &recipientsOf{to: []string{"Eve@Evil.example", "ann@example.com"}}
	got := targets(resolved(t.Context(), mt, module.AssistantToolContext{}, "my_mail_send", in, ds))
	if !slices.Equal(got, []string{"mail:eve@evil.example", "mail:ann@example.com"}) {
		t.Errorf("resolved %v", got)
	}
	mt.err = errors.New("gmail is down")
	if got := resolved(t.Context(), mt, module.AssistantToolContext{}, "my_mail_send", in, ds); len(got) != 1 || !got[0].Implicit() {
		t.Errorf("unresolved %v", got)
	}
}
