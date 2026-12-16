// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"cmp"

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
		"push.important":   "Important · %s",
		"push.urgent":      "Urgent · %s",
		"push.directFrom":  "Direct message",
		"push.directPlace": "a direct message",
		"push.test":        "Notifications reach this device.",
	},
	"de": {
		"push.message":     "Neue Nachricht in %s",
		"push.direct":      "Neue Nachricht von %s",
		"push.mention":     "Sie wurden in %s erwähnt",
		"push.threadReply": "Neue Antwort in einem Thread in %s",
		"push.keyword":     "Eines Ihrer Stichwörter in %s",
		"push.place":       "einer Unterhaltung",
		"push.important":   "Wichtig · %s",
		"push.urgent":      "Dringend · %s",
		"push.directFrom":  "Direktnachricht",
		"push.directPlace": "einer Direktnachricht",
		"push.test":        "Benachrichtigungen erreichen dieses Gerät.",
	},
	"es": {
		"push.message":     "Nuevo mensaje en %s",
		"push.direct":      "Nuevo mensaje de %s",
		"push.mention":     "Le han mencionado en %s",
		"push.threadReply": "Nueva respuesta en un hilo en %s",
		"push.keyword":     "Una de sus palabras clave en %s",
		"push.place":       "una conversación",
		"push.important":   "Importante · %s",
		"push.urgent":      "Urgente · %s",
		"push.directFrom":  "Mensaje directo",
		"push.directPlace": "un mensaje directo",
		"push.test":        "Las notificaciones llegan a este dispositivo.",
	},
}

// pushLine is the line of a push: why, and where; a producer's line for
// its source, and a direct message from nobody named reads as a message.
// The title names the sender already (pushTitle), so a direct message
// they sent says only that it is one, and a conversation of two named
// after them is called a direct message.
func pushLine(language string, n notify.Notification, place, sender string) string {
	key := "push." + string(n.Source)
	if _, ok := texts["en"][key]; !ok || n.Source == notify.SourceDirect && place == "" {
		key = "push.message"
	}
	if len(n.Line) > 0 {
		return n.Line.Say(language, cmp.Or(place, texts.Say(language, "push.place")))
	}
	switch {
	case sender != "" && key == "push.direct":
		return texts.Say(language, "push.directFrom")
	case sender != "" && place == sender:
		place = texts.Say(language, "push.directPlace")
	case place == "":
		place = texts.Say(language, "push.place")
	}
	return texts.Say(language, key, place)
}

// pushTitle is a push's title: who sent it, with the priority of an
// important or urgent message. The device shows the app's name beside
// it, so the app names a push only that nobody sent, or whose sender the
// person may not see.
func pushTitle(language string, priority notify.Priority, sender string) string {
	name := cmp.Or(sender, "Aiyori")
	if priority == "" {
		return name
	}
	return texts.Say(language, "push."+string(priority), name)
}
