#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Creates the secrets a Compose host needs, once, under the state directory
# (default deploy/compose/.state/secrets, gitignored). Existing secrets are
# kept. Certificates are not secrets of this script: the certs role issues
# them. Nothing here is ever printed.
set -eu

state=${1:-$(dirname "$0")/.state}
dir="$state/secrets"
case "$state" in
	"" | /) echo "secrets.sh: refusing state directory '$state'" >&2; exit 1 ;;
esac
umask 077
mkdir -p "$dir"

secret() {
	[ -s "$dir/$1" ] || openssl rand -hex 32 | tr -d '\n' >"$dir/$1"
}

# The image entrypoint needs a superuser password to initialise the data
# directory; pg_hba.conf allows no password login, so it is never used.
secret postgres_password
secret redis_api_password
secret redis_work_password
secret redis_ops_password
secret redis_exporter_password
# The key that encrypts attachments at rest (AES-256, 64 hex digits).
# Losing it loses every file; each backup carries it, encrypted
# (backup.sh).
secret storage_encryption_key
# The audit log's keys (64 hex digits each): one seals its HMAC chain, so
# an entry changed or removed in the database shows (only the api holds
# it), the other signs its page cursors. Losing the chain key leaves the
# old entries unverifiable; each backup carries it, encrypted
# (backup.sh).
secret audit_chain_key
secret audit_cursor_key
# The key that names the workspace paths a model chose in audit entries
# by a keyed hash, held by the api and the work role (64 hex digits). Not
# the chain key, which only the api holds (ADR 0011).
secret audit_target_key
# Retention of the audit log (ADR 0016): the key that seals the record of
# what audit-prune removed (64 hex digits; the api and audit-prune hold it),
# and the Ed25519 pair with which the api signs a cut and audit-prune checks
# it, so the login that deletes needs no chain key and cannot cut on its own.
secret audit_retention_key
[ -s "$dir/audit_cut_signing_key" ] ||
	openssl genpkey -algorithm ed25519 -out "$dir/audit_cut_signing_key" 2>/dev/null
[ -s "$dir/audit_cut_verifying_key" ] ||
	openssl pkey -in "$dir/audit_cut_signing_key" -pubout -out "$dir/audit_cut_verifying_key" 2>/dev/null
# The chain keys it had before, newest first, one per line: they verify
# the entries they sealed. Empty until the first rotation
# (deploy/OPERATIONS.md); never generated, never overwritten.
[ -e "$dir/audit_chain_keys_older" ] || : >"$dir/audit_chain_keys_older"
# The key with which the work role calls each OpenSandbox server, one per
# server, so a server's key opens no other (64 hex digits; docs/explanation/agent-tools.md). A
# new one takes effect when the server and the work role restart.
secret opensandbox_1_api_key
secret opensandbox_2_api_key
secret opensandbox_internet_1_api_key
secret opensandbox_internet_2_api_key
# The secret the work role signs the proxy credential of a run that may
# reach Aiyori's own address with, and sandbox-proxy verifies it with
# (64 hex digits; docs/explanation/agent-tools.md). A new one takes effect when both restart.
secret sandbox_proxy_secret
# The key the signing secrets of outgoing webhooks and slash commands are
# derived from (HMAC-SHA256, 64 hex digits). A new one changes every
# secret: receivers need the new ones (internal/modules/integrations/README.md).
secret integration_key
# The key-encryption key that wraps the data key of each secret the api
# stores and opens (AES-256, 64 hex digits): the single sign-on providers'
# client secrets, the other secrets admins configure and the built-in
# connectors' and meeting feeds' tokens (docs/explanation/sign-on.md, the api only).
secret secrets_kek
# The AI keys' X25519 pair (docs/explanation/assistants.md#who-pays): the api seals the AI provider keys
# and the remote connectors' tokens with the public key and cannot open
# them; only the work role holds the private key. Losing a key loses its
# secrets: admins and owners enter them again. Each backup carries
# secrets_kek, the private key and their older keys, encrypted (backup.sh).
[ -s "$dir/ai_keys_private_key" ] ||
	openssl genpkey -algorithm x25519 -out "$dir/ai_keys_private_key" 2>/dev/null
[ -s "$dir/ai_keys_public_key" ] ||
	openssl pkey -in "$dir/ai_keys_private_key" -pubout -out "$dir/ai_keys_public_key" 2>/dev/null
# The keys each had before, newest first (hex lines; PEM blocks for the
# private keys): they open what they sealed until `aiyori rekey` has
# re-wrapped it. ai_keys_kek is the symmetric key the pair replaced, kept
# where an installation had one. Empty until the first rotation
# (deploy/OPERATIONS.md); never generated, never overwritten.
for older in secrets_keks_older ai_keys_private_keys_older ai_keys_kek ai_keys_keks_older; do
	[ -e "$dir/$older" ] || : >"$dir/$older"
done

