#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Starts the blackbox exporter with the host's public name in its probe
# (blackbox.yml), which reads no environment itself.
set -eu
case "$PUBLIC_HOST" in
"" | *[!A-Za-z0-9.-]*) echo "blackbox.sh: PUBLIC_HOST is not a host name" >&2; exit 1 ;;
esac
sed "s/@PUBLIC_HOST@/$PUBLIC_HOST/" /etc/blackbox_exporter/blackbox.yml >/tmp/blackbox.yml
exec blackbox_exporter --config.file=/tmp/blackbox.yml --web.listen-address=:9115 --web.config.file=/etc/blackbox_exporter/web.yml
