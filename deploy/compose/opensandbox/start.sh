#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Starts an OpenSandbox server (docs/explanation/agent-tools.md): writes its address on
# sandbox-control and its sandboxes' network into server.toml, and hands
# it its API key from the secret file: the server reads the key only from
# its environment, and set here it never shows in `docker inspect`
# (deploy/compose/hardening_test.go).
set -eu
case "$SANDBOX_HOST$SANDBOX_NETWORK" in
*[!a-z0-9.-]*) echo "start.sh: SANDBOX_HOST or SANDBOX_NETWORK is not a plain name" >&2; exit 1 ;;
esac
sed -e "s/@HOST@/$SANDBOX_HOST/" -e "s/@NETWORK@/$SANDBOX_NETWORK/" /etc/opensandbox/server.toml >/tmp/config.toml
OPENSANDBOX_SERVER_API_KEY=$(cat "$OPENSANDBOX_SERVER_API_KEY_FILE")
export OPENSANDBOX_SERVER_API_KEY
unset OPENSANDBOX_SERVER_API_KEY_FILE
exec opensandbox-server --config /tmp/config.toml