# The configured organization key of AI_PROVIDER, the test hosts' fallback
# while admins have stored no organization key of that provider (docs/explanation/assistants.md#who-pays).
# Optional: the file stays empty until the operator writes the key into it
# (deploy/OPERATIONS.md). Never generated, never overwritten.
[ -e "$dir/ai_organization_key" ] || : >"$dir/ai_organization_key"

# The VAPID key the api signs web push with (P-256, PKCS #8; RFC 8292).
# Browsers subscribe to its public key: a new one leaves every
# subscription unusable until each browser subscribes again.
[ -s "$dir/vapid_private_key" ] ||
	openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$dir/vapid_private_key" 2>/dev/null

# The password of the operator's SMTP server for the email digest.
# Optional: the file stays empty until the operator writes it
# (deploy/OPERATIONS.md). Never generated, never overwritten.
[ -e "$dir/smtp_password" ] || : >"$dir/smtp_password"

# The key that signs realtime connection tokens (P-256, PKCS #8). It stays
# on this host; a new one only ends the connections of the moment.
[ -s "$dir/realtime_signing_key" ] ||
	openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$dir/realtime_signing_key" 2>/dev/null

hash() { printf '%s' "$(cat "$dir/$1")" | openssl dgst -sha256 -r | cut -d' ' -f1; }

# Redis ACL users: the default user is off; api may use the keys and
# channels Aiyori needs but no administrative or dangerous command except
# INFO memory (+info|memory, what rho-kit samples for the Redis memory
# alerts in deploy/compose/prometheus/rules.tmpl.yml); work
# only the spend of AI keys (assistant:spend:*: read, keep, add to it in a
# script), its announcement of the fallback key (assistant:fallback) and
# the answers of slash commands it streams (assistant:command-answer:*),
# the questions of the workspace search it embeds (assistant:search:*:
# take a question, push its vector back), the model calls running per
# person or channel across work replicas (assistant:runs:*: leases in a
# sorted set, in scripts on Redis's clock), the caps of agent invocations
# a wake counts against (ratelimit:keyed:agent-invocations-per-*: the
# api's keyed limiters, read and set in a script) and no channel; ops may only
# reload the certificate and answer the health check; redis-exporter may
# only ping and read INFO and the latest latency, no key and no channel.
cat >"$dir/redis_users_acl" <<ACL
user default off
user api on #$(hash redis_api_password) ~* &* +@all -@admin -@dangerous +info|memory
user work on #$(hash redis_work_password) resetchannels ~assistant:spend:* ~assistant:fallback ~assistant:command-answer:* ~assistant:search:* ~assistant:runs:* ~ratelimit:keyed:agent-invocations-per-asker:* ~ratelimit:keyed:agent-invocations-per-channel:* -@all +hello +client|setinfo +ping +get +set +del +exists +incrby +eval +evalsha +getdel +rpush +pexpire +zadd +zrem +zcard +zscore +zremrangebyscore +time
user ops on #$(hash redis_ops_password) -@all +config|set +ping
user redis-exporter on #$(hash redis_exporter_password) resetchannels -@all +ping +info +latency|latest
ACL

# redis-exporter reads its password from a JSON map of the address it
# scrapes, with its user, to the password (--redis.password-file), so the
# map is written again from redis_exporter_password on every run and a new
# password reaches the ACL and the exporter alike. The generator writes
# hex digits; a password written by hand is escaped for JSON, and one with
# a character outside printable ASCII is refused.
exporter_password=$(cat "$dir/redis_exporter_password")
if [ "$(printf '%s' "$exporter_password" | LC_ALL=C tr -d '[:print:]' | wc -c)" -ne 0 ]; then
	echo "secrets.sh: redis_exporter_password holds a character outside printable ASCII" >&2
	exit 1
fi
printf '{"rediss://redis-exporter@redis:6379":"%s"}' \
	"$(printf '%s' "$exporter_password" | sed 's/[\\"]/\\&/g')" >"$dir/redis_exporter_passwords"

# The containers run as other users and read these files through bind
# mounts; the directory itself stays private to the operator.
chmod 0644 "$dir"/*
chmod 0700 "$dir"

# backup.sh records each complete backup in metrics, which node-exporter
# mounts read-only (BackupTooOld). Made here, before any `compose up`, it
# is the operator's; Docker would make a missing one as root. One the
# operator cannot write is left as it is and named: the backups still
# work, only their time goes unrecorded. host.prom marks a Compose host,
# whose backups are its own to schedule (BackupNotScheduled); a cluster has
# no such file.
metrics="$state/metrics"
[ -d "$metrics" ] || mkdir -m 0755 "$metrics"
[ ! -w "$metrics" ] || {
	printf '%s\n' "# HELP aiyori_compose_host Always 1 on a Compose host." "# TYPE aiyori_compose_host gauge" "aiyori_compose_host 1" >"$metrics/.host.prom"
	chmod 0644 "$metrics/.host.prom"
	mv -f "$metrics/.host.prom" "$metrics/host.prom"
}
[ -w "$metrics" ] || echo "secrets.sh: $metrics is not writable for $(id -un): backup.sh cannot record its backups and BackupTooOld fires; chown it to $(id -un)" >&2
