// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"strings"
	"unicode"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// appName titles a push nobody sent.
const appName = "Aiyori"

// texts are what pushes say, per language (German and Spanish formal), of
// notify's sources: a message, a mention, a keyword, reactions to the
// person's message. A producer's source
// brings its own (notify.Line). A placeholder is a conversation's name,
// or in a title the sender's. push.kind.* mark a sender whose name could
// pass for the app or a priority (marked).
var texts = delivery.Texts{
	"en": {
		"push.message":        "New message in %s",
		"push.direct":         "New message from %s",
		"push.mention":        "You were mentioned in %s",
		"push.threadReply":    "New reply in a thread in %s",
		"push.keyword":        "One of your keywords in %s",
		"push.reaction":       "Reacted to your message in %s",
		"push.place":          "a conversation",
		"push.important":      "Important · %s",
		"push.urgent":         "Urgent · %s",
		"push.directFrom":     "Direct message",
		"push.directPlace":    "a direct message",
		"push.kind.person":    "%s (person)",
		"push.kind.assistant": "%s (assistant)",
		"push.kind.service":   "%s (service account)",
		"push.test":           "Notifications reach this device.",
	},
	"de": {
		"push.message":        "Neue Nachricht in %s",
		"push.direct":         "Neue Nachricht von %s",
		"push.mention":        "Sie wurden in %s erwähnt",
		"push.threadReply":    "Neue Antwort in einem Thread in %s",
		"push.keyword":        "Eines Ihrer Stichwörter in %s",
		"push.reaction":       "Hat auf Ihre Nachricht in %s reagiert",
		"push.place":          "einer Unterhaltung",
		"push.important":      "Wichtig · %s",
		"push.urgent":         "Dringend · %s",
		"push.directFrom":     "Direktnachricht",
		"push.directPlace":    "einer Direktnachricht",
		"push.kind.person":    "%s (Person)",
		"push.kind.assistant": "%s (Assistent)",
		"push.kind.service":   "%s (Dienstkonto)",
		"push.test":           "Benachrichtigungen erreichen dieses Gerät.",
	},
	"es": {
		"push.message":        "Nuevo mensaje en %s",
		"push.direct":         "Nuevo mensaje de %s",
		"push.mention":        "Le han mencionado en %s",
		"push.threadReply":    "Nueva respuesta en un hilo en %s",
		"push.keyword":        "Una de sus palabras clave en %s",
		"push.reaction":       "Ha reaccionado a su mensaje en %s",
		"push.place":          "una conversación",
		"push.important":      "Importante · %s",
		"push.urgent":         "Urgente · %s",
		"push.directFrom":     "Mensaje directo",
		"push.directPlace":    "un mensaje directo",
		"push.kind.person":    "%s (persona)",
		"push.kind.assistant": "%s (asistente)",
		"push.kind.service":   "%s (cuenta de servicio)",
		"push.test":           "Las notificaciones llegan a este dispositivo.",
	},
}

// pushLine is the line of a push: why, and where; a producer's line for
// its source, and a direct message from nobody named reads as a message.
// The title names the sender already (pushTitle), so a one-to-one
// conversation named after them is not named again: their direct message
// says only that it is one, anything else there is "in a direct
// message". A direct message elsewhere, in a group or from an assistant
// answering in a conversation of people, keeps its place.
func pushLine(language string, n notify.Notification, place, sender string) string {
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
	oneToOne := sender != "" && place == sender
	switch {
	case oneToOne && key == "push.direct":
		return texts.Say(language, "push.directFrom")
	case oneToOne:
		place = texts.Say(language, "push.directPlace")
	case sender != "" && key == "push.direct":
		key = "push.message"
	}
	return texts.Say(language, key, place)
}

// pushTitle is a push's title: who sent it, after the priority of an
// important or urgent message, which only the message's own priority
// adds. The device shows the app's name beside it, so the app names a
// push only that nobody sent, or whose sender the person may not see.
// A sender whose name could pass for the app, the workspace or a
// priority is marked with what kind of account it is.
func pushTitle(language string, priority notify.Priority, sender delivery.Actor, workspace string) string {
	name := appName
	if sender.Name != "" {
		name = sender.Name
		kind := "push.kind." + string(sender.Kind)
		if _, known := texts["en"][kind]; passesForUs(sender.Name, workspace) {
			name = "“" + sender.Name + "”"
			if known {
				name = texts.Say(language, kind, sender.Name)
			}
		}
	}
	if priority == "" {
		return name
	}
	return texts.Say(language, "push."+string(priority), name)
}

// passesForUs tells whether a display name could be read as the app's or
// the workspace's own title, or as a priority in any language ("Urgent ·",
// "Dringend ·"): compared without case and spaces.
func passesForUs(name, workspace string) bool {
	n := folded(name)
	if n == folded(appName) || workspace != "" && n == folded(workspace) {
		return true
	}
	for _, said := range texts {
		for _, key := range []string{"push.important", "push.urgent"} {
			if strings.Contains(n, folded(strings.TrimSuffix(said[key], "%s"))) {
				return true
			}
		}
	}
	return false
}

// folded is s in lower case without spaces.
func folded(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
