#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Moves the data of the PostgreSQL major before into the image's own, in a
# container of that image on the postgres volume; deploy.sh runs it
# (postgres_upgrade). The volume holds one directory per major
# (<major>/docker), so the data before stays as it was: it is the way back
# until a later release removes it (forget others).
#
#   upgrade.sh plan             prints "upgrade" when there is data to move
#   upgrade.sh run              moves it, with the server before unpacked
#                               in <major before>/server
#   upgrade.sh forget own       removes the image's own major's data
#   upgrade.sh forget others    removes every other major's
#
# pg_upgrade copies the tables' files and keeps the transaction ids, which
# the clients' cursors and the conversations' heads hold (ADR 0032); a dump
# would start them over.
set -eu

base=${UPGRADE_BASE:-/var/lib/postgresql}
major=$PG_MAJOR
own=$base/$major
before=$base/$((major - 1))

# control identifies the state a major's data was last left in: PostgreSQL
# writes this file at every checkpoint, so it changes when a server ran.
control() { cksum <"$1/docker/global/pg_control"; }

plan() {
	[ -f "$before/docker/PG_VERSION" ] || return 0
	if [ -f "$own/docker/PG_VERSION" ]; then
		# Moved already, and the server before did not run since.
		[ "$(sed -n 1p "$own/upgraded-from" 2>/dev/null)" != "$(control "$before")" ] || return 0
		# It ran since, and this one never did: the move is stale.
		[ "$(sed -n 2p "$own/upgraded-from" 2>/dev/null)" = "$(control "$own")" ] || {
			echo "upgrade.sh: PostgreSQL $((major - 1)) and $major both ran since the data was moved, so each may hold what the other lacks: restore a backup (deploy.sh restore), which replaces both" >&2
			return 1
		}
	fi
	echo upgrade
}

# server <bin> <data> <command>...: runs the command while that server
# runs, reached over the container's own socket alone.
server() {
	bin=$1 data=$2
	shift 2
	"$bin/pg_ctl" -D "$data" -w -t 600 -l /tmp/server.log -o "-c listen_addresses='' -c unix_socket_directories=/tmp -c archive_mode=off" start >>/tmp/pg_ctl.log 2>&1 ||
		{ cat /tmp/server.log >&2; return 1; }
	status=0
	"$@" || status=$?
	"$bin/pg_ctl" -D "$data" -w -t 600 -m fast stop >/dev/null || return 1
	return "$status"
}

# rows prints every table of every database with its number of rows.
rows() {
	psql -h /tmp -U postgres -d postgres -XAtq -v ON_ERROR_STOP=1 -c 'SELECT datname FROM pg_database WHERE datallowconn ORDER BY 1' >/tmp/databases || return 1
	while IFS= read -r db; do
		psql -h /tmp -U postgres -d "$db" -XAtq -v ON_ERROR_STOP=1 -c "
			SELECT current_database(), n.nspname, c.relname,
				(xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I.%I', n.nspname, c.relname), false, true, '')))[1]
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema') ORDER BY 1, 2, 3" </dev/null || return 1
	done </tmp/databases
}

# extensions brings the extensions' own objects to the versions of the
# image, as pg_upgrade asks for in a script when there is one.
extensions() {
	[ ! -f /tmp/upgrade/update_extensions.sql ] || psql -h /tmp -U postgres -d postgres -Xq -v ON_ERROR_STOP=1 -f /tmp/upgrade/update_extensions.sql || return 1
	rows
}

run() {
	old=$before/docker old_bin=$before/server/bin new=$own/new
	drop "$own"
	mkdir -p "$new" /tmp/upgrade
	chmod 700 "$new"
	need=$(($(du -sk "$old" | cut -f 1) * 11 / 10 + 524288))
	free=$(df -Pk "$base" | awk 'NR == 2 { print $4 }')
	[ "$free" -gt "$need" ] || {
		echo "upgrade.sh: the copy for PostgreSQL $major needs $((need / 1024)) MB beside the data, and the disk has $((free / 1024)) MB free" >&2
		return 1
	}
	# A server that was cut off recovers and stops here, as pg_upgrade
	# takes only data that was shut down.
	server "$old_bin" "$old" rows >/tmp/rows.before
	checksums=--data-checksums
	"$old_bin/pg_controldata" -D "$old" | grep -q '^Data page checksum version: *0$' && checksums=--no-data-checksums
	initdb -D "$new" -U postgres "$checksums" --auth-local=trust --auth-host=scram-sha-256 >/tmp/initdb.log 2>&1 || { cat /tmp/initdb.log >&2; return 1; }
	(cd /tmp/upgrade && pg_upgrade --old-bindir "$old_bin" --new-bindir /usr/local/bin --old-datadir "$old" --new-datadir "$new" \
		--username postgres --socketdir /tmp --jobs 2 --copy >/tmp/pg_upgrade.log 2>&1) || {
		tail -n 40 /tmp/pg_upgrade.log >&2
		find "$new/pg_upgrade_output.d" -name '*.log' -exec tail -n 20 {} + >&2 2>/dev/null || true
		return 1
	}
	server /usr/local/bin "$new" extensions >/tmp/rows.after
	cmp -s /tmp/rows.before /tmp/rows.after || {
		echo "upgrade.sh: tables differ after the upgrade (before <, after >):" >&2
		diff /tmp/rows.before /tmp/rows.after >&2 || true
		return 1
	}
	# What ALTER SYSTEM set (the WAL archive), but for settings gone in 19.
	grep -vE '^(io_workers|escape_string_warning|standard_conforming_strings) *=' "$old/postgresql.auto.conf" >"$new/postgresql.auto.conf" || true
	rm -rf "$before/server"
	# The record before the data takes its name: control of both, as here.
	{ control "$before"; cksum <"$new/global/pg_control"; } >"$own/upgraded-from"
	sync
	mv "$new" "$own/docker"
	sync
	echo "upgrade.sh: moved $(wc -l </tmp/rows.after | tr -d ' ') tables from PostgreSQL $((major - 1)) to $major"
}

# drop removes a directory whole or not at all, as far as plan reads it.
drop() {
	rm -rf "$1.dropped"
	[ ! -d "$1" ] || mv "$1" "$1.dropped"
	rm -rf "$1.dropped"
}

forget() {
	case ${1:-} in
	own) drop "$own" ;;
	others)
		rm -rf "$own/server"
		for dir in "$base"/[0-9]*; do
			[ "$dir" = "$own" ] || [ ! -d "$dir" ] || { drop "$dir" && echo "upgrade.sh: removed the data of PostgreSQL ${dir##*/}"; }
		done ;;
	*) return 2 ;;
	esac
}

case ${1:-} in
plan) plan ;;
run) run ;;
forget) forget "${2:-}" ;;
*) echo "usage: upgrade.sh plan | run | forget own|others" >&2; exit 2 ;;
esac
