#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Starts Alertmanager with this host's configuration, which it reads from
# no environment itself: every alert as mail to ALERT_MAIL_TO (addresses,
# comma-separated) through the SMTP server the api mails through
# (SMTP_HOST, SMTP_PORT, SMTP_TLS, SMTP_USERNAME, SMTP_FROM and the
# password in SMTP_PASSWORD_FILE), again every hour while a page fires and
# every 12 hours while a ticket does, and once more when it ends. Without
# ALERT_MAIL_TO or SMTP_HOST it sends nothing; the alerts still show in
# Prometheus. A test host's MAIL_RECIPIENT_ALLOWLIST holds for alerts too:
# an address not on it stops the start (deploy/OPERATIONS.md, Monitoring).
set -eu

# refuse <name> <value> <pattern>: the value has a character the pattern
# does not allow, which could end its quoted YAML string.
refuse() {
	case "$2" in
	*[!$3]*) echo "alertmanager.sh: $1 may hold only the characters $3" >&2; exit 1 ;;
	esac
}

to=$(printf %s "${ALERT_MAIL_TO:-}" | tr -d ' ')
receiver="  - name: mail"
if [ -n "$to" ] && [ -n "${SMTP_HOST:-}" ]; then
	refuse ALERT_MAIL_TO "$to" 'A-Za-z0-9@._+,-'
	refuse SMTP_HOST "$SMTP_HOST" 'A-Za-z0-9.-'
	refuse SMTP_PORT "${SMTP_PORT:-465}" '0-9'
	refuse SMTP_FROM "${SMTP_FROM:-}" 'A-Za-z0-9@._+<> -'
	refuse SMTP_USERNAME "${SMTP_USERNAME:-}" 'A-Za-z0-9@._+-'
	allowed=",$(printf %s "${MAIL_RECIPIENT_ALLOWLIST:-}" | tr -d ' '),"
	if [ "$allowed" != ",," ]; then
		for address in $(printf %s "$to" | tr ',' ' '); do
			case "$allowed" in
			*",$address,"*) ;;
			*) echo "alertmanager.sh: $address is not on MAIL_RECIPIENT_ALLOWLIST" >&2; exit 1 ;;
			esac
		done
	fi
	case "${SMTP_TLS:-implicit}" in
	implicit) tls="smtp_force_implicit_tls: true" ;;
	starttls) tls="smtp_require_tls: true" ;;
	*) echo "alertmanager.sh: SMTP_TLS must be implicit or starttls" >&2; exit 1 ;;
	esac
	auth=
	if [ -n "${SMTP_USERNAME:-}" ]; then
		auth="  smtp_auth_username: \"$SMTP_USERNAME\"
  smtp_auth_password_file: $SMTP_PASSWORD_FILE"
	fi
	global="global:
  smtp_smarthost: \"$SMTP_HOST:${SMTP_PORT:-465}\"
  smtp_from: \"${SMTP_FROM:-}\"
  $tls
$auth"
	receiver="$receiver
    email_configs:
      - to: \"$to\"
        send_resolved: true"
fi

cat >/tmp/alertmanager.yml <<YAML
${global:-}
route:
  receiver: mail
  group_by: [alertname]
  group_wait: 30s
  group_interval: 5m
  repeat_interval: 12h
  routes:
    - matchers: ['severity="page"']
      repeat_interval: 1h
receivers:
$receiver
YAML

exec alertmanager --config.file=/tmp/alertmanager.yml --storage.path=/alertmanager \
	--web.listen-address=:9093 --web.config.file=/etc/alertmanager/web.yml --cluster.listen-address=
