// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// texts are what mails say, per language (German and Spanish
// formal). A placeholder is a conversation's name, a count, a link.
var texts = delivery.Texts{
	"en": {
		"digest.place": "a conversation",

		"confirm.subject": "Confirm your email digest from Aiyori",
		"confirm.body": "You turned on the daily email digest of Aiyori at %[1]s.\n\n" +
			"Open this link to confirm that this address is yours:\n%[2]s\n\n" +
			"The link is valid for 24 hours. If you did not turn it on, ignore this mail: no digest will be sent.\n",

		"digest.subject": "Your unread items in Aiyori",
		"missed.subject": "You have unread mentions and direct messages in Aiyori",
		"missed.intro":   "You have not read these mentions and direct messages yet:",
		"missed.footer": "You get this mail when a mention or direct message stays unread for %d minutes, outside do not disturb. " +
			"Turn it off in your notification settings: %s",
		"digest.intro":         "This is what is waiting for you in Aiyori:",
		"digest.channels":      "Channels",
		"digest.direct":        "Direct messages",
		"digest.notifications": "Notifications",
		"digest.unread":        "- %s: %d unread\n  %s",
		"digest.more":          "- and %d more",
		"digest.mentions":      "- Mentions and keywords: %d",
		"digest.threads":       "- Threads with new replies: %d",
		"digest.others":        "- Other notifications, such as reminders due and action items: %d",
		"digest.open":          "Open your inbox: %s",
		"digest.footer": "You get this mail once a day from %02d:00 (%s), outside do not disturb, because you turned on the digest. " +
			"Turn it off in your notification settings: %s",
	},
	"de": {
		"digest.place": "einer Unterhaltung",

		"confirm.subject": "Bestätigen Sie Ihre E-Mail-Zusammenfassung von Aiyori",
		"confirm.body": "Sie haben die tägliche E-Mail-Zusammenfassung von Aiyori unter %[1]s eingeschaltet.\n\n" +
			"Öffnen Sie diesen Link, um zu bestätigen, dass diese Adresse Ihnen gehört:\n%[2]s\n\n" +
			"Der Link gilt 24 Stunden. Wenn Sie sie nicht eingeschaltet haben, ignorieren Sie diese E-Mail: Es wird keine Zusammenfassung gesendet.\n",

		"digest.subject": "Ihre ungelesenen Einträge in Aiyori",
		"missed.subject": "Ungelesene Erwähnungen und Direktnachrichten in Aiyori",
		"missed.intro":   "Diese Erwähnungen und Direktnachrichten haben Sie noch nicht gelesen:",
		"missed.footer": "Sie erhalten diese E-Mail, wenn eine Erwähnung oder Direktnachricht %d Minuten ungelesen bleibt, außerhalb von „Nicht stören“. " +
			"Sie können sie in Ihren Benachrichtigungseinstellungen ausschalten: %s",
		"digest.intro":         "Das wartet in Aiyori auf Sie:",
		"digest.channels":      "Kanäle",
		"digest.direct":        "Direktnachrichten",
		"digest.notifications": "Benachrichtigungen",
		"digest.unread":        "- %s: %d ungelesen\n  %s",
		"digest.more":          "- und %d weitere",
		"digest.mentions":      "- Erwähnungen und Stichwörter: %d",
		"digest.threads":       "- Threads mit neuen Antworten: %d",
		"digest.others":        "- Weitere Benachrichtigungen, etwa fällige Erinnerungen und Aufgaben: %d",
		"digest.open":          "Öffnen Sie Ihren Posteingang: %s",
		"digest.footer": "Sie erhalten diese E-Mail einmal täglich ab %02d:00 Uhr (%s), " +
			"außerhalb von „Nicht stören“, weil Sie die Zusammenfassung eingeschaltet haben. " +
			"Sie können sie in Ihren Benachrichtigungseinstellungen ausschalten: %s",
	},
	"es": {
		"digest.place": "una conversación",

		"confirm.subject": "Confirme su resumen por correo de Aiyori",
		"confirm.body": "Ha activado el resumen diario por correo de Aiyori en %[1]s.\n\n" +
			"Abra este enlace para confirmar que esta dirección es suya:\n%[2]s\n\n" +
			"El enlace es válido durante 24 horas. Si no lo ha activado usted, ignore este correo: no se enviará ningún resumen.\n",

		"digest.subject": "Sus elementos sin leer en Aiyori",
		"missed.subject": "Tiene menciones y mensajes directos sin leer en Aiyori", //nolint:misspell // Spanish
		"missed.intro":   "Aún no ha leído estas menciones y mensajes directos:",   //nolint:misspell // Spanish
		"missed.footer": "Recibe este correo cuando una mención o un mensaje directo sigue sin leer durante %d minutos, fuera de «No molestar». " +
			"Puede desactivarlo en su configuración de notificaciones: %s",
		"digest.intro":         "Esto le espera en Aiyori:",
		"digest.channels":      "Canales",
		"digest.direct":        "Mensajes directos", //nolint:misspell // Spanish
		"digest.notifications": "Notificaciones",
		"digest.unread":        "- %s: %d sin leer\n  %s",
		"digest.more":          "- y %d más",
		"digest.mentions":      "- Menciones y palabras clave: %d",
		"digest.threads":       "- Hilos con respuestas nuevas: %d",
		"digest.others":        "- Otras notificaciones, como recordatorios pendientes y tareas: %d",
		"digest.open":          "Abra su bandeja de entrada: %s",
		"digest.footer": "Recibe este correo una vez al día a partir de las %02d:00 (%s), fuera de «No molestar», porque ha activado el resumen. " +
			"Puede desactivarlo en su configuración de notificaciones: %s",
	},
}
