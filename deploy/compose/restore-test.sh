#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Proves that a backup of backup.sh restores, without touching the host's
# stack: it checks the checksums, restores the database into a throwaway
# PostgreSQL of the stack's own image (no network, data in memory, the
# logins of init.sql), compares the migration versions with those the
# backup recorded, prints the rows of every table, and reads the
# attachments archive and the secrets to their end. Exit status 0 means
# the backup restores (deploy/OPERATIONS.md, Backup and restore). An
# encrypted backup needs BACKUP_IDENTITY, the age identity file it was
# encrypted to.
#
#   BACKUP_IDENTITY=~/aiyori-backup.key deploy/compose/restore-test.sh /var/backups/aiyori/2026-11-27
set -euo pipefail

backup=${1:-}
if [ -z "$backup" ] || [ ! -f "$backup/SHA256SUMS" ]; then
	echo "usage: restore-test.sh <backup directory>" >&2
	exit 1
fi
here=$(cd "$(dirname "$0")" && pwd)
backup=$(cd "$backup" && pwd)
(cd "$backup" && sha256sum --quiet -c SHA256SUMS)

# shellcheck source=compose.sh
. "$here/compose.sh"
image=$(compose config | compose_image postgres)
name=aiyori-restore-test-$$
cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT INT TERM

# shellcheck source=throwaway-postgres.sh
. "$here/throwaway-postgres.sh"
throwaway_postgres "$name" "$image"

backup_read "$backup" database.dump | docker exec -i "$name" pg_restore -U postgres -d aiyori --exit-on-error --single-transaction

psql_test() { docker exec -i "$name" psql -U postgres -d aiyori -v ON_ERROR_STOP=1 -Atq "$@"; }
restored=$(psql_test <<'SQL'
SELECT format('SELECT %L || '' '' || coalesce(max(version_id), 0) FROM public.%I WHERE is_applied', tablename, tablename)
FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE '%\_migrations' ORDER BY tablename
\gexec
SELECT 'jobs.river_migration ' || coalesce(max(version), 0) FROM jobs.river_migration;
SQL
)
if [ "$restored" != "$(cat "$backup/versions.txt")" ]; then
	echo "restore-test.sh: the restored migration versions differ from the backup's:" >&2
	printf '%s\n' "$restored" >&2
	exit 1
fi

echo "rows per table:"
psql_test <<'SQL'
SELECT format('SELECT %L || '' '' || count(*) FROM %I.%I', n.nspname || '.' || c.relname, n.nspname, c.relname)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
ORDER BY 1
\gexec
SQL

if [ -f "$backup/attachments.tar.gz.age" ] || [ -f "$backup/attachments.tar.gz" ]; then
	# Reading the whole archive is the check: a damaged one fails here.
	list=$(mktemp)
	trap 'rm -f "$list"; cleanup' EXIT INT TERM
	backup_read "$backup" attachments.tar.gz | tar -tzf - >"$list"
	echo "attachments: $(wc -l <"$list" | tr -d ' ') entries"
fi
# The secrets: read to their end and counted, never printed; a part with
# anything but regular files in secrets/ fails.
if [ -f "$backup/secrets.tar.gz.age" ]; then
	secrets=$(backup_secrets_check "$backup")
	echo "secrets: $secrets files"
else
	echo "secrets: none in this backup; it restores only with the copy kept apart"
fi
echo "restore-test.sh: $backup restores"
