#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Makes Redis load its certificate again when the certs role renewed it,
# then runs Redis. The ops ACL user may run nothing but CONFIG SET and PING.
set -eu
cert=/run/certs/tls.crt
cli() {
	REDISCLI_AUTH=$(cat /run/secrets/redis_ops_password) redis-cli --tls -h redis \
		--cacert /run/certs/ca.crt --cert "$cert" --key /run/certs/tls.key --user ops "$@"
}
(
	old=$(sha256sum "$cert")
	while sleep 60; do
		new=$(sha256sum "$cert")
		if [ "$new" != "$old" ] && cli CONFIG SET tls-cert-file "$cert" tls-key-file /run/certs/tls.key >/dev/null; then
			old=$new
		fi
	done
) &
exec redis-server /etc/redis/redis.conf
