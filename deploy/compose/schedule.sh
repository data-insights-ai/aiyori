#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# The host's schedule: the daily backup, the monthly audit-verify and,
# when WAL_ARCHIVE_TO is set, the WAL archive and its weekly base backup
# (deploy/OPERATIONS.md, Backup and restore). deploy.sh install, release
# and start (on a host that has run a release) and `deploy.sh schedule`
# install it; no person writes a crontab line.
#
#   deploy/compose/schedule.sh install    # install or update the schedule
#   deploy/compose/schedule.sh run backup # backup.sh into BACKUP_ROOT/<date>, copy, prune
#   deploy/compose/schedule.sh run audit  # deploy.sh audit
#   deploy/compose/schedule.sh run wal    # archived WAL segments, encrypted, to WAL_ARCHIVE_TO
#   deploy/compose/schedule.sh run base   # a base backup the segments replay onto
#
# Run as root on a host with systemd, install writes timers and services
# named aiyori-* into /etc/systemd/system (root's, mode 0644; the journal
# keeps their output: journalctl -u aiyori-backup); otherwise a block
# between two markers in the crontab of the user who runs it, the
# operator who runs Compose (output to syslog, tag aiyori-backup). Either
# names this directory, and a new run replaces it, never adds a second.
# A crontab line the earlier instructions had the operator add by hand
# is removed, and the copy destination and keep days it named are taken
# into deploy/compose/.env, so the host neither backs up twice nor loses
# its copy off the host.
#
# This file stays on a host that rolls back to a release without it
# (unpack keeps files a release does not carry), so the schedule keeps
# running there with that release's backup.sh and deploy.sh.
#
# The settings come from deploy/compose/.env, which the timers and cron
# read when they run: BACKUP_TIME (HH:MM, default 03:15; systemd adds up
# to 30 minutes per host, cron a fixed offset from the host's name),
# BACKUP_ROOT (default /var/backups/aiyori), BACKUP_KEEP_DAYS (default
# 14), BACKUP_COPY_TO (an rsync destination, optional) and
# WAL_ARCHIVE_TO (an rsync destination; set, it turns the WAL jobs on).
set -euo pipefail

# Physical paths, no symlink in them: the ownership check (safe_paths)
# walks the directories the files really lie in, and the units and the
# crontab name those.
here=$(cd -P "$(dirname "$0")" && pwd -P)
root=$(cd -P "$here/../.." && pwd -P)
state=${AIYORI_STATE:-$here/.state}
# shellcheck source=compose.sh
. "$here/compose.sh"
# After a rollback the compose.sh of a release before this one may lack
# host_lock; that release's deploy.sh takes no lock either.
command -v host_lock >/dev/null 2>&1 || host_lock() { :; }
# Where systemd units go, and whether systemd runs; tests point both
# elsewhere.
units=${AIYORI_SYSTEMD_UNITS:-/etc/systemd/system}
systemd_run=${AIYORI_SYSTEMD_RUN:-/run/systemd/system}
begin="# BEGIN aiyori schedule ($here/schedule.sh install writes this block and replaces any edit)"
end="# END aiyori schedule"

# setting <name> <default>: the value deploy/compose/.env gives, or the
# default.
setting() {
	local value
	value=$(compose_setting "$1")
	printf '%s\n' "${value:-$2}"
}

