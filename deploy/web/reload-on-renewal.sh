#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Makes Caddy load its certificates again when they were renewed: the
# workload certificate the certs role or cert-manager renews and, on
# Kubernetes, the public one PUBLIC_TLS names from /run/public-tls (the
# admin endpoint listens only inside this container). Then runs Caddy
# with the kind of its certificate.
set -eu
# The kind of PUBLIC_TLS, which picks the Caddyfile's certificate snippet:
# an e-mail address is ACME, anything else (internal, a certificate and
# key) Caddy's tls directive as it is. A path or a pair of them (a slash
# or a space) is never an address, whatever it contains.
case "${PUBLIC_TLS:-internal}" in
*/* | *" "*) PUBLIC_TLS_KIND=tls ;;
*@*.*) PUBLIC_TLS_KIND=acme ;;
*) PUBLIC_TLS_KIND=tls ;;
esac
export PUBLIC_TLS_KIND
certs() { cat /run/certs/tls.crt /run/public-tls/tls.crt 2>/dev/null | sha256sum; }
(
	old=$(certs)
	while sleep 60; do
		new=$(certs)
		if [ "$new" != "$old" ] && caddy reload --config /etc/caddy/Caddyfile --force >/dev/null 2>&1; then
			old=$new
		fi
	done
) &
exec caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
