// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accountmail

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// texts are what the mails say, per language (German and Spanish formal).
// Every text's placeholders are the workspace's name and the server's
// host, then the mail's own: the link's end (UTC) of an invitation or a
// recovery, whose link mails say it in parts (intro, lead and action
// before the link, outro after it); the name of a new passkey or key or
// of the provider a sign-on links, and the address of a refused sign-on.
// why says in the footer why the mail came.
var texts = delivery.Texts{
	"en": { //nolint:gosec // texts of mails; "passkey" and "api-key" name no credential
		"account.why":     "You get this mail because it concerns your account at %[1]s.",
		"admin.why":       "You get this mail because you are an admin of %[1]s.",
		"invitation.why":  "You get this mail because someone at %[1]s invited this address.",
		"recovery.action": "Get back in",
		"recovery.why":    "You get this mail because an admin of %[1]s sent it to your account's address.",

		"sign_on_refused.subject": "A sign-on was refused because an account of %[1]s holds its address",
		"sign_on_refused.body": "Signing in with %[3]q at %[2]s vouched for the address %[4]s, which an account already holds. " +
			"The sign-on was refused: an address never joins an account that has or had a way in.\n\n" +
			"If the account is that person's, invite the address under People: opening the mailed invitation and signing in with this provider " +
			"links the sign-on to the account. An address nobody confirmed is invited by the operator (aiyori invite). " +
			"Where the person still has a passkey, they can also link it themselves in their account. " +
			"If it is not, change its address under People; the sign-on then creates a new account.",
		"invitation.subject":     "You are invited to %[1]s",
		"invitation.intro":       "You are invited to %[1]s at %[2]s.",
		"invitation.lead":        "Open this link to create your account with a passkey:",
		"invitation.action":      "Create your account",
		"invitation.outro":       "The link works once, until %[3]s UTC. If you did not expect it, ignore this mail.",
		"sign_on_linked.subject": "A sign-on was linked to your account at %[1]s",
		"sign_on_linked.body": "Signing in with %[3]q was linked to your account at %[2]s.\n\n" +
			"If you did not link it, tell an admin at once: they can disable your account and remove the link.",
		"recovery.subject": "Get back into your account at %[1]s",
		"recovery.intro": "An admin of %[1]s at %[2]s sent you a link to get back into your account, " +
			"for when you can no longer sign in the way you did.",
		"recovery.lead":         "Open this link and add a passkey, or sign in with your organization if asked to:",
		"recovery.outro":        "The link works once, until %[3]s UTC. If you did not ask for it, ignore this mail and tell an admin.",
		"passkey_added.subject": "A passkey was added to your account at %[1]s",
		"passkey_added.body": "The passkey %[3]q was added to your account at %[2]s.\n\n" +
			"If you did not add it, tell an admin at once: they can disable your account and remove the passkey.",
		"address_changed.subject": "The address of your account at %[1]s changed",
		"address_changed.body": "Your identity provider changed the email address of your account at %[2]s; this address no longer belongs to it.\n\n" +
			"If you did not expect this, tell an admin of %[1]s and your IT department.",
		"api_key_created.subject": "An API key was created for your account at %[1]s",
		"api_key_created.body": "The API key %[3]q was created for your account at %[2]s. It acts for you within its scopes.\n\n" +
			"If you did not create it, revoke it in your settings under API keys and tell an admin.",
		"oauth_consented.subject": "A tool was connected to your account at %[1]s",
		"oauth_consented.body": "%[3]q was connected over MCP to one of your service accounts at %[2]s. It acts as that account within the scopes you granted.\n\n" +
			"If you did not connect it, revoke it in your settings under API keys and tell an admin.",
		"owner_access_requested.subject": "A connected tool asks to read for you in %[1]s",
		"owner_access_requested.body": "%[3]q asks to read with your memberships at %[2]s. It reads nothing for you until you decide.\n\n" +
			"Open %[1]s to see what it asks for and why, and to allow or refuse it. The request lapses after 24 hours.",
		"oauth_scopes_added.subject": "A connected tool was given more access in %[1]s",
		"oauth_scopes_added.body": "%[3]q, connected over MCP to one of your service accounts at %[2]s, was given more scopes, " +
			"or your own message to it now counts as your yes to read for you.\n\n" +
			"If you did not grant this, revoke it in your settings under API keys and tell an admin.",
		"owner_access_standing.subject": "A connected tool may read for you in %[1]s",
		"owner_access_standing.body": "%[3]q may read with your memberships at %[2]s until its grant ends.\n\n" +
			"If you did not allow this, end it in your settings under API keys and tell an admin.",
		"oauth_client_registered.subject": "An MCP client was registered in %[1]s",
		"oauth_client_registered.body": "An admin registered the MCP client %[3]q at %[2]s. People may connect it to their service accounts.\n\n" +
			"If no admin meant to, delete it in the workspace administration.",
		"oauth_client_changed.subject": "An MCP client was changed in %[1]s",
		"oauth_client_changed.body": "An admin changed the MCP client %[3]q at %[2]s: its name or the addresses it returns to.\n\n" +
			"If no admin meant to, delete it in the workspace administration.",
	},
	"de": { //nolint:gosec // as "en"
		"account.why":     "Sie erhalten diese E-Mail, weil sie Ihr Konto bei %[1]s betrifft.",
		"admin.why":       "Sie erhalten diese E-Mail, weil Sie Admin von %[1]s sind.",
		"invitation.why":  "Sie erhalten diese E-Mail, weil jemand bei %[1]s diese Adresse eingeladen hat.",
		"recovery.action": "Zugang wiederherstellen",
		"recovery.why":    "Sie erhalten diese E-Mail, weil ein Admin von %[1]s sie an die Adresse Ihres Kontos gesendet hat.",

		"sign_on_refused.subject": "Eine Anmeldung wurde abgelehnt, weil ein Konto bei %[1]s ihre Adresse hat",
		"sign_on_refused.body": "Die Anmeldung mit %[3]q unter %[2]s hat die Adresse %[4]s bestätigt, die bereits ein Konto hat. " +
			"Die Anmeldung wurde abgelehnt: Eine Adresse wird nie mit einem Konto verbunden, das einen Zugang hat oder hatte.\n\n" +
			"Gehört das Konto dieser Person, laden Sie die Adresse unter Personen ein: Wer die zugesandte Einladung öffnet und sich mit diesem Anbieter anmeldet, " +
			"verknüpft die Anmeldung mit dem Konto. Eine unbestätigte Adresse lädt der Betreiber ein (aiyori invite). " +
			"Hat die Person noch einen Passkey, kann sie die Anmeldung auch selbst in ihrem Konto verknüpfen. " +
			"Gehört es ihr nicht, ändern Sie seine Adresse unter Personen; die Anmeldung legt dann ein neues Konto an.",
		"invitation.subject":     "Sie sind zu %[1]s eingeladen",
		"invitation.intro":       "Sie sind zu %[1]s unter %[2]s eingeladen.",
		"invitation.lead":        "Öffnen Sie diesen Link, um Ihr Konto mit einem Passkey anzulegen:",
		"invitation.action":      "Konto anlegen",
		"invitation.outro":       "Der Link funktioniert einmal, bis %[3]s UTC. Wenn Sie ihn nicht erwartet haben, ignorieren Sie diese E-Mail.",
		"sign_on_linked.subject": "Mit Ihrem Konto bei %[1]s wurde eine Anmeldung verknüpft",
		"sign_on_linked.body": "Die Anmeldung mit %[3]q wurde mit Ihrem Konto unter %[2]s verknüpft.\n\n" +
			"Wenn Sie sie nicht verknüpft haben, informieren Sie sofort einen Admin: Er kann Ihr Konto deaktivieren und die Verknüpfung entfernen.",
		"recovery.subject": "Wieder Zugang zu Ihrem Konto bei %[1]s",
		"recovery.intro": "Ein Admin von %[1]s unter %[2]s hat Ihnen einen Link gesendet, mit dem Sie wieder Zugang zu Ihrem Konto erhalten, " +
			"falls Sie sich nicht mehr wie bisher anmelden können.",
		"recovery.lead": "Öffnen Sie diesen Link und fügen Sie einen Passkey hinzu, " +
			"oder melden Sie sich per Single Sign-on an, wenn Sie darum gebeten werden:",
		"recovery.outro": "Der Link gilt einmal, bis %[3]s UTC. " +
			"Wenn Sie ihn nicht angefordert haben, ignorieren Sie diese E-Mail und informieren Sie einen Admin.",
		"passkey_added.subject": "Ihrem Konto bei %[1]s wurde ein Passkey hinzugefügt",
		"passkey_added.body": "Der Passkey %[3]q wurde Ihrem Konto unter %[2]s hinzugefügt.\n\n" +
			"Wenn Sie ihn nicht hinzugefügt haben, informieren Sie sofort einen Admin: Er kann Ihr Konto deaktivieren und den Passkey entfernen.",
		"address_changed.subject": "Die Adresse Ihres Kontos bei %[1]s wurde geändert",
		"address_changed.body": "Ihr Identitätsanbieter hat die E-Mail-Adresse Ihres Kontos unter %[2]s geändert; diese Adresse gehört nicht mehr dazu.\n\n" +
			"Wenn Sie das nicht erwartet haben, informieren Sie einen Admin von %[1]s und Ihre IT-Abteilung.",
		"api_key_created.subject": "Für Ihr Konto bei %[1]s wurde ein API-Schlüssel erstellt",
		"api_key_created.body": "Der API-Schlüssel %[3]q wurde für Ihr Konto unter %[2]s erstellt. Er handelt in seinen Bereichen für Sie.\n\n" +
			"Wenn Sie ihn nicht erstellt haben, widerrufen Sie ihn in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.",
		"oauth_consented.subject": "Mit Ihrem Konto bei %[1]s wurde ein Werkzeug verbunden",
		"oauth_consented.body": "%[3]q wurde unter %[2]s über MCP mit einem Ihrer Dienstkonten verbunden. " +
			"Es handelt als dieses Konto in den Bereichen, die Sie gewährt haben.\n\n" +
			"Wenn Sie es nicht verbunden haben, widerrufen Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.",
		"owner_access_requested.subject": "Ein verbundenes Werkzeug möchte bei %[1]s für Sie lesen",
		"owner_access_requested.body": "%[3]q möchte unter %[2]s mit Ihren Mitgliedschaften lesen. Es liest nichts für Sie, bis Sie entscheiden.\n\n" +
			"Öffnen Sie %[1]s, um zu sehen, was es wozu möchte, und es zu erlauben oder abzulehnen. Die Anfrage verfällt nach 24 Stunden.",
		"oauth_scopes_added.subject": "Ein verbundenes Werkzeug hat bei %[1]s mehr Zugriff erhalten",
		"oauth_scopes_added.body": "%[3]q, unter %[2]s über MCP mit einem Ihrer Dienstkonten verbunden, hat mehr Bereiche erhalten, " +
			"oder Ihre eigene Nachricht an es gilt nun als Ihre Zustimmung, für Sie zu lesen.\n\n" +
			"Wenn Sie das nicht gewährt haben, widerrufen Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.",
		"owner_access_standing.subject": "Ein verbundenes Werkzeug darf bei %[1]s für Sie lesen",
		"owner_access_standing.body": "%[3]q darf unter %[2]s mit Ihren Mitgliedschaften lesen, bis seine Freigabe endet.\n\n" +
			"Wenn Sie das nicht erlaubt haben, beenden Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.",
		"oauth_client_registered.subject": "Bei %[1]s wurde ein MCP-Client registriert",
		"oauth_client_registered.body": "Ein Admin hat unter %[2]s den MCP-Client %[3]q registriert. Personen können ihn mit ihren Dienstkonten verbinden.\n\n" +
			"Wenn das kein Admin wollte, löschen Sie ihn in der Verwaltung des Arbeitsbereichs.",
		"oauth_client_changed.subject": "Bei %[1]s wurde ein MCP-Client geändert",
		"oauth_client_changed.body": "Ein Admin hat unter %[2]s den MCP-Client %[3]q geändert: seinen Namen oder die Adressen, zu denen er zurückkehrt.\n\n" +
			"Wenn das kein Admin wollte, löschen Sie ihn in der Verwaltung des Arbeitsbereichs.",
	},
	"es": { //nolint:gosec // as "en"
		"account.why":     "Recibe este correo porque se refiere a su cuenta en %[1]s.",
		"admin.why":       "Recibe este correo porque es administrador de %[1]s.",
		"invitation.why":  "Recibe este correo porque alguien en %[1]s ha invitado a esta dirección.",
		"recovery.action": "Recuperar el acceso",
		"recovery.why":    "Recibe este correo porque un administrador de %[1]s lo ha enviado a la dirección de su cuenta.",

		"sign_on_refused.subject": "Se ha rechazado un inicio de sesión porque una cuenta de %[1]s tiene su dirección",
		"sign_on_refused.body": "El inicio de sesión con %[3]q en %[2]s ha verificado la dirección %[4]s, que ya tiene una cuenta. " +
			"Se ha rechazado: una dirección nunca se une a una cuenta que tiene o ha tenido un acceso.\n\n" +
			"Si la cuenta es de esa persona, invite la dirección en Personas: al abrir la invitación enviada e iniciar sesión con este proveedor, " +
			"el inicio de sesión se vincula a la cuenta. Una dirección no confirmada la invita el operador (aiyori invite). " +
			"Si la persona aún tiene una llave de acceso, también puede vincularlo ella misma en su cuenta. " +
			"Si no lo es, cambie su dirección en Personas; el inicio de sesión creará entonces una cuenta nueva.",
		"invitation.subject":     "Está invitado a %[1]s",
		"invitation.intro":       "Está invitado a %[1]s en %[2]s.",
		"invitation.lead":        "Abra este enlace para crear su cuenta con una llave de acceso:",
		"invitation.action":      "Crear su cuenta",
		"invitation.outro":       "El enlace funciona una vez, hasta las %[3]s UTC. Si no lo esperaba, ignore este correo.",
		"sign_on_linked.subject": "Se ha vinculado un inicio de sesión a su cuenta de %[1]s",
		"sign_on_linked.body": "Se ha vinculado el inicio de sesión con %[3]q a su cuenta en %[2]s.\n\n" +
			"Si no lo ha vinculado usted, informe de inmediato a un administrador: puede desactivar su cuenta y quitar el vínculo.",
		"recovery.subject": "Recupere el acceso a su cuenta de %[1]s",
		"recovery.intro": "Un administrador de %[1]s en %[2]s le ha enviado un enlace para recuperar el acceso a su cuenta, " +
			"por si ya no puede iniciar sesión como antes.",
		"recovery.lead":         "Abra este enlace y añada una llave de acceso, o inicie sesión con su organización si se le pide:",
		"recovery.outro":        "El enlace sirve una vez, hasta el %[3]s UTC. Si no lo ha pedido, ignore este correo e informe a un administrador.",
		"passkey_added.subject": "Se ha añadido una llave de acceso a su cuenta de %[1]s",
		"passkey_added.body": "Se ha añadido la llave de acceso %[3]q a su cuenta en %[2]s.\n\n" +
			"Si no la ha añadido usted, informe de inmediato a un administrador: puede desactivar su cuenta y quitar la llave de acceso.",
		"address_changed.subject": "La dirección de su cuenta de %[1]s ha cambiado",
		"address_changed.body": "Su proveedor de identidad ha cambiado la dirección de correo de su cuenta en %[2]s; esta dirección ya no le pertenece.\n\n" +
			"Si no lo esperaba, informe a un administrador de %[1]s y a su departamento de TI.",
		"api_key_created.subject": "Se ha creado una clave de API para su cuenta de %[1]s",
		"api_key_created.body": "Se ha creado la clave de API %[3]q para su cuenta en %[2]s. Actúa en su nombre dentro de sus permisos.\n\n" +
			"Si no la ha creado usted, revóquela en su configuración, en Claves de API, e informe a un administrador.",
		"oauth_consented.subject": "Se ha conectado una herramienta a su cuenta de %[1]s",
		"oauth_consented.body": "%[3]q se ha conectado por MCP a una de sus cuentas de servicio en %[2]s. " +
			"Actúa como esa cuenta dentro de los permisos que usted concedió.\n\n" +
			"Si no la ha conectado usted, revóquela en su configuración, en Claves de API, e informe a un administrador.",
		"owner_access_requested.subject": "Una herramienta conectada pide leer en su nombre en %[1]s",
		"owner_access_requested.body": "%[3]q pide leer con sus membresías en %[2]s. No lee nada en su nombre hasta que usted decida.\n\n" +
			"Abra %[1]s para ver qué pide y por qué, y para permitirlo o rechazarlo. La solicitud caduca a las 24 horas.",
		"oauth_scopes_added.subject": "Una herramienta conectada ha recibido más acceso en %[1]s",
		"oauth_scopes_added.body": "%[3]q, conectada por MCP a una de sus cuentas de servicio en %[2]s, ha recibido más permisos, " +
			"o su propio mensaje a ella cuenta ahora como su consentimiento para leer en su nombre.\n\n" +
			"Si no lo ha concedido usted, revóquela en su configuración, en Claves de API, e informe a un administrador.",
		"owner_access_standing.subject": "Una herramienta conectada puede leer en su nombre en %[1]s",
		"owner_access_standing.body": "%[3]q puede leer con sus membresías en %[2]s hasta que termine su concesión.\n\n" +
			"Si no lo ha permitido usted, termínelo en su configuración, en Claves de API, e informe a un administrador.",
		"oauth_client_registered.subject": "Se ha registrado una aplicación MCP en %[1]s",
		"oauth_client_registered.body": "Un administrador ha registrado la aplicación MCP %[3]q en %[2]s. " +
			"Las personas pueden conectarla a sus cuentas de servicio.\n\n" +
			"Si ningún administrador lo pretendía, elimínela en la administración del espacio de trabajo.",
		"oauth_client_changed.subject": "Se ha cambiado una aplicación MCP en %[1]s",
		"oauth_client_changed.body": "Un administrador ha cambiado la aplicación MCP %[3]q en %[2]s: su nombre o las direcciones a las que vuelve.\n\n" +
			"Si ningún administrador lo pretendía, elimínela en la administración del espacio de trabajo.",
	},
}
