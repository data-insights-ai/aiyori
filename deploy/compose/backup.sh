#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Backs up a Compose host into a new directory: the database as a
# pg_dump archive, the attachments volume (ciphertext) as a tar archive,
# the host's secrets (.state/secrets) as a tar archive, all encrypted
# with age to the operator's public keys, and a manifest with their
# checksums and the migration versions the dump holds. Each backup so
# carries the keys its own data was sealed with; only the age identity
# is kept apart (deploy/OPERATIONS.md, Backup and restore, ADR 0036).
# Beside them lies what belongs to that database and deploy.sh restore
# and rollback put back with it, none of it a secret: the release the host
# runs (release), the head of the audit chain verified last (audit-head)
# and the schedule's settings (schedule.env). restore-test.sh checks it. A
# backup that fails or is stopped leaves nothing behind.
#
#   deploy/compose/backup.sh /var/backups/aiyori/$(date +%F)
#
# The public keys are the age recipients file BACKUP_RECIPIENTS, by
# default .state/backup-recipients.txt. Without one it refuses, unless
# BACKUP_UNENCRYPTED=yes (both from the environment or, for the
# scheduled runs, which have no other, deploy/compose/.env): then the dump and the archive lie in plaintext,
# a copy off the host carries every message and account, and the secrets
# are left out, never written in plaintext.
#
# A complete backup records its time in .state/metrics/backup.prom, which
# node-exporter serves to Prometheus: the alert BackupTooOld fires when
# the last one is older than BACKUP_MAX_AGE_HOURS (default 26, the daily
# run of schedule.sh with slack), read from the environment or
# deploy/compose/.env. It waits while a deploy.sh release runs (host_lock).
set -euo pipefail

out=${1:-}
case "$out" in
	"" | /) echo "usage: backup.sh <new directory>" >&2; exit 1 ;;
esac
if [ -e "$out" ] || [ -L "$out" ]; then
	echo "backup.sh: $out exists; a backup goes into a new directory" >&2
	exit 1
fi
here=$(cd "$(dirname "$0")" && pwd)
state=${AIYORI_STATE:-$here/.state}
# shellcheck source=compose.sh
. "$here/compose.sh"
recipients=${BACKUP_RECIPIENTS:-$(compose_setting BACKUP_RECIPIENTS)}
recipients=${recipients:-$state/backup-recipients.txt}
unencrypted=${BACKUP_UNENCRYPTED:-$(compose_setting BACKUP_UNENCRYPTED)}
if [ "$unencrypted" = yes ]; then
	echo "backup.sh: BACKUP_UNENCRYPTED=yes: the backup is not encrypted" >&2
	echo "backup.sh: BACKUP_UNENCRYPTED=yes: the secrets are left out of it; keep a copy of $state/secrets apart" >&2
	sealed=""
	seal() { cat; }
elif [ -s "$recipients" ]; then
	sealed=.age
	seal() { age --encrypt --recipients-file "$recipients"; }
else
	echo "backup.sh: no age recipients in $recipients: write the operator's public key there (deploy/OPERATIONS.md, Backup and restore)" >&2
	exit 1
fi
if [ -n "$sealed" ] && [ ! -d "$state/secrets" ]; then
	echo "backup.sh: no secrets in $state/secrets: this host has never started" >&2
	exit 1
fi
# Only regular files directly in a real directory, as secrets.sh makes
# them: a restore refuses anything else (backup_secrets_check).
if [ -n "$sealed" ] && { [ -L "$state/secrets" ] || [ -n "$(find "$state/secrets" -mindepth 1 ! -type f)" ]; }; then
	echo "backup.sh: $state/secrets holds more than regular files; a restore would refuse them" >&2
	exit 1
fi
host_lock backup.sh
psql_ops() { compose exec -T postgres psql -U postgres -d aiyori -v ON_ERROR_STOP=1 -Atq "$@"; }
max_age=${BACKUP_MAX_AGE_HOURS:-$(compose_setting BACKUP_MAX_AGE_HOURS)}
max_age=${max_age:-26}
case "$max_age" in
	"" | *[!0-9]* | 0*) echo "backup.sh: BACKUP_MAX_AGE_HOURS is $max_age, want whole hours above 0" >&2; exit 1 ;;
