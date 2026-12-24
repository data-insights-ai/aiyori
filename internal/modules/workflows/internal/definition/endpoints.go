// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// A call's URL and an answer's action URL are targets: written in the
// definition, never filled by data (docs/explanation/workflows.md, "Data fills text, never
// targets"). Whether the host may be reached is the module's to check
// against the workspace's internal hosts (Checked.URLs).

// The bounds of a call.
const (
	maxURL        = 2048
	maxFieldName  = 64
	maxFieldValue = 2000
)

// url is an absolute http or https URL with a host, without user
// information and without a reference.
func (c *checker) url(path string, v any) {
	s, _ := v.(string)
	u, err := url.Parse(s)
	if err != nil || s == "" || len(s) > maxURL || strings.Contains(s, "{{") || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || u.User != nil {
		c.add(path, CodeURL, Params{"max": maxURL})
		return
	}
	c.out.URLs = append(c.out.URLs, URL{Path: path, URL: s})
}

// pairs is an object of names and texts: a call's body, each value a
// text whose references name values the step reads.
func (c *checker) pairs(path string, v any, limit int, scope scope) {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 || len(m) > limit {
		c.add(path, CodeFields, Params{"max": limit})
		return
	}
	for name, value := range m {
		if !openName.MatchString(name) || utf8.RuneCountInString(name) > maxFieldName {
			c.add(path+"/"+name, CodeFieldName, nil)
			continue
		}
		c.text(path+"/"+name, value, maxFieldValue, scope)
	}
}

// checkCall sends the trigger's event only where the trigger has one in
// today's payloads (a message, a command), and fields only with a body
// of fields.
func checkCall(n node, c *checker) {
	_, fields := n.fields["fields"]
	if n.fields["body"] != "event" {
		if !fields {
			c.add(n.path+"/fields", CodeNeeded, nil)
		}
		return
	}
	if fields {
		c.add(n.path+"/fields", CodeFieldsWithEvent, nil)
	}
	if c.triggerKind != "message" && c.triggerKind != "command" {
		c.add(n.path+"/body", CodeEventTrigger, nil)
	}
}

// checkPost posts the step's text, or the message a webhook trigger's
// body describes; only that message carries buttons whose answers go to
// an action URL.
func checkPost(n node, c *checker) {
	_, text := n.fields["text"]
	_, action := n.fields["actionUrl"]
	webhook := n.fields["message"] == "webhook"
	switch {
	case webhook && c.triggerKind != "webhook":
		c.add(n.path+"/message", CodeWebhookTrigger, nil)
	case webhook && text:
		c.add(n.path+"/text", CodeTextOrWebhook, nil)
	case !webhook && !text:
		c.add(n.path+"/text", CodeNeeded, nil)
	}
	if action && !webhook {
		c.add(n.path+"/actionUrl", CodeActionWithWebhook, nil)
	}
	checkPostButtons(n, c)
	checkAnswer(n, c)
}
