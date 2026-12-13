// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accountmail

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// texts are what the mails say, per language (German and Spanish formal).
// A body's placeholders are the server's host, then the link and its end
// (UTC) of an invitation or a recovery, the name of a new passkey or key
// or of the provider a sign-on links, or the provider and the address of
// a refused sign-on.
var texts = delivery.Texts{
	"en": { //nolint:gosec // texts of mails; "passkey" and "api-key" name no credential
		"sign_on_refused.subject": "A sign-on was refused because an Aiyori account holds its address",
		"sign_on_refused.body": "Signing in with %[2]q at %[1]s vouched for the address %[3]s, which an account already holds. " +
			"The sign-on was refused: an address never joins an account that has or had a way in.\n\n" +
			"If the account is that person's, invite the address under People: opening the mailed invitation and signing in with this provider " +
			"links the sign-on to the account. An address nobody confirmed is invited by the operator (aiyori invite). " +
			"Where the person still has a passkey, they can also link it themselves in their account. " +
			"If it is not, change its address under People; the sign-on then creates a new account.\n",
		"invitation.subject": "You are invited to Aiyori",
		"invitation.body": "You are invited to Aiyori at %[1]s.\n\n" +
			"Open this link to create your account with a passkey:\n%[2]s\n\n" +
			"The link works once, until %[3]s UTC. If you did not expect it, ignore this mail.\n",
		"sign_on_linked.subject": "A sign-on was linked to your Aiyori account",
		"sign_on_linked.body": "Signing in with %[2]q was linked to your account at %[1]s.\n\n" +
			"If you did not link it, tell an admin at once: they can disable your account and remove the link.\n",
		"recovery.subject": "Get back into your Aiyori account",
		"recovery.body": "An admin of Aiyori at %[1]s sent you a link to get back into your account, " +
			"for when you can no longer sign in the way you did.\n\n" +
			"Open this link and add a passkey, or sign in with your organization if Aiyori asks you to:\n%[2]s\n\n" +
			"The link works once, until %[3]s UTC. If you did not ask for it, ignore this mail and tell an admin.\n",
		"passkey_added.subject": "A passkey was added to your Aiyori account",
		"passkey_added.body": "The passkey %[2]q was added to your account at %[1]s.\n\n" +
			"If you did not add it, tell an admin at once: they can disable your account and remove the passkey.\n",
		"address_changed.subject": "The address of your Aiyori account changed",
		"address_changed.body": "Your identity provider changed the email address of your account at %[1]s; this address no longer belongs to it.\n\n" +
			"If you did not expect this, tell an admin of Aiyori and your IT department.\n",
		"api_key_created.subject": "An API key was created for your Aiyori account",
		"api_key_created.body": "The API key %[2]q was created for your account at %[1]s. It acts for you within its scopes.\n\n" +
			"If you did not create it, revoke it in your settings under API keys and tell an admin.\n",
		"oauth_consented.subject": "A tool was connected to your Aiyori account",
		"oauth_consented.body": "%[2]q was connected over MCP to one of your service accounts at %[1]s. It acts as that account within the scopes you granted.\n\n" +
			"If you did not connect it, revoke it in your settings under API keys and tell an admin.\n",
		"owner_access_requested.subject": "A connected tool asks to read for you in Aiyori",
		"owner_access_requested.body": "%[2]q asks to read with your memberships at %[1]s. It reads nothing for you until you decide.\n\n" +
			"Open Aiyori to see what it asks for and why, and to allow or refuse it. The request lapses after 24 hours.\n",
		"oauth_scopes_added.subject": "A connected tool was given more access in Aiyori",
		"oauth_scopes_added.body": "%[2]q, connected over MCP to one of your service accounts at %[1]s, was given more scopes, " +
			"or your own message to it now counts as your yes to read for you.\n\n" +
			"If you did not grant this, revoke it in your settings under API keys and tell an admin.\n",
		"owner_access_standing.subject": "A connected tool may read for you in Aiyori",
		"owner_access_standing.body": "%[2]q may read with your memberships at %[1]s until its grant ends.\n\n" +
			"If you did not allow this, end it in your settings under API keys and tell an admin.\n",
		"oauth_client_registered.subject": "An MCP client was registered in Aiyori",
		"oauth_client_registered.body": "An admin registered the MCP client %[2]q at %[1]s. People may connect it to their service accounts.\n\n" +
			"If no admin meant to, delete it in the workspace administration.\n",
		"oauth_client_changed.subject": "An MCP client was changed in Aiyori",
		"oauth_client_changed.body": "An admin changed the MCP client %[2]q at %[1]s: its name or the addresses it returns to.\n\n" +
			"If no admin meant to, delete it in the workspace administration.\n",
	},
	"de": { //nolint:gosec // as "en"
		"sign_on_refused.subject": "Eine Anmeldung wurde abgelehnt, weil ein Aiyori-Konto ihre Adresse hat",
		"sign_on_refused.body": "Die Anmeldung mit %[2]q unter %[1]s hat die Adresse %[3]s bestätigt, die bereits ein Konto hat. " +
			"Die Anmeldung wurde abgelehnt: Eine Adresse wird nie mit einem Konto verbunden, das einen Zugang hat oder hatte.\n\n" +
			"Gehört das Konto dieser Person, laden Sie die Adresse unter Personen ein: Wer die zugesandte Einladung öffnet und sich mit diesem Anbieter anmeldet, " +
			"verknüpft die Anmeldung mit dem Konto. Eine unbestätigte Adresse lädt der Betreiber ein (aiyori invite). " +
			"Hat die Person noch einen Passkey, kann sie die Anmeldung auch selbst in ihrem Konto verknüpfen. " +
			"Gehört es ihr nicht, ändern Sie seine Adresse unter Personen; die Anmeldung legt dann ein neues Konto an.\n",
		"invitation.subject": "Sie sind zu Aiyori eingeladen",
		"invitation.body": "Sie sind zu Aiyori unter %[1]s eingeladen.\n\n" +
			"Öffnen Sie diesen Link, um Ihr Konto mit einem Passkey anzulegen:\n%[2]s\n\n" +
			"Der Link funktioniert einmal, bis %[3]s UTC. Wenn Sie ihn nicht erwartet haben, ignorieren Sie diese E-Mail.\n",
		"sign_on_linked.subject": "Mit Ihrem Aiyori-Konto wurde eine Anmeldung verknüpft",
		"sign_on_linked.body": "Die Anmeldung mit %[2]q wurde mit Ihrem Konto unter %[1]s verknüpft.\n\n" +
			"Wenn Sie sie nicht verknüpft haben, informieren Sie sofort einen Admin: Er kann Ihr Konto deaktivieren und die Verknüpfung entfernen.\n",
		"recovery.subject": "Wieder Zugang zu Ihrem Aiyori-Konto",
		"recovery.body": "Ein Admin von Aiyori unter %[1]s hat Ihnen einen Link gesendet, mit dem Sie wieder Zugang zu Ihrem Konto erhalten, " +
			"falls Sie sich nicht mehr wie bisher anmelden können.\n\n" +
			"Öffnen Sie diesen Link und fügen Sie einen Passkey hinzu, oder melden Sie sich per Single Sign-on an, wenn Aiyori Sie darum bittet:\n%[2]s\n\n" +
			"Der Link gilt einmal, bis %[3]s UTC. Wenn Sie ihn nicht angefordert haben, ignorieren Sie diese E-Mail und informieren Sie einen Admin.\n",
		"passkey_added.subject": "Ihrem Aiyori-Konto wurde ein Passkey hinzugefügt",
		"passkey_added.body": "Der Passkey %[2]q wurde Ihrem Konto unter %[1]s hinzugefügt.\n\n" +
			"Wenn Sie ihn nicht hinzugefügt haben, informieren Sie sofort einen Admin: Er kann Ihr Konto deaktivieren und den Passkey entfernen.\n",
		"address_changed.subject": "Die Adresse Ihres Aiyori-Kontos wurde geändert",
		"address_changed.body": "Ihr Identitätsanbieter hat die E-Mail-Adresse Ihres Kontos unter %[1]s geändert; diese Adresse gehört nicht mehr dazu.\n\n" +
			"Wenn Sie das nicht erwartet haben, informieren Sie einen Admin von Aiyori und Ihre IT-Abteilung.\n",
		"api_key_created.subject": "Für Ihr Aiyori-Konto wurde ein API-Schlüssel erstellt",
		"api_key_created.body": "Der API-Schlüssel %[2]q wurde für Ihr Konto unter %[1]s erstellt. Er handelt in seinen Bereichen für Sie.\n\n" +
			"Wenn Sie ihn nicht erstellt haben, widerrufen Sie ihn in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.\n",
		"oauth_consented.subject": "Mit Ihrem Aiyori-Konto wurde ein Werkzeug verbunden",
		"oauth_consented.body": "%[2]q wurde unter %[1]s über MCP mit einem Ihrer Dienstkonten verbunden. " +
			"Es handelt als dieses Konto in den Bereichen, die Sie gewährt haben.\n\n" +
			"Wenn Sie es nicht verbunden haben, widerrufen Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.\n",
		"owner_access_requested.subject": "Ein verbundenes Werkzeug möchte in Aiyori für Sie lesen",
		"owner_access_requested.body": "%[2]q möchte unter %[1]s mit Ihren Mitgliedschaften lesen. Es liest nichts für Sie, bis Sie entscheiden.\n\n" +
			"Öffnen Sie Aiyori, um zu sehen, was es wozu möchte, und es zu erlauben oder abzulehnen. Die Anfrage verfällt nach 24 Stunden.\n",
		"oauth_scopes_added.subject": "Ein verbundenes Werkzeug hat in Aiyori mehr Zugriff erhalten",
		"oauth_scopes_added.body": "%[2]q, unter %[1]s über MCP mit einem Ihrer Dienstkonten verbunden, hat mehr Bereiche erhalten, " +
			"oder Ihre eigene Nachricht an es gilt nun als Ihre Zustimmung, für Sie zu lesen.\n\n" +
			"Wenn Sie das nicht gewährt haben, widerrufen Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.\n",
		"owner_access_standing.subject": "Ein verbundenes Werkzeug darf in Aiyori für Sie lesen",
		"owner_access_standing.body": "%[2]q darf unter %[1]s mit Ihren Mitgliedschaften lesen, bis seine Freigabe endet.\n\n" +
			"Wenn Sie das nicht erlaubt haben, beenden Sie es in Ihren Einstellungen unter API-Schlüssel und informieren Sie einen Admin.\n",
		"oauth_client_registered.subject": "In Aiyori wurde ein MCP-Client registriert",
		"oauth_client_registered.body": "Ein Admin hat unter %[1]s den MCP-Client %[2]q registriert. Personen können ihn mit ihren Dienstkonten verbinden.\n\n" +
			"Wenn das kein Admin wollte, löschen Sie ihn in der Verwaltung des Arbeitsbereichs.\n",
		"oauth_client_changed.subject": "In Aiyori wurde ein MCP-Client geändert",
		"oauth_client_changed.body": "Ein Admin hat unter %[1]s den MCP-Client %[2]q geändert: seinen Namen oder die Adressen, zu denen er zurückkehrt.\n\n" +
			"Wenn das kein Admin wollte, löschen Sie ihn in der Verwaltung des Arbeitsbereichs.\n",
	},
	"es": { //nolint:gosec // as "en"
		"sign_on_refused.subject": "Se ha rechazado un inicio de sesión porque una cuenta de Aiyori tiene su dirección",
		"sign_on_refused.body": "El inicio de sesión con %[2]q en %[1]s ha verificado la dirección %[3]s, que ya tiene una cuenta. " +
			"Se ha rechazado: una dirección nunca se une a una cuenta que tiene o ha tenido un acceso.\n\n" +
			"Si la cuenta es de esa persona, invite la dirección en Personas: al abrir la invitación enviada e iniciar sesión con este proveedor, " +
			"el inicio de sesión se vincula a la cuenta. Una dirección no confirmada la invita el operador (aiyori invite). " +
			"Si la persona aún tiene una llave de acceso, también puede vincularlo ella misma en su cuenta. " +
			"Si no lo es, cambie su dirección en Personas; el inicio de sesión creará entonces una cuenta nueva.\n",
		"invitation.subject": "Está invitado a Aiyori",
		"invitation.body": "Está invitado a Aiyori en %[1]s.\n\n" +
			"Abra este enlace para crear su cuenta con una llave de acceso:\n%[2]s\n\n" +
			"El enlace funciona una vez, hasta las %[3]s UTC. Si no lo esperaba, ignore este correo.\n",
		"sign_on_linked.subject": "Se ha vinculado un inicio de sesión a su cuenta de Aiyori",
		"sign_on_linked.body": "Se ha vinculado el inicio de sesión con %[2]q a su cuenta en %[1]s.\n\n" +
			"Si no lo ha vinculado usted, informe de inmediato a un administrador: puede desactivar su cuenta y quitar el vínculo.\n",
		"recovery.subject": "Recupere el acceso a su cuenta de Aiyori",
		"recovery.body": "Un administrador de Aiyori en %[1]s le ha enviado un enlace para recuperar el acceso a su cuenta, " +
			"por si ya no puede iniciar sesión como antes.\n\n" +
			"Abra este enlace y añada una llave de acceso, o inicie sesión con su organización si Aiyori se lo pide:\n%[2]s\n\n" +
			"El enlace sirve una vez, hasta el %[3]s UTC. Si no lo ha pedido, ignore este correo e informe a un administrador.\n",
		"passkey_added.subject": "Se ha añadido una llave de acceso a su cuenta de Aiyori",
		"passkey_added.body": "Se ha añadido la llave de acceso %[2]q a su cuenta en %[1]s.\n\n" +
			"Si no la ha añadido usted, informe de inmediato a un administrador: puede desactivar su cuenta y quitar la llave de acceso.\n",
		"address_changed.subject": "La dirección de su cuenta de Aiyori ha cambiado",
		"address_changed.body": "Su proveedor de identidad ha cambiado la dirección de correo de su cuenta en %[1]s; esta dirección ya no le pertenece.\n\n" +
			"Si no lo esperaba, informe a un administrador de Aiyori y a su departamento de TI.\n",
		"api_key_created.subject": "Se ha creado una clave de API para su cuenta de Aiyori",
		"api_key_created.body": "Se ha creado la clave de API %[2]q para su cuenta en %[1]s. Actúa en su nombre dentro de sus permisos.\n\n" +
			"Si no la ha creado usted, revóquela en su configuración, en Claves de API, e informe a un administrador.\n",
		"oauth_consented.subject": "Se ha conectado una herramienta a su cuenta de Aiyori",
		"oauth_consented.body": "%[2]q se ha conectado por MCP a una de sus cuentas de servicio en %[1]s. " +
			"Actúa como esa cuenta dentro de los permisos que usted concedió.\n\n" +
			"Si no la ha conectado usted, revóquela en su configuración, en Claves de API, e informe a un administrador.\n",
		"owner_access_requested.subject": "Una herramienta conectada pide leer en su nombre en Aiyori",
		"owner_access_requested.body": "%[2]q pide leer con sus membresías en %[1]s. No lee nada en su nombre hasta que usted decida.\n\n" +
			"Abra Aiyori para ver qué pide y por qué, y para permitirlo o rechazarlo. La solicitud caduca a las 24 horas.\n",
		"oauth_scopes_added.subject": "Una herramienta conectada ha recibido más acceso en Aiyori",
		"oauth_scopes_added.body": "%[2]q, conectada por MCP a una de sus cuentas de servicio en %[1]s, ha recibido más permisos, " +
			"o su propio mensaje a ella cuenta ahora como su consentimiento para leer en su nombre.\n\n" +
			"Si no lo ha concedido usted, revóquela en su configuración, en Claves de API, e informe a un administrador.\n",
		"owner_access_standing.subject": "Una herramienta conectada puede leer en su nombre en Aiyori",
		"owner_access_standing.body": "%[2]q puede leer con sus membresías en %[1]s hasta que termine su concesión.\n\n" +
			"Si no lo ha permitido usted, termínelo en su configuración, en Claves de API, e informe a un administrador.\n",
		"oauth_client_registered.subject": "Se ha registrado una aplicación MCP en Aiyori",
		"oauth_client_registered.body": "Un administrador ha registrado la aplicación MCP %[2]q en %[1]s. " +
			"Las personas pueden conectarla a sus cuentas de servicio.\n\n" +
			"Si ningún administrador lo pretendía, elimínela en la administración del espacio de trabajo.\n",
		"oauth_client_changed.subject": "Se ha cambiado una aplicación MCP en Aiyori",
		"oauth_client_changed.body": "Un administrador ha cambiado la aplicación MCP %[2]q en %[1]s: su nombre o las direcciones a las que vuelve.\n\n" +
			"Si ningún administrador lo pretendía, elimínela en la administración del espacio de trabajo.\n",
	},
}
