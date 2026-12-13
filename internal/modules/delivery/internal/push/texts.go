// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// texts are what pushes say, per language (German and Spanish formal), of
// notify's sources: a message, a mention, a keyword. A producer's source
// brings its own (notify.Line). A placeholder is a conversation's name.
var texts = delivery.Texts{
	"en": {
		"push.message":     "New message in %s",
		"push.direct":      "New message from %s",
		"push.mention":     "You were mentioned in %s",
		"push.threadReply": "New reply in a thread in %s",
		"push.keyword":     "One of your keywords in %s",
		"push.place":       "a conversation",
		"push.important":   "Important · Aiyori",
		"push.urgent":      "Urgent · Aiyori",
		"push.test":        "Notifications reach this device.",
	},
	"de": {
		"push.message":     "Neue Nachricht in %s",
		"push.direct":      "Neue Nachricht von %s",
		"push.mention":     "Sie wurden in %s erwähnt",
		"push.threadReply": "Neue Antwort in einem Thread in %s",
		"push.keyword":     "Eines Ihrer Stichwörter in %s",
		"push.place":       "einer Unterhaltung",
		"push.important":   "Wichtig · Aiyori",
		"push.urgent":      "Dringend · Aiyori",
		"push.test":        "Benachrichtigungen erreichen dieses Gerät.",
	},
	"es": {
		"push.message":     "Nuevo mensaje en %s",
		"push.direct":      "Nuevo mensaje de %s",
		"push.mention":     "Le han mencionado en %s",
		"push.threadReply": "Nueva respuesta en un hilo en %s",
		"push.keyword":     "Una de sus palabras clave en %s",
		"push.place":       "una conversación",
		"push.important":   "Importante · Aiyori",
		"push.urgent":      "Urgente · Aiyori",
		"push.test":        "Las notificaciones llegan a este dispositivo.",
	},
}

// pushLine is the line of a push: why, and where; a producer's line for
// its source, and a direct message from nobody named reads as a message.
func pushLine(language string, n notify.Notification, place string) string {
	key := "push." + string(n.Source)
	if _, ok := texts["en"][key]; !ok || n.Source == notify.SourceDirect && place == "" {
		key = "push.message"
	}
	if place == "" {
		place = texts.Say(language, "push.place")
	}
	if len(n.Line) > 0 {
		return n.Line.Say(language, place)
	}
	return texts.Say(language, key, place)
}

// pushTitle is a push's title: the app's name, with the priority of an
// important or urgent message.
func pushTitle(language string, priority notify.Priority) string {
	if priority == "" {
		return "Aiyori"
	}
	return texts.Say(language, "push."+string(priority))
}