esac

umask 077
mkdir -p "$(dirname "$out")"
mkdir "$out"
complete=""
trap '[ -n "$complete" ] || rm -rf "$out"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# The highest applied migration of every set, from the goose version
# tables in public (internal/app/migrations) and River's own.
versions() {
	psql_ops <<'SQL'
SELECT format('SELECT %L || '' '' || coalesce(max(version_id), 0) FROM public.%I WHERE is_applied', tablename, tablename)
FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE '%\_migrations' ORDER BY tablename
\gexec
SELECT 'jobs.river_migration ' || coalesce(max(version), 0) FROM jobs.river_migration;
SQL
}

before=$(versions)
# One consistent snapshot of the whole database; the archive keeps owners
# and grants, which the logins of init.sql need on the restored host. It
# leaves out pgvector's schema and extension: init.sql creates them as
# superuser before the restore, which would fail on them otherwise.
compose exec -T postgres pg_dump -U postgres -d aiyori --format=custom --exclude-schema=pgvector | seal >"$out/database.dump$sealed"
after=$(versions)
if [ "$before" != "$after" ]; then
	echo "backup.sh: a migration ran during the backup; run it again" >&2
	exit 1
fi
printf '%s\n' "$after" >"$out/versions.txt"

# The files after the database: a row of the dump whose file was purged in
# between answers 404 after a restore, a file without a row is never served.
# Hosts with STORAGE=s3 have no volume; the bucket's versioning backs them up.
# No log driver: the archive goes to stdout, which Docker's json-file log
# would otherwise keep a second, several times larger copy of on the disk.
if docker volume inspect aiyori_attachments >/dev/null 2>&1; then
	image=$(compose config | compose_image postgres)
	docker run --rm --log-driver none --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
		--user 65532:65532 -v aiyori_attachments:/a:ro "$image" \
		tar -C /a -czf - . | seal >"$out/attachments.tar.gz$sealed"
fi

# The secrets last: a key rotated during the backup is then in it as the
# current key, with the one before among the older keys, so both the
# values sealed before and after open. tar writes only into age, so no
# plaintext copy lands on the disk; a plaintext backup leaves them out.
if [ -n "$sealed" ]; then
	tar -C "$state" -czf - secrets | seal >"$out/secrets.tar.gz$sealed"
fi

[ ! -s "$state/release" ] || cat "$state/release" >"$out/release"
[ ! -s "$state/audit-head" ] || cat "$state/audit-head" >"$out/audit-head"
for name in $schedule_settings; do
	value=$(compose_setting "$name")
	[ -z "$value" ] || printf '%s=%s\n' "$name" "$value"
done >"$out/schedule.env"

# Over what lies on the disk, the ciphertext: a copy is checked without
# the identity.
sums=$(cd "$out" && sha256sum -- *)
printf "%s\n" "$sums" >"$out/SHA256SUMS"
complete=1

# Only a complete backup gets here. One that cannot record its time is
# still good; it says so, and BackupTooOld fires.
printf '%s\n' \
	"# HELP aiyori_backup_last_success_timestamp_seconds When backup.sh last completed a backup, its checksums written." \
	"# TYPE aiyori_backup_last_success_timestamp_seconds gauge" \
	"aiyori_backup_last_success_timestamp_seconds $(date +%s)" \
	"# HELP aiyori_backup_max_age_seconds How old the last backup may get before BackupTooOld fires (BACKUP_MAX_AGE_HOURS)." \
	"# TYPE aiyori_backup_max_age_seconds gauge" \
	"aiyori_backup_max_age_seconds $((max_age * 3600))" | metrics_write backup.prom ||
	echo "backup.sh: the backup is complete, but its time could not be recorded in $state/metrics; BackupTooOld will fire" >&2
echo "backup.sh: $out"
