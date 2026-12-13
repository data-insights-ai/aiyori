#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Reloads PostgreSQL when the certs role renewed its certificate, then
# hands over to the image's entrypoint.
set -eu
cert=/run/certs/tls.crt
(
	old=$(sha256sum "$cert")
	while sleep 60; do
		new=$(sha256sum "$cert")
		if [ "$new" != "$old" ] && pg_ctl reload -D "$PGDATA" >/dev/null; then
			old=$new
		fi
	done
) &
exec docker-entrypoint.sh "$@"
