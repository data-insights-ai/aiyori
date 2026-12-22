# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Sourced by every script that runs Compose on a host (deploy.sh,
# backup.sh, restore-test.sh, schedule.sh); they set here to
# deploy/compose. It also reads their backups (backup_read) and keeps
# them from overlapping (host_lock).
#
# compose runs docker compose with the files this host needs: compose.yaml,
# and traefik.yaml when deploy/compose/.env sets TRAEFIK_NETWORK to a
# value (deploy/OPERATIONS.md, Behind a reverse proxy). Without the
# overlay web publishes PUBLIC_PORT itself, which behind Traefik is
# Traefik's 443, so no script leaves it to the person running it. .env is
# only read with grep, never sourced: a TRAEFIK_NETWORK set only in the
# environment, or written empty, is no Traefik host. A caller that sets
# compose_timeout (as timeout(1) takes it) has docker compose stopped
# after that long. POSIX sh, as an operator sources this file in their
# own shell for compose_image.
compose() {
	compose_traefik=$(compose_setting TRAEFIK_NETWORK)
	if [ -n "$compose_traefik" ]; then
		set -- -f "$here/traefik.yaml" "$@"
	fi
	AIYORI_MOUNTS_CERTS=$(compose_mounts "$here/certs.json") \
		AIYORI_MOUNTS_POSTGRES=$(compose_mounts "$here"/postgres/*) \
		AIYORI_MOUNTS_REDIS=$(compose_mounts "$here"/redis/*) \
		AIYORI_MOUNTS_SANDBOX=$(compose_mounts "$here"/opensandbox/*) \
		AIYORI_MOUNTS_PROMETHEUS=$(compose_mounts "$here"/prometheus/*) \
		AIYORI_MOUNTS_COLLECTOR=$(compose_mounts "$here"/collector/*) \
		AIYORI_STATE=${state:-${AIYORI_STATE:-$here/.state}} ${compose_timeout:+timeout "$compose_timeout"} docker compose -f "$here/compose.yaml" "$@"
}

# compose_setting <name> prints the value deploy/compose/.env gives name,
# nothing without the file. The last assignment counts, as in Compose;
# quotes and blanks are not part of the value.
compose_setting() {
	if [ -f "$here/.env" ]; then
		sed -n "s/^\(export \)\{0,1\}$1=//p" "$here/.env" | tail -n 1 | tr -d "\"' \t"
	fi
}

# compose_adopt <name> <value> <where it comes from> gives name the value
# in deploy/compose/.env, unless the file sets it already.
compose_adopt() {
	[ -n "$2" ] && [ -z "$(compose_setting "$1")" ] || return 0
	[ ! -s "$here/.env" ] || [ -z "$(tail -c 1 "$here/.env")" ] || echo >>"$here/.env"
	printf '%s=%s\n' "$1" "$2" >>"$here/.env"
	echo "$1=$2 in $here/.env, from $3"
}

# schedule_settings are the settings of the host's schedule
# (schedule.sh) that travel with a backup: backup.sh writes them into it
# and deploy.sh restore gives them to a host that sets none. BACKUP_ROOT is
# the host's own, the WAL archive is turned on in its database, and who may
# read a backup is never taken from one.
# shellcheck disable=SC2034 # read by the scripts that source this file
schedule_settings="BACKUP_TIME BACKUP_KEEP_DAYS BACKUP_COPY_TO BACKUP_MAX_AGE_HOURS"

# metrics_write <file> puts stdin into .state/metrics/<file>, which
# node-exporter (another user, whose textfile collector reads only *.prom)
# serves to Prometheus. Written under another name and renamed, so it is
# never read half; a directory that cannot be written fails.
metrics_write() {
	metrics_dir=${state:-${AIYORI_STATE:-$here/.state}}/metrics
	mkdir -p "$metrics_dir" && chmod 0755 "$metrics_dir" && metrics_new=$(mktemp "$metrics_dir/.$1.XXXXXX") || return 1
	cat >"$metrics_new" && chmod 0644 "$metrics_new" && mv -f "$metrics_new" "$metrics_dir/$1" ||
		{ rm -f "$metrics_new"; return 1; }
}

# compose_mounts <file>... prints the checksum of the files a service
# mounts from deploy/compose, its label aiyori.mounted-files. A release
# replaces those files, and a running container keeps the one it started
# with; the changed label makes `up` recreate the service. A missing file
# counts as empty.
compose_mounts() {
	{ cat -- "$@" 2>/dev/null || :; } | cksum | cut -d ' ' -f 1
}

# compose_image <service> reads the output of `docker compose config` on
# stdin and prints that service's image. `config --images <service>` is no
# way to get it: Compose prints the images of the service's dependencies
# too. The canonical output has the services at two spaces under
# `services:` and their keys at four; anything but exactly one image fails.
compose_image() {
	awk -v svc="$1" '
		/^[^ ]/ { top = $0; in_svc = 0; next }
		top == "services:" && /^  [^ ]/ { in_svc = ($0 == "  " svc ":"); next }
		in_svc && /^    image: / { image = substr($0, 12); gsub(/^["\047]|["\047]$/, "", image); n++ }
		END {
			if (n != 1 || image == "") { printf "compose_image: service %s has %d images\n", svc, n > "/dev/stderr"; exit 1 }
			print image
		}'
}

# backup_read <backup dir> <file> prints a file of a backup.sh backup:
# <file>.age decrypted with the age identity file BACKUP_IDENTITY, which
# the operator keeps off the host and supplies for a restore, or <file>
# as it is in a backup taken with BACKUP_UNENCRYPTED=yes.
backup_read() {
	if [ -f "$1/$2.age" ]; then
		[ -r "${BACKUP_IDENTITY:-}" ] || { echo "backup_read: $1 is encrypted: set BACKUP_IDENTITY to the age identity file" >&2; return 1; }
		age --decrypt --identity "$BACKUP_IDENTITY" "$1/$2.age"
	else
		cat -- "$1/$2"
	fi
}

# backup_secrets_check <backup dir> reads the secrets part of a backup.sh
# backup to its end and prints how many secrets it holds. It fails unless
# the part is the directory secrets/ with regular files directly in it:
# age does not authenticate the sender, so whoever may write the backup
# store can craft a part, and a link or device in it would make the
# restore or secrets.sh write elsewhere, or Compose mount a host file.
# A tar that fails adds a line that is no such entry.
backup_secrets_check() {
	backup_read "$1" secrets.tar.gz | { tar -tvzf - || echo "! a part tar cannot read"; } | awk '
		{ type = substr($1, 1, 1); name = $NF }
		type == "d" && (name == "secrets/" || name == "secrets") { next }
		type == "-" && name ~ /^secrets\/[^\/]+$/ && name !~ /^secrets\/\.\.?$/ { n++; next }
		{ bad = 1 }
		END { if (bad || n == 0) exit 1; print n }' ||
		{ echo "backup_secrets: the secrets of $1 do not decrypt, or hold more than regular files in secrets/ (BACKUP_IDENTITY)" >&2; return 1; }
}

# restore_secrets <backup dir> <state dir> puts the secrets of a backup.sh
# backup (secrets.tar.gz.age) into <state dir>/secrets: the keys its
# database and attachments were sealed with. A host without secrets gets
# the backup's. A host whose secrets hold the backup's unchanged (a newer
# release may have added some, secrets.sh never replaces one) keeps its
# own. A host whose secrets differ, as after a rotation since the backup,
# whose retired key the backup's data may need, gets the backup's: its
# own are moved aside to <state dir>/secrets.replaced-<time>, never
# deleted, and the message names them. redis_users_acl and
# redis_exporter_passwords are not compared: secrets.sh writes them anew
# from the passwords on every start. A backup without the part (taken
# with BACKUP_UNENCRYPTED=yes or by 0.3.0) leaves the host's secrets;
# a host without any then fails. Nothing changes before the part has
# passed backup_secrets_check, unpacked whole and been checked again on
# the disk: a real directory of regular files, owned by whoever restores,
# readable by them alone until secrets.sh sets the modes the containers
# need. It is unpacked into the state directory, next to the secrets,
# never elsewhere. Nothing is printed of a secret.
restore_secrets() {
	if [ ! -f "$1/secrets.tar.gz.age" ]; then
		[ -d "$2/secrets" ] || { echo "restore_secrets: $1 holds no secrets and $2/secrets is missing: put back the copy kept apart" >&2; return 1; }
		echo "restore_secrets: $1 holds no secrets; $2/secrets stay as they are" >&2
		return 0
	fi
	backup_secrets_check "$1" >/dev/null || return 1
	(
		umask 077
		mkdir -p "$2"
		unpacked=$(mktemp -d "$2/secrets.restore.XXXXXX")
		trap 'rm -rf "$unpacked"' EXIT
		backup_read "$1" secrets.tar.gz | tar -xzf - -C "$unpacked" --no-same-owner secrets &&
			[ -d "$unpacked/secrets" ] && [ ! -L "$unpacked/secrets" ] &&
			[ -z "$(find "$unpacked/secrets" -mindepth 1 ! -type f)" ] &&
			chmod -R go= "$unpacked/secrets" ||
			{ echo "restore_secrets: the secrets of $1 do not unpack as regular files in secrets/" >&2; exit 1; }
		if [ ! -d "$2/secrets" ]; then
			mv "$unpacked/secrets" "$2/secrets"
			echo "restore_secrets: put the secrets of $1 into $2/secrets" >&2
			exit 0
		fi
		for f in "$unpacked"/secrets/*; do
			case ${f##*/} in redis_users_acl | redis_exporter_passwords) continue ;; esac
			if ! cmp -s "$f" "$2/secrets/${f##*/}"; then
				aside=$2/secrets.replaced-$(date +%Y%m%dT%H%M%S)
				mv "$2/secrets" "$aside"
				mv "$unpacked/secrets" "$2/secrets"
				echo "restore_secrets: the secrets of $1 replace the host's, which differed; the host's are in $aside" >&2
				exit 0
			fi
		done
		echo "restore_secrets: $2/secrets hold those of $1; kept" >&2
	)
}

