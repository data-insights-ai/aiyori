// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const (
	webhook  = `{"kind":"webhook"}`
	hookURL  = "https://erp.example.org/tickets"
	callStep = `{"id":"c","kind":"call","url":"` + hookURL + `","fields":{"ticket":"{{trigger.body.ticket}}","from":"aiyori"}}`
)

// A webhook's body fields and a call's answer fields are texts later
// steps read, whatever their names; the call's URL is a target.
func TestAWebhookAndACallGiveTextsAndNameTheirURL(t *testing.T) {
	got := definition.Check([]byte(def(webhook, callStep,
		`{"id":"p","kind":"post","text":"{{trigger.body}} {{steps.c.status}} {{steps.c.answer}} {{steps.c.answer.id}}"}`)))
	if len(got.Problems) != 0 {
		t.Fatalf("problems: %+v", got.Problems)
	}
	if len(got.URLs) != 1 || got.URLs[0] != (definition.URL{Path: "/steps/0/url", URL: hookURL}) {
		t.Errorf("URLs %+v", got.URLs)
	}
}

func TestACallAndAPostKeepTheirRules(t *testing.T) {
	cases := map[string]struct{ def, path string }{
		"a URL from data":       {def(webhook, `{"id":"c","kind":"call","url":"{{trigger.body.url}}","fields":{"a":"b"}}`), "/steps/0/url"},
		"a URL with a user":     {def(webhook, `{"id":"c","kind":"call","url":"https://u:p@x.example","fields":{"a":"b"}}`), "/steps/0/url"},
		"ftp":                   {def(webhook, `{"id":"c","kind":"call","url":"ftp://x.example","fields":{"a":"b"}}`), "/steps/0/url"},
		"no fields":             {def(webhook, `{"id":"c","kind":"call","url":"`+hookURL+`"}`), "/steps/0/fields"},
		"an odd field name":     {def(webhook, `{"id":"c","kind":"call","url":"`+hookURL+`","fields":{"a b":"c"}}`), "/steps/0/fields/a b"},
		"a nested answer":       {def(webhook, callStep, `{"id":"p","kind":"post","text":"{{steps.c.answer.a.b}}"}`), "/steps/1/text"},
		"an event of a webhook": {def(webhook, `{"id":"c","kind":"call","url":"`+hookURL+`","body":"event"}`), "/steps/0/body"},
		"fields beside the event": {
			def(`{"kind":"command","command":"ticket"}`, `{"id":"c","kind":"call","url":"`+hookURL+`","body":"event","fields":{"a":"b"}}`),
			"/steps/0/fields",
		},
		"a webhook message without a webhook": {def(member, `{"id":"p","kind":"post","message":"webhook"}`), "/steps/0/message"},
		"text beside the webhook message":     {def(webhook, `{"id":"p","kind":"post","message":"webhook","text":"x"}`), "/steps/0/text"},
		"a post without text":                 {def(webhook, `{"id":"p","kind":"post"}`), "/steps/0/text"},
		"an action URL for a text": {
			def(webhook, `{"id":"p","kind":"post","text":"x","actionUrl":"`+hookURL+`"}`), "/steps/0/actionUrl",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := definition.Check([]byte(c.def))
			if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return p.Path == c.path }) {
				t.Errorf("problems %+v, want one at %s", got.Problems, c.path)
			}
		})
	}
}

func TestACommandsEventAndAWebhooksMessageHold(t *testing.T) {
	for _, d := range []string{
		def(`{"kind":"command","command":"ticket"}`, `{"id":"c","kind":"call","url":"`+hookURL+`","body":"event"}`),
		def(`{"kind":"message"}`, `{"id":"c","kind":"call","url":"http://erp.internal:8080/","body":"event"}`),
		def(webhook, `{"id":"p","kind":"post","message":"webhook","actionUrl":"`+hookURL+`"}`),
	} {
		if got := definition.Check([]byte(d)); len(got.Problems) != 0 {
			t.Errorf("%s: %+v", d, got.Problems)
		}
	}
}

func TestAnObjectsFieldsAreTextsUnderItsPrefix(t *testing.T) {
	got := definition.OpenValues("trigger.body", []byte(`{"ticket":"42","n":7,"nested":{"a":1},"odd name":"x"}`))
	want := map[string]string{
		"trigger.body":        `{"ticket":"42","n":7,"nested":{"a":1},"odd name":"x"}`,
		"trigger.body.ticket": "42", "trigger.body.n": "7", "trigger.body.nested": `{"a":1}`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// Outside text a run's data cannot hold (a NUL, invalid UTF-8) is made
// storable instead of failing the run.
func TestOutsideTextIsKeptAsARunCanStoreIt(t *testing.T) {
	got := definition.OpenValues("steps.c.answer", []byte("{\"a\":\"x\\u0000y\"}\xff"))
	if got["steps.c.answer"] != "{\"a\":\"x\\u0000y\"}�" {
		t.Errorf("whole %q", got["steps.c.answer"])
	}
	got = definition.OpenValues("trigger.body", []byte(`{"a":"x\u0000y"}`))
	if got["trigger.body.a"] != "xy" {
		t.Errorf("field %q", got["trigger.body.a"])
	}
}