# backup_root: BACKUP_ROOT, a directory of its own for the backups, since
# the daily run removes old entries in it: an absolute plain path at
# least two steps deep, not a system directory, a home directory or the
# host's own tree.
backup_root() {
	local dir real
	dir=$(setting BACKUP_ROOT /var/backups/aiyori)
	dir=${dir%/}
	if ! [[ $dir =~ ^(/[A-Za-z0-9_][A-Za-z0-9._-]*){2,}$ ]] || [[ /$dir/ == */../* || /$dir/ == */./* ]] ||
		[[ $dir =~ ^/(home|Users)/[^/]+$ ]] || [ "$dir" = "${HOME:-/}" ]; then
		echo "schedule.sh: BACKUP_ROOT is '$dir', want a directory of its own for the backups, such as /var/backups/aiyori" >&2
		exit 1
	fi
	# As named and, once it exists, where it really lies: a symlink must
	# not lead the removal elsewhere.
	real=$(cd -P "$dir" 2>/dev/null && pwd -P) || real=$dir
	for real in "$dir" "$real"; do
		case $real/ in
		/usr/* | /etc/* | /bin/* | /sbin/* | /lib*/* | /boot/* | /dev/* | /proc/* | /sys/* | /run/* | \
			/var/lib/ | /var/log/ | /var/tmp/ | /var/backups/ | /var/cache/ | /var/spool/ | /var/lib/docker/* | \
			/opt/ | /srv/ | /mnt/ | /media/ | /root/ | "$root"/*)
			echo "schedule.sh: BACKUP_ROOT is '$dir', a system directory or the host's own tree; want a directory of its own, such as /var/backups/aiyori" >&2
			exit 1
			;;
		esac
	done
	printf '%s\n' "$dir"
}

keep_days() {
	local days
	days=$(setting BACKUP_KEEP_DAYS 14)
	[[ $days =~ ^[1-9][0-9]{0,3}$ ]] || { echo "schedule.sh: BACKUP_KEEP_DAYS is '$days', want whole days above 0" >&2; exit 1; }
	printf '%s\n' "$days"
}

# destination <name>: an rsync destination setting, as one word rsync
# reads as a path or host:path, never as an option.
destination() {
	local dest
	dest=$(compose_setting "$1")
	[ -z "$dest" ] || [[ $dest =~ ^[A-Za-z0-9_.@~/][A-Za-z0-9_.@~/:+-]*$ ]] ||
		{ echo "schedule.sh: $1 is '$dest', want an rsync destination such as backup-host:aiyori/" >&2; exit 1; }
	printf '%s\n' "$dest"
}

recipients() {
	local file=${BACKUP_RECIPIENTS:-$state/backup-recipients.txt}
	[ -s "$file" ] || { echo "schedule.sh: no age recipients in $file (deploy/OPERATIONS.md, Backup and restore)" >&2; exit 1; }
	printf '%s\n' "$file"
}

# backup: backup.sh into a new directory of the day, then the copy off
# the host and the end of what is older than BACKUP_KEEP_DAYS, as the
# crontab line of the earlier instructions did.
run_backup() {
	local base dir copy keep
	host_lock schedule.sh
	base=$(backup_root)
	copy=$(destination BACKUP_COPY_TO)
	keep=$(keep_days)
	dir=$base/$(date +%F)
	[ ! -e "$dir" ] || dir=$dir-$(date +%H%M%S)
	"$here/backup.sh" "$dir"
	[ -z "$copy" ] || rsync -a --delete "$base/" "$copy"
	# Only what the backups put there: a directory of a day (YYYY-MM-DD,
	# also with a time or before a release) and a base backup.
	find "$base" -mindepth 1 -maxdepth 1 \( -name '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*' -o -name 'base-*' \) \
		-mtime "+$keep" -exec rm -rf {} +
}

run_audit() {
	host_lock schedule.sh
	"$here/deploy.sh" audit
}

# wal: each segment PostgreSQL archived into wal-archive (archive_command,
# deploy/OPERATIONS.md) over a minute ago, read out of the container,
# encrypted to the backup key on the host, removed from the volume, then
# moved to WAL_ARCHIVE_TO. It takes no lock: it only reads finished
# segments, and every 5 minutes must not wait for a release.
run_wal() {
	local dest rcpt out path name
	dest=$(destination WAL_ARCHIVE_TO)
	[ -n "$dest" ] || { echo "schedule.sh: WAL_ARCHIVE_TO is not set in $here/.env" >&2; exit 1; }
	rcpt=$(recipients)
	out=$(backup_root)-wal
	(umask 077 && mkdir -p "$out")
	for path in $(compose exec -T postgres find /var/lib/postgresql/wal-archive -maxdepth 1 -type f -mmin +1 ! -name '*.age'); do
		name=${path##*/}
		[[ $name =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || { echo "schedule.sh: skipped $path in wal-archive" >&2; continue; }
		compose exec -T postgres cat "/var/lib/postgresql/wal-archive/$name" |
			age --encrypt --recipients-file "$rcpt" >"$out/.$name.part"
		mv "$out/.$name.part" "$out/$name.age"
		compose exec -T postgres rm -f "/var/lib/postgresql/wal-archive/$name"
	done
	rsync -a --remove-source-files --include '*.age' --exclude '*' "$out/" "$dest"
}

# base: the weekly base backup the archived segments replay onto, into
# BACKUP_ROOT, which the daily run copies and prunes.
run_base() {
	local rcpt base file
	host_lock schedule.sh
	rcpt=$(recipients)
	base=$(backup_root)
	file=$base/base-$(date +%F).tar.gz.age
	(umask 077 && mkdir -p "$base")
	compose exec -T postgres pg_basebackup -U postgres -D - -Ft -X none -c fast | gzip |
		age --encrypt --recipients-file "$rcpt" >"$file.part"
	mv "$file.part" "$file"
}

# safe_paths: the schedule's path is a plain path cron and systemd take
# as one word. As root, everything a root job runs or reads is root's
# alone: the whole deploy/ tree (the scripts, upgrade.sh, compose.yaml,
# .env, the mounted configuration, .state), without a symlink, whose
# target would escape the check, and every directory above it,
# since a user who may write any of them gets root's code run or Compose
# started as they like. A directory above may be writable by others only
# with the sticky bit (/tmp), where no one else can rename it. Checked
# when the schedule is installed and again before each root run.
safe_paths() {
	local dir bad
	[[ $here =~ ^/[A-Za-z0-9._/+-]+$ ]] ||
		{ echo "schedule.sh: $here holds a character cron or systemd would misread; install Aiyori under a plain path" >&2; return 1; }
	[ "$(id -u)" = 0 ] || return 0
	bad=$(find -P "$root/deploy" \( -type l -o ! -user "$EUID" -o -perm -020 -o -perm -002 \) -print 2>&1 | head -n 1)
	dir=$root
	while [ -z "$bad" ]; do
		if [ -n "$(find -P "$dir" -maxdepth 0 \( \( ! -user 0 ! -user "$EUID" \) -o \( \( -perm -020 -o -perm -002 \) ! -perm -1000 \) \))" ]; then
			bad=$dir
		fi
		[ "$dir" != / ] || break
		dir=$(dirname "$dir")
	done
	[ -z "$bad" ] || {
		echo "schedule.sh: $bad is not root's alone; a root schedule would run what another user can write (chown -R root, chmod -R go-w)" >&2
		return 1
	}
}

# at <minutes after BACKUP_TIME> prints "minute hour" for cron. cron has
# no randomized delay, so each host adds a fixed offset of up to 29
# minutes from its name: hosts that copy to one place do not all start
# at once.
at() {
	local time hh mm total
	time=$(backup_time)
	hh=${time%:*} mm=${time#*:}
	total=$(( (10#$hh * 60 + 10#$mm + $1 + $(uname -n | cksum | cut -d ' ' -f 1) % 30) % 1440 ))
	printf '%d %d\n' $((total % 60)) $((total / 60))
}

backup_time() {
	local time
	time=$(setting BACKUP_TIME 03:15)
	[[ $time =~ ^([01][0-9]|2[0-3]):[0-5][0-9]$ ]] || { echo "schedule.sh: BACKUP_TIME is '$time', want HH:MM" >&2; exit 1; }
	printf '%s\n' "$time"
}

# cron_block <wal>: the crontab block, output to syslog through logger
# where the host has it.
cron_block() {
	local job log
	printf '%s\n' "$begin"
	for job in "$(at 0) * * * backup" "$(at 75) 1 * * audit" ${1:+"*/5 * * * * wal"} ${1:+"$(at 45) * * 0 base"}; do
		log=""
		! command -v logger >/dev/null 2>&1 || log=" 2>&1 | logger -t aiyori-${job##* }"
		printf '%s %s/schedule.sh run %s%s\n' "${job% *}" "$here" "${job##* }" "$log"
	done
	printf '%s\n' "$end"
}

# cron_clean <wal>: a crontab without this schedule's block and without
# the lines the earlier instructions had the operator add by hand: the
# daily backup.sh into /var/backups/aiyori with its comment, a deploy.sh
# audit, and, when this schedule takes over the WAL archive, its two
# lines and their comments.
cron_clean() {
	awk -v begin="$begin" -v end="$end" -v wal="$1" '
		index($0, "# BEGIN aiyori schedule") == 1 { skip = 1; next }
		skip { if ($0 == end) skip = 0; next }
		$0 == "# crontab of the operator who runs Compose, in the directory that holds deploy/" { next }
		/deploy\/compose\/backup\.sh[ \t]+\/var\/backups\/aiyori\// { next }
		/^[^#].*deploy\/compose\/deploy\.sh[ \t]+audit/ { next }
		wal != "" && /^# every 5 minutes: encrypt the archived segments/ { next }
		wal != "" && /^# weekly: a base backup the segments replay onto/ { next }
		wal != "" && /wal-archive/ && /age -R/ { next }
		wal != "" && /pg_basebackup/ { next }
		{ print }'
}

# crontab_of <user> <crontab arguments...>: the crontab of user, or of
# the caller when user is empty.
crontab_of() {
	local user=$1
	shift
	if [ -n "$user" ]; then crontab -u "$user" "$@"; else crontab "$@"; fi
}

# cron_tables: the crontabs to look at: the caller's and, under sudo, the
# one of the user who called sudo, where the earlier instructions' line
# may be.
cron_tables() {
	command -v crontab >/dev/null 2>&1 || return 0
	echo "-"
	[ "$(id -u)" != 0 ] || [ -z "${SUDO_USER:-}" ] || [ "$SUDO_USER" = root ] || printf '%s\n' "$SUDO_USER"
}

# cron_write <user> <block>: the crontab cleaned and, when given, with the
# block at its end; written only when it changes.
cron_write() {
	local user=$1 block=$2 current new
	[ "$user" != - ] || user=""
	current=$(crontab_of "$user" -l 2>/dev/null) || current=""
	new=$(printf "%s\n" "$current" | cron_clean "$wal")
	[ -z "$block" ] || new=${new:+$new$'\n'}$block
	[ "$new" != "$current" ] || return 0
	printf '%s\n' "$new" | crontab_of "$user" -
	echo "schedule.sh: updated the crontab of ${user:-$(id -un)}"
}

# adopt: the settings the hand-made crontab lines named, taken into .env
# unless it sets them: the copy destination, the days kept and the WAL
# archive's destination.
adopt() {
	local lines="" user name value
	for user in $(cron_tables); do
		[ "$user" != - ] || user=""
		lines="$lines$(crontab_of "$user" -l 2>/dev/null | grep -v '^#' || true)
"
	done
	for name in BACKUP_COPY_TO BACKUP_KEEP_DAYS WAL_ARCHIVE_TO; do
		[ -z "$(compose_setting "$name")" ] || continue
		case $name in
		BACKUP_COPY_TO) value=$(printf '%s' "$lines" | sed -n 's#.*deploy/compose/backup\.sh[[:space:]][[:space:]]*/var/backups/aiyori/.*rsync -a --delete /var/backups/aiyori/[[:space:]][[:space:]]*\([^[:space:]]*\).*#\1#p') ;;
		BACKUP_KEEP_DAYS) value=$(printf '%s' "$lines" | sed -n 's#.*deploy/compose/backup\.sh[[:space:]][[:space:]]*/var/backups/aiyori/.*-mtime +\([0-9][0-9]*\).*#\1#p') ;;
		WAL_ARCHIVE_TO) value=$(printf '%s' "$lines" | sed -n "s#.*wal-archive.*--exclude '\\*' \\./[[:space:]][[:space:]]*\\([^[:space:]]*\\).*#\\1#p") ;;
		esac
		value=$(printf '%s\n' "$value" | head -n 1)
		[[ $value =~ ^[A-Za-z0-9_.@~/][A-Za-z0-9_.@~/:+-]*$ ]] || continue
		[ "$name" != BACKUP_KEEP_DAYS ] || [ "$value" != 14 ] || continue
		[ ! -s "$here/.env" ] || [ -z "$(tail -c 1 "$here/.env")" ] || echo >>"$here/.env"
		printf '%s=%s\n' "$name" "$value" >>"$here/.env"
		echo "schedule.sh: $name=$value in $here/.env, from the crontab line the schedule replaces"
	done
}

# mark: the time this host first had a schedule and the age BackupTooOld
# allows, for node-exporter (.state/metrics/schedule.prom). With them the
# alert fires on a host that never records a backup, once that age has
# passed since the schedule came; a fresh host stays quiet for that long.
# Written first, so a schedule that fails to install still alerts.
mark() {
	local dir=$state/metrics file since="" max_age tmp
	file=$dir/schedule.prom
	max_age=${BACKUP_MAX_AGE_HOURS:-$(compose_setting BACKUP_MAX_AGE_HOURS)}
	max_age=${max_age:-26}
	[[ $max_age =~ ^[1-9][0-9]*$ ]] || { echo "schedule.sh: BACKUP_MAX_AGE_HOURS is '$max_age', want whole hours above 0" >&2; exit 1; }
	[ ! -f "$file" ] || since=$(sed -n 's/^aiyori_backup_scheduled_timestamp_seconds \([0-9][0-9]*\)$/\1/p' "$file")
	since=${since:-$(date +%s)}
	mkdir -p "$dir"
	tmp=$(mktemp "$dir/.schedule.prom.XXXXXX")
	printf '%s\n' \
		"# HELP aiyori_backup_scheduled_timestamp_seconds When schedule.sh first installed the daily backup on this host." \
		"# TYPE aiyori_backup_scheduled_timestamp_seconds gauge" \
		"aiyori_backup_scheduled_timestamp_seconds $since" \
		"# HELP aiyori_backup_scheduled_max_age_seconds How long after that BackupTooOld fires while no backup is recorded (BACKUP_MAX_AGE_HOURS)." \
		"# TYPE aiyori_backup_scheduled_max_age_seconds gauge" \
		"aiyori_backup_scheduled_max_age_seconds $((max_age * 3600))" >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$file"
}

# unit <file> <content>: written only when it changes; changed=1 then.
unit() {
	[ "$(cat "$units/$1" 2>/dev/null)" != "$2" ] || return 0
	printf '%s\n' "$2" >"$units/.$1.new"
	chmod 0644 "$units/.$1.new"
	mv -f "$units/.$1.new" "$units/$1"
	changed=1
}

# timer <job> <description> <OnCalendar> <randomized delay> <persistent>
timer() {
	unit "aiyori-$1.service" "# Written by $here/schedule.sh install; a new run replaces it.
[Unit]
Description=Aiyori: $2
Documentation=https://github.com/data-insights-ai/aiyori/blob/main/deploy/OPERATIONS.md#backup-and-restore
After=docker.service

[Service]
Type=oneshot
ExecStart=$here/schedule.sh run $1"
	unit "aiyori-$1.timer" "# Written by $here/schedule.sh install; a new run replaces it.
[Unit]
Description=Aiyori: $2

[Timer]
OnCalendar=$3
RandomizedDelaySec=$4
FixedRandomDelay=true
Persistent=$5

[Install]
WantedBy=timers.target"
}

systemd_install() {
	local job time timers=()
	time=$(backup_time)
	changed=""
	umask 022
	timer backup "daily backup (backup.sh)" "*-*-* $time:00" 30min true
	timer audit "monthly audit-verify (deploy.sh audit)" "*-*-01 $time:00" 30min true
	timers=(aiyori-backup.timer aiyori-audit.timer)
	if [ -n "$wal" ]; then
		timer wal "WAL archive to WAL_ARCHIVE_TO" "*:0/5" 0 false
		timer base "weekly base backup for the WAL archive" "Sun *-*-* $time:00" 30min true
		timers+=(aiyori-wal.timer aiyori-base.timer)
	else
		for job in wal base; do
			[ -f "$units/aiyori-$job.timer" ] || continue
			systemctl disable --now "aiyori-$job.timer" >/dev/null 2>&1 || true
			rm -f "$units/aiyori-$job.timer" "$units/aiyori-$job.service"
			changed=1
		done
	fi
	if [ -n "$changed" ]; then
		systemctl daemon-reload
		systemctl enable "${timers[@]}" >/dev/null 2>&1
		systemctl restart "${timers[@]}"
		echo "schedule.sh: installed ${timers[*]} (systemctl list-timers 'aiyori-*')"
	else
		systemctl enable --now "${timers[@]}" >/dev/null 2>&1
	fi
}

install_schedule() {
	local user
	mark
	safe_paths
	adopt
	backup_root >/dev/null
	keep_days >/dev/null
	destination BACKUP_COPY_TO >/dev/null
	wal=$(destination WAL_ARCHIVE_TO)
	if [ "$(id -u)" = 0 ] && command -v systemctl >/dev/null 2>&1 && [ -d "$systemd_run" ]; then
		systemd_install
		for user in $(cron_tables); do cron_write "$user" ""; done
		return
	fi
	command -v crontab >/dev/null 2>&1 ||
		{ echo "schedule.sh: no crontab on this host and no systemd for $(id -un): install cron, or run deploy.sh as root on a host with systemd" >&2; exit 1; }
	for user in $(cron_tables); do
		if [ "$user" = - ]; then cron_write - "$(cron_block "$wal")"; else cron_write "$user" ""; fi
	done
	echo "schedule.sh: the schedule is in the crontab of $(id -un) (crontab -l)"
}

case "${1:-} ${2:-}" in
"install ") install_schedule ;;
"run backup" | "run audit" | "run wal" | "run base")
	# cron starts with a short PATH; docker, age and rsync may lie in
	# /usr/local/bin.
	PATH=$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/sbin
	safe_paths
	"run_$2"
	;;
*) echo "usage: schedule.sh install | run backup|audit|wal|base" >&2; exit 2 ;;
esac