# host_lock <name>: one of deploy.sh's install, release, rollback, restore,
# start and audit, backup.sh and the scheduled jobs (schedule.sh) at a time on a
# host, so a daily backup never runs into a release's stop, unpack or
# rollback. The lock is flock(1) on .state/lock, held by file descriptor
# 9 until the process ends; the scripts it starts inherit it and
# AIYORI_LOCKED, so a nested deploy.sh or backup.sh does not wait for its
# own caller. A second caller waits up to AIYORI_LOCK_WAIT seconds
# (default 7200) and then fails. A host without flock (macOS, where only
# `make dev-up` runs) takes no lock.
host_lock() {
	[ -z "${AIYORI_LOCKED:-}" ] || return 0
	command -v flock >/dev/null 2>&1 || return 0
	host_lock_dir=${state:-${AIYORI_STATE:-$here/.state}}
	(umask 077 && mkdir -p "$host_lock_dir") && exec 9>>"$host_lock_dir/lock" || return 1
	if ! flock -n 9; then
		echo "$1: waiting for another deploy.sh or backup.sh on this host ($host_lock_dir/lock)" >&2
		flock -w "${AIYORI_LOCK_WAIT:-7200}" 9 ||
			{ echo "$1: another deploy.sh or backup.sh still runs on this host after ${AIYORI_LOCK_WAIT:-7200}s" >&2; return 1; }
	fi
	AIYORI_LOCKED=1
	export AIYORI_LOCKED
}
