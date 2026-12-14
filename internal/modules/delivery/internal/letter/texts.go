// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package letter

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// texts are the letter's own, per language (German and Spanish formal).
var texts = delivery.Texts{
	"en": {"fallback": "If the button does not work, open this link:"},
	"de": {"fallback": "Falls die Schaltfläche nicht funktioniert, öffnen Sie diesen Link:"},
	"es": {"fallback": "Si el botón no funciona, abra este enlace:"},
}

func say(language, key string) string { return texts.Say(language, key) }
