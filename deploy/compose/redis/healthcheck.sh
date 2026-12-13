#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
set -eu
REDISCLI_AUTH=$(cat /run/secrets/redis_ops_password) redis-cli --tls -h redis \
	--cacert /run/certs/ca.crt --cert /run/certs/tls.crt --key /run/certs/tls.key \
	--user ops PING | grep -qx PONG
