// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

func workspaceNames() definition.Names {
	return definition.Names{
		People:   []string{"Bob", "Bob Miller", "Will", "Helper of Bob Miller"},
		Channels: map[string]string{"old-project": "0193a5d0-0000-7000-9000-000000000001"}, Address: "https://chat.acme.test:8443/app",
	}
}

// Each way a text names the workspace gives way, and what only looks like
// it stays.
func TestATextOfADraft(t *testing.T) {
	const id = "0193a5d0-0000-7000-9000-0000000000aa"
	for text, want := range map[string]string{
		"Ask {{bob@acme.test}}":                   "Ask {{name@example.com}}",
		"Ask {{ Bob Miller }}":                    "Ask {{ someone }}",
		"Ask {{" + id + "}}":                      "Ask {{00000000-0000-0000-0000-000000000000}}",
		"Ask bob miller or BOB MILLER":            "Ask someone or someone",
		"See people/bob-miller":                   "See people/someone",
		"Bobby will ask Will":                     "Bobby will ask someone",
		"Chat.Acme.test/x, chat.acme.test:8443/":  "example.com/x, example.com/",
		"https://chat.acme.test:8443/app":         "https://example.com/app",
		"Read #old-project and #other":            "Read #channel and #other",
		"{{trigger.text}} and {{steps.a-b.text}}": "{{trigger.text}} and {{steps.a-b.text}}",
	} {
		d := definition.NewDraft(catalog(), "en", workspaceNames(), "Agent", text)
		raw, problems := d.JSON()
		if len(problems) > 0 || !strings.Contains(string(raw), `"instructions":"`+want+`"`) {
			t.Errorf("%q: %s, %+v", text, raw, problems)
		}
	}
}

// The agent keeps its name but not another's in it. A skill's files are
// named in its texts as they are called, whatever an account is called:
// none is lost, two never become one, and SKILL.md stays.
func TestTheNamesOfADraftsAgentAndFiles(t *testing.T) {
	const id = "0193a5d0-0000-7000-9000-0000000000aa"
	names := workspaceNames()
	names.People = append(names.People, "Report", "Skill")
	d := definition.NewDraft(catalog(), "en", names, "Helper of Bob Miller", "")
	d.Skill(map[string]string{
		"SKILL.md":                 "Read references/bob-miller.md, references/bob.md, references/report.md, references/" + id + ".md and notes.md",
		"references/bob-miller.md": "See [him](bob.md)", "references/bob.md": "b", "references/report.md": "c",
		"references/" + id + ".md": "d", "notes.md": "e",
		"hosts/chat.acme.test.md": "See a report", "scripts/report": "f", "to/a@acme.test.md": "g", "to/b@acme.test.md": "hosts/chat.acme.test.md",
	})
	raw, problems := d.JSON()
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	const zero = "00000000-0000-0000-0000-000000000000"
	for _, want := range []string{
		`"displayName":"Helper of someone"`, `"id":"helper-of-someone"`, `"path":"SKILL.md"`, `"path":"notes.md"`,
		"Read references/someone.md, references/someone-2.md, references/someone-3.md, references/" + zero + ".md and notes.md",
		"See [him](someone-2.md)", `"path":"references/someone.md"`, `"path":"references/someone-2.md"`,
		`"path":"hosts/example.com.md"`, `"content":"hosts/example.com.md"`, `"content":"See a report"`, `"path":"scripts/someone"`,
		`"path":"to/name@example.com.md"`, `"path":"to/name@example.com-2.md"`,
		`"path":"references/someone-3.md"`, `"path":"references/` + zero + `.md"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if strings.Contains(strings.ToLower(string(raw)), "bob") {
		t.Errorf("a name stayed: %s", raw)
	}
}
