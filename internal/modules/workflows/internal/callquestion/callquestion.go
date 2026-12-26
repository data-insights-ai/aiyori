// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package callquestion is the message that asks a person for their yes to
// a call of a connector's tool: what it shows, and which one it is.
package callquestion

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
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
	hiddenLine  = notify.Line{
		"en": "What it sends is not shown here, because the run holds restricted data that not everyone here may read. " +
			"Check it in the run before you decide: [open the run](%s).",
		"de": "Was es sendet, steht hier nicht, weil der Lauf eingeschränkte Daten enthält, die hier nicht alle lesen dürfen. " +
			"Prüfen Sie es im Lauf, bevor Sie entscheiden: [Lauf öffnen](%s).",
		"es": "Lo que envía no se muestra aquí, porque la ejecución contiene datos restringidos que no todos aquí pueden leer. " +
			"Compruébelo en la ejecución antes de decidir: [abrir la ejecución](%s).",
	}
	allowLine  = notify.Line{"en": "Allow", "de": "Erlauben", "es": "Permitir"}
	refuseLine = notify.Line{"en": "Refuse", "de": "Ablehnen", "es": "Rechazar"}
)

// Actions are the labels of its buttons, the yes first.
func Actions(language string) []any {
	return []any{allowLine.Say(language, ""), refuseLine.Say(language, "")}
}

// Input is what c sends, as JSON with every < and > escaped; characters
// that show as nothing or turn text around show by their code point.
func Input(c connectors.Call) (string, error) {
	input, err := json.Marshal(c.Input, json.Deterministic(true), jsontext.WithIndent("  "), jsontext.EscapeForHTML(true))
	return module.Revealed(string(input)), err
}

// Text is the message that asks for c, a tool of the connector title. Its
// values stand in a code block (Input), so none ends the block, mentions
// anyone or looks like a part of the question.
func Text(language, title string, c connectors.Call) (string, error) {
	input, err := Input(c)
	if err != nil {
		return "", err
	}
	text := asks(language, title, c) + "\n\n```json\n" + input + "\n```" + account(language, c)
	if len(c.Recipients) > 0 {
		text += "\n\n" + fmt.Sprintf(reachesLine.Say(language, ""), codeSpan(strings.Join(c.Recipients, ", ")))
	}
	return text, nil
}

// Restricted is Text where not everyone may read the values of c: it names
// none, whom it reaches neither, and leads to the run, which shows them.
func Restricted(language, title string, c connectors.Call, run string) string {
	return asks(language, title, c) + account(language, c) + "\n\n" + fmt.Sprintf(hiddenLine.Say(language, ""), run)
}

func asks(language, title string, c connectors.Call) string {
	return fmt.Sprintf(callLine.Say(language, ""), codeSpan(c.Tool), codeSpan(title))
}

// account is the connection's account, which no value of the run names.
func account(language string, c connectors.Call) string {
	if c.Account == "" {
		return ""
	}
	return "\n\n" + fmt.Sprintf(accountLine.Say(language, ""), codeSpan(c.Account))
}

// RunLink is the address of a run at public: on its channel's Workflows, or
// a person's own.
func RunLink(public *url.URL, r workflows.Run) string {
	at := &url.URL{Path: "/"}
	if public != nil {
		at = public
	}
	if r.ChannelID == (uuid.UUID{}) {
		at = at.JoinPath("settings", "workflows")
	} else {
		at = at.JoinPath("channels", url.PathEscape(r.ChannelID.String()), "details", "workflows")
	}
	at.RawQuery = url.Values{"workflow": {r.WorkflowID.String()}, "run": {r.ID.String()}}.Encode()
	return at.String()
}

// codeSpan is s as Markdown code of one line, whatever it holds, with
// hidden characters shown.
func codeSpan(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\n", " ", "\r", " ", "<", "‹", ">", "›").Replace(module.Revealed(s)) + "`"
}
