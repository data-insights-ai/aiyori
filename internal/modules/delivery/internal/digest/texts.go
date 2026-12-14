// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// texts are what mails say, per language (German and Spanish formal).
// A confirmation's and a subject's or intro's placeholders are the
// workspace's name and the server's host; a line's are a conversation's
// name, a count; a footer's the interval or the hour and time zone.
var texts = delivery.Texts{
	"en": {
		"digest.place": "a conversation",

		"confirm.subject": "Confirm your email digest from %[1]s",
		"confirm.intro":   "You turned on the daily email digest of %[1]s at %[2]s.",
		"confirm.lead":    "Open this link to confirm that this address is yours:",
		"confirm.action":  "Confirm address",
		"confirm.outro":   "The link is valid for 24 hours. If you did not turn it on, ignore this mail: no digest will be sent.",
		"confirm.why":     "You get this mail because someone turned on the digest of %[1]s for this address.",

		"digest.subject":       "Your unread items in %[1]s",
		"missed.subject":       "You have unread mentions and direct messages in %[1]s",
		"missed.intro":         "You have not read these mentions and direct messages yet:",
		"missed.footer":        "You get this mail when a mention or direct message stays unread for %d minutes, outside do not disturb.",
		"digest.intro":         "This is what is waiting for you in %[1]s:",
		"digest.channels":      "Channels",
		"digest.direct":        "Direct messages",
		"digest.notifications": "Notifications",
		"digest.unread":        "%s: %d unread",
		"digest.more":          "and %d more",
		"digest.mentions":      "Mentions and keywords: %d",
		"digest.threads":       "Threads with new replies: %d",
		"digest.others":        "Other notifications, such as reminders due and action items: %d",
		"digest.lead":          "Open your inbox:",
		"digest.action":        "Open your inbox",
		"digest.footer":        "You get this mail once a day from %02d:00 (%s), outside do not disturb, because you turned on the digest.",
		"digest.manage":        "Turn it off in your notification settings",
	},
	"de": {
		"digest.place": "einer Unterhaltung",

		"confirm.subject": "Bestätigen Sie Ihre E-Mail-Zusammenfassung von %[1]s",
		"confirm.intro":   "Sie haben die tägliche E-Mail-Zusammenfassung von %[1]s unter %[2]s eingeschaltet.",
		"confirm.lead":    "Öffnen Sie diesen Link, um zu bestätigen, dass diese Adresse Ihnen gehört:",
		"confirm.action":  "Adresse bestätigen",
		"confirm.outro":   "Der Link gilt 24 Stunden. Wenn Sie sie nicht eingeschaltet haben, ignorieren Sie diese E-Mail: Es wird keine Zusammenfassung gesendet.",
		"confirm.why":     "Sie erhalten diese E-Mail, weil jemand die Zusammenfassung von %[1]s für diese Adresse eingeschaltet hat.",

		"digest.subject":       "Ihre ungelesenen Einträge in %[1]s",
		"missed.subject":       "Ungelesene Erwähnungen und Direktnachrichten in %[1]s",
		"missed.intro":         "Diese Erwähnungen und Direktnachrichten haben Sie noch nicht gelesen:",
		"missed.footer":        "Sie erhalten diese E-Mail, wenn eine Erwähnung oder Direktnachricht %d Minuten ungelesen bleibt, außerhalb von „Nicht stören“.",
		"digest.intro":         "Das wartet in %[1]s auf Sie:",
		"digest.channels":      "Kanäle",
		"digest.direct":        "Direktnachrichten",
		"digest.notifications": "Benachrichtigungen",
		"digest.unread":        "%s: %d ungelesen",
		"digest.more":          "und %d weitere",
		"digest.mentions":      "Erwähnungen und Stichwörter: %d",
		"digest.threads":       "Threads mit neuen Antworten: %d",
		"digest.others":        "Weitere Benachrichtigungen, etwa fällige Erinnerungen und Aufgaben: %d",
		"digest.lead":          "Öffnen Sie Ihren Posteingang:",
		"digest.action":        "Posteingang öffnen",
		"digest.footer": "Sie erhalten diese E-Mail einmal täglich ab %02d:00 Uhr (%s), außerhalb von „Nicht stören“, " +
			"weil Sie die Zusammenfassung eingeschaltet haben.",
		"digest.manage": "In Ihren Benachrichtigungseinstellungen ausschalten",
	},
	"es": {
		"digest.place": "una conversación",

		"confirm.subject": "Confirme su resumen por correo de %[1]s",
		"confirm.intro":   "Ha activado el resumen diario por correo de %[1]s en %[2]s.",
		"confirm.lead":    "Abra este enlace para confirmar que esta dirección es suya:",
		"confirm.action":  "Confirmar la dirección",
		"confirm.outro":   "El enlace es válido durante 24 horas. Si no lo ha activado usted, ignore este correo: no se enviará ningún resumen.",
		"confirm.why":     "Recibe este correo porque alguien ha activado el resumen de %[1]s para esta dirección.",

		"digest.subject":       "Sus elementos sin leer en %[1]s",
		"missed.subject":       "Tiene menciones y mensajes directos sin leer en %[1]s", //nolint:misspell // Spanish
		"missed.intro":         "Aún no ha leído estas menciones y mensajes directos:",  //nolint:misspell // Spanish
		"missed.footer":        "Recibe este correo cuando una mención o un mensaje directo sigue sin leer durante %d minutos, fuera de «No molestar».",
		"digest.intro":         "Esto le espera en %[1]s:",
		"digest.channels":      "Canales",
		"digest.direct":        "Mensajes directos", //nolint:misspell // Spanish
		"digest.notifications": "Notificaciones",
		"digest.unread":        "%s: %d sin leer",
		"digest.more":          "y %d más",
		"digest.mentions":      "Menciones y palabras clave: %d",
		"digest.threads":       "Hilos con respuestas nuevas: %d",
		"digest.others":        "Otras notificaciones, como recordatorios pendientes y tareas: %d",
		"digest.lead":          "Abra su bandeja de entrada:",
		"digest.action":        "Abrir la bandeja de entrada",
		"digest.footer":        "Recibe este correo una vez al día a partir de las %02d:00 (%s), fuera de «No molestar», porque ha activado el resumen.",
		"digest.manage":        "Desactivarlo en su configuración de notificaciones",
	},
}
