// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package callquestion says what a message shows that asks a person for
// their yes to a call of a connector's tool.
package callquestion

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// What the message says, in the language of whoever
// is asked.
var (
	callLine = notify.Line{
		"en": "May this workflow call the tool %s of %s?",
		"de": "Darf dieser Workflow das Werkzeug %s von %s aufrufen?",
		"es": "¿Puede este flujo de trabajo llamar a la herramienta %s de %s?",
	}
	accountLine = notify.Line{"en": "With the account: %s", "de": "Mit dem Konto: %s", "es": "Con la cuenta: %s"}
	reachesLine = notify.Line{"en": "It reaches: %s", "de": "Es erreicht: %s", "es": "Llega a: %s"}
	allowLine   = notify.Line{"en": "Allow", "de": "Erlauben", "es": "Permitir"}
	refuseLine  = notify.Line{"en": "Refuse", "de": "Ablehnen", "es": "Rechazar"}
)

// Actions are the labels of its buttons, the yes first.
func Actions(language string) []any {
	return []any{allowLine.Say(language, ""), refuseLine.Say(language, "")}
}

// Text is the message that asks for c, a tool of the connector title. Its values are JSON in a
// code block with every < and > escaped, so none ends the block, mentions
// anyone or looks like a part of the question; characters that show as
// nothing or turn text around show by their code point.
func Text(language, title string, c connectors.Call) (string, error) {
	input, err := json.Marshal(c.Input, json.Deterministic(true), jsontext.WithIndent("  "), jsontext.EscapeForHTML(true))
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf(callLine.Say(language, ""), codeSpan(c.Tool), codeSpan(title)) + "\n\n```json\n" + module.Revealed(string(input)) + "\n```"
	if c.Account != "" {
		text += "\n\n" + fmt.Sprintf(accountLine.Say(language, ""), codeSpan(c.Account))
	}
	if len(c.Recipients) > 0 {
		text += "\n\n" + fmt.Sprintf(reachesLine.Say(language, ""), codeSpan(strings.Join(c.Recipients, ", ")))
	}
	return text, nil
}

// codeSpan is s as Markdown code of one line, whatever it holds, with
// hidden characters shown.
func codeSpan(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\n", " ", "\r", " ", "<", "‹", ">", "›").Replace(module.Revealed(s)) + "`"
}
