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
#   deploy/compose/schedule.sh prune <dir> # deploy.sh: only this one of the backups before a release stays
#
# Run as root on a host with systemd, install writes timers and services
# named aiyori-* into /etc/systemd/system (root's, mode 0644; the journal
# keeps their output: journalctl -u aiyori-backup); otherwise a block
# between two markers in the crontab of the user who runs it, the
# operator who runs Compose (output to syslog, tag aiyori-backup). Either
# names this directory, and a new run replaces it, never adds a second.
#
# A crontab line the instructions up to 0.4.3 had the operator add by
# hand is replaced only when it has exactly the documented shape and runs
# this host's deploy/ (hand_parse); what it named (the copy destination,
# the days kept, the WAL archive's destination, BACKUP_RECIPIENTS and
# BACKUP_UNENCRYPTED) goes into deploy/compose/.env first. A line of
# another shape that backs up this host stays, and the schedule then
# leaves the daily backup to it and says so: the host never backs up
# twice and never loses a copy off the host it had.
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
# crontab name those. tree is the deploy/ this script lies in, root the
# directory that holds it.
here=$(cd -P "$(dirname "$0")" && pwd -P)
tree=$(cd -P "$here/.." && pwd -P)
root=$(dirname "$tree")
state=${AIYORI_STATE:-$here/.state}
# shellcheck source=compose.sh
. "$here/compose.sh"
# release_pattern, the form of a release's tag (prune_releases); the same
# deploy/ tree, which safe_paths checks, holds it.
# shellcheck source=../upgrade.sh
. "$tree/upgrade.sh"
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

is_root() { [ "$(id -u)" = 0 ]; }

# loose <path> prints path when it is not this user's (or root's, for a
# directory above) or when group or others may write it; above, a
# sticky directory (/tmp) may be writable by others, as no one else can
# rename what lies in it.
loose() {
	if [ "${2:-}" = above ]; then
		find -P "$1" -maxdepth 0 \( \( ! -user 0 ! -user "$EUID" \) -o \( \( -perm -020 -o -perm -002 \) ! -perm -1000 \) \) -print
	else
		find -P "$1" -maxdepth 0 \( -type l -o ! -user "$EUID" -o -perm -020 -o -perm -002 \) -print
	fi
}

# above_alone <dir>: no directory from dir up to / is loose.
above_alone() {
	local dir=$1 found
	while :; do
		# A find that fails counts as loose: the gate never passes unchecked.
		if ! found=$(loose "$dir" above) || [ -n "$found" ]; then
			printf '%s\n' "$dir"
			return
		fi
		[ "$dir" != / ] || return 0
		dir=$(dirname "$dir")
	done
}

refuse_root() {
	echo "schedule.sh: $1 is not root's alone; a root schedule would run or write what another user can change (chown root, chmod go-w)" >&2
	exit 1
}

# safe_paths: the schedule's path is a plain path cron and systemd take
# as one word, and lies in a deploy/ tree. As root, everything a root job
# runs or reads is root's alone: the whole deploy/ tree (the scripts,
# upgrade.sh, compose.yaml, .env, the mounted configuration, .state),
# without a symlink, whose target would escape the check, and every
# directory above it, since a user who may write any of them gets root's
# code run or Compose started as they like. An entry writable by its
# group passes only when it is root's and its group is root's: no one
# but root could have written it. That is how bundles up to 0.4.3
# unpacked as root (root:root 0664 and 0775), which unpack tightens at
# the next release. This script never repairs a tree: a loose entry may
# have been changed already, so it is named, for the operator to check
# against the release, and refused. Checked when the schedule is
# installed and again before each root run.
safe_paths() {
	local bad gid
	[[ $here =~ ^/[A-Za-z0-9._/+-]+$ ]] ||
		{ echo "schedule.sh: $here holds a character cron or systemd would misread; install Aiyori under a plain path" >&2; exit 1; }
	[ "$(basename "$tree")" = deploy ] ||
		{ echo "schedule.sh: $here does not lie in a deploy/ tree (deploy/compose/schedule.sh)" >&2; exit 1; }
	is_root || return 0
	gid=$(id -g)
	# The decision rests on find's status, not on its output alone: a find
	# that fails refuses. The list of up to five is only for the message.
	bad=$(find -P "$tree" \( -type l -o ! -user "$EUID" -o -perm -002 -o \( -perm -020 ! -group "$gid" \) \) -print -quit) ||
		{ echo "schedule.sh: could not check $tree; a root schedule runs only what it checked" >&2; exit 1; }
	if [ -n "$bad" ]; then
		bad=$(find -P "$tree" \( -type l -o ! -user "$EUID" -o -perm -002 -o \( -perm -020 ! -group "$gid" \) \) -print 2>/dev/null | head -n 5) || :
		printf 'schedule.sh: a root schedule would run or read what another user may have changed; check these against the release (deploy/compose/deploy.sh verify, or deploy.sh release with the running release), then make them root:root without write for others:\n%s\n' "$bad" >&2
		exit 1
	fi
	bad=$(above_alone "$root")
	[ -z "$bad" ] || refuse_root "$bad"
}

# backup_root [suffix]: BACKUP_ROOT (with suffix, -wal), resolved once to
# where it really lies and used only so: a directory of its own for the
# backups, since the daily run removes old entries in it, so an absolute
# plain path at least two steps deep, not a system directory, a home
# directory or the host's own tree. As root it and every directory above
# it are root's alone (as for deploy/), so no one else can swap it for a
# link between this check and the removal.
backup_root() {
	local named dir parent real path found
	named=$(setting BACKUP_ROOT /var/backups/aiyori)
	named=${named%/}${1:-}
	[[ $named =~ ^(/[A-Za-z0-9_][A-Za-z0-9._-]*){2,}$ ]] ||
		{ echo "schedule.sh: BACKUP_ROOT is '$named', want a directory of its own for the backups, such as /var/backups/aiyori" >&2; exit 1; }
	[ ! -L "$named" ] || { echo "schedule.sh: BACKUP_ROOT $named is a symlink; name the directory itself" >&2; exit 1; }
	# The nearest directory above that exists and can be entered,
	# physically, and the rest as named. This runs in $(...), without
	# errexit: every failure exits by hand.
	parent=$named
	until [ -d "$parent" ] && real=$(cd -P "$parent" 2>/dev/null && pwd -P); do
		[ "$parent" != / ] || { echo "schedule.sh: BACKUP_ROOT $named lies nowhere this user can reach" >&2; exit 1; }
		parent=$(dirname "$parent")
	done
	dir=${real%/}${named#"$parent"}
	[[ $dir == /* ]] || dir=/$dir
	# Every rule holds for the path as named and where it really lies;
	# only the latter is used from here on.
	for path in "$named" "$dir"; do
		if [[ /$path/ == */../* || /$path/ == */./* ]] || [[ $path =~ ^(/System/Volumes/Data)?/(home|Users|private/var/root)/[^/]+$ ]] ||
			[ "$path" = "$(cd -P "${HOME:-/}" 2>/dev/null && pwd -P)" ] || [ "$path" = "${HOME:-/}" ]; then
			echo "schedule.sh: BACKUP_ROOT is '$named', want a directory of its own for the backups, such as /var/backups/aiyori" >&2
			exit 1
		fi
		case ${path#/private}/ in
		/usr/* | /etc/* | /bin/* | /sbin/* | /lib*/* | /boot/* | /dev/* | /proc/* | /sys/* | /run/* | \
			/var/lib/ | /var/log/ | /var/tmp/ | /var/backups/ | /var/cache/ | /var/spool/ | /var/lib/docker/* | \
			/opt/ | /srv/ | /mnt/ | /media/ | /root/ | "$tree"/* | "$root"/)
			echo "schedule.sh: BACKUP_ROOT is '$named', a system directory or the host's own tree; want a directory of its own, such as /var/backups/aiyori" >&2
			exit 1
			;;
		esac
		case $path/ in "$tree"/* | "$root"/)
			echo "schedule.sh: BACKUP_ROOT is '$named', inside the host's own tree; want a directory of its own, such as /var/backups/aiyori" >&2
			exit 1
			;;
		esac
	done
	if is_root; then
		if [ -e "$dir" ] || [ -L "$dir" ]; then
			if ! found=$(loose "$dir") || [ -n "$found" ]; then refuse_root "$dir"; fi
		fi
		parent=$(dirname "$dir")
		while [ ! -d "$parent" ]; do parent=$(dirname "$parent"); done
		parent=$(above_alone "$parent")
		[ -z "$parent" ] || refuse_root "$parent"
	fi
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
	[ -z "$dest" ] || plain "$dest" ||
		{ echo "schedule.sh: $1 is '$dest', want an rsync destination such as backup-host:aiyori/" >&2; exit 1; }
	printf '%s\n' "$dest"
}

plain() { [[ $1 =~ ^[A-Za-z0-9_.@~/][A-Za-z0-9_.@~/:+-]*$ ]]; }

# recipients: as backup.sh reads them, from the environment or .env.
recipients() {
	local file=${BACKUP_RECIPIENTS:-$(compose_setting BACKUP_RECIPIENTS)}
	file=${file:-$state/backup-recipients.txt}
	[ -s "$file" ] || { echo "schedule.sh: no age recipients in $file (deploy/OPERATIONS.md, Backup and restore)" >&2; exit 1; }
	printf '%s\n' "$file"
}

# record <file> <metric> <help> <watched> <status>: the time of the last
# run that succeeded, as metric into .state/metrics/<file> for
# node-exporter. A first run that fails records its own time, so the
# alert fires when runs keep failing from the start. With nothing
# watched (watched empty) the file goes.
record() {
	local file=$state/metrics/$1 metric=$2 last=""
	if [ -z "$4" ]; then rm -f "$file"; return; fi
	[ ! -f "$file" ] || last=$(sed -n "s/^$metric \\([0-9][0-9]*\\)\$/\\1/p" "$file")
	[ "$5" != 0 ] || last=""
	last=${last:-$(date +%s)}
	printf '%s\n' "# HELP $metric $3" "# TYPE $metric gauge" "$metric $last" | metrics_write "$1"
}

# record_copy <destination> <rsync status>: for BackupCopyFailing.
record_copy() {
	record backup-copy.prom "aiyori_backup_copy_last_success_timestamp_seconds" \
		"When schedule.sh last copied the backups to BACKUP_COPY_TO." "$1" "$2"
}

# record_prune <status>: the last prune of WAL_ARCHIVE_TO that succeeded,
# for WALArchivePruneFailing: one that keeps failing keeps erased
# personal data.
record_prune() {
	record wal-prune.prom "aiyori_wal_archive_prune_last_success_timestamp_seconds" \
		"When schedule.sh last pruned the WAL archive at WAL_ARCHIVE_TO." "$(compose_setting WAL_ARCHIVE_TO)" "$1"
}

# record_wal <status> and record_base <status>: the last run that shipped
# the WAL archive and the last base backup it replays onto, for
# WALArchiveFailing.
record_wal() {
	record wal-archive.prom "aiyori_wal_archive_last_success_timestamp_seconds" \
		"When schedule.sh last shipped the WAL archive to WAL_ARCHIVE_TO, PostgreSQL archiving without a failure." "$(compose_setting WAL_ARCHIVE_TO)" "$1"
}
record_base() {
	record wal-base.prom "aiyori_wal_base_last_success_timestamp_seconds" \
		"When schedule.sh last took a base backup for the WAL archive." "$(compose_setting WAL_ARCHIVE_TO)" "$1"
}

# rsync_dir <destination>: the destination as a directory whose entries
# rsync lists and deletes: with a trailing slash, except one that ends in
# a colon (host:, the remote home; host::, a daemon's modules), which
# rsync takes as it is.
rsync_dir() {
	case $1 in */ | *:) printf '%s\n' "$1" ;; *) printf '%s/\n' "$1" ;; esac
}

# prune_listed <destination> <what it holds> <filter> [argument]...: the
# entries of the destination that go. rsync lists it, the filter reads
# the listing (its times in UTC, as when prints them) and prints the names
# to remove, one a line, and rsync removes exactly those: --files-from
# with --delete-missing-args (rsync 3.1, not openrsync) names them from
# an empty directory, where none is, so the receiver removes them, on a
# remote as on a local path; --force lets it remove a backup's directory.
# No shell runs there, nothing is removed by a pattern, and the work grows
# with the entries and not with their square (an include rule each would).
# Its callers run it where errexit is off: every step that can fail
# returns by hand.
prune_listed() {
	local dir what=$2 filter=$3 work n
	dir=$(rsync_dir "$1")
	shift 3
	work=$(mktemp -d) && [ -d "$work" ] || { echo "schedule.sh: no temporary directory to prune $what" >&2; return 1; }
	mkdir "$work/empty" || { rm -rf "$work"; return 1; }
	if ! TZ=UTC rsync --list-only "$dir" >"$work/listing" 9>&-; then
		rm -rf "$work"
		echo "schedule.sh: could not list $dir to prune $what" >&2
		return 1
	fi
	# The list is written once and checked: a short one would remove
	# less than it says.
	if ! "$filter" "$@" <"$work/listing" >"$work/gone"; then
		rm -rf "$work"
		echo "schedule.sh: could not write the list of what goes from $what" >&2
		return 1
	fi
	n=$(wc -l <"$work/gone" | tr -d ' ')
	if [ "$n" != 0 ] && ! rsync --files-from="$work/gone" --delete-missing-args --force "$work/empty/" "$dir" 9>&-; then
		rm -rf "$work"
		echo "schedule.sh: could not prune $what at $dir" >&2
		return 1
	fi
	rm -rf "$work"
	[ "$n" = 0 ] || echo "schedule.sh: removed $n entries of $what from $dir"
}

# prune_copy <destination> <keep>: the backups at BACKUP_COPY_TO go by
# their own age, as those in BACKUP_ROOT do, and never because BACKUP_ROOT
# lacks them: on a restored host it holds one backup, and the copy off the
# host all the others.
prune_copy() {
	local cut
	cut=$(when "$(($(date +%s) - ($2 + 1) * 86400))") && [ -n "$cut" ] || return 1
	prune_listed "$1" "the copy of the backups" copy_gone "$cut"
}

# copy_gone <cut>: of the listing on stdin, the backups older than cut:
# what run_backup removes from BACKUP_ROOT, a directory of a day (also
# with a time or before a release) and a base backup.
copy_gone() {
	local day time name
	while read -r _ _ day time name; do
		[[ $name =~ ^([0-9]{4}-[0-9]{2}-[0-9]{2}|base-)[0-9A-Za-z._-]*$ && "$day $time" < $1 ]] || continue
		printf '%s\n' "$name" || return 1
	done
}

# wal_start <base> <keep>: what the base backups in base still kept need
# of the archive, from their markers (run_base): "<segment> <time>", the
# first segment of the oldest one and when the earliest one began (in
# seconds since the epoch); nothing when a kept base
# backup has no marker (taken before the schedule wrote them) or none is
# kept. Kept is what run_backup's pruning leaves: not older than
# BACKUP_KEEP_DAYS, whoever prunes BACKUP_ROOT. A find that fails fails:
# a base backup it missed could need older segments.
wal_start() {
	local base=$1 keep=$2 file mark first="" since="" start at kept
	kept=$(find -P "$base" -mindepth 1 -maxdepth 1 -type f -name 'base-*.tar.gz.age' ! -mtime "+$keep") || return 1
	while IFS= read -r file; do
		[ -n "$file" ] || continue
		mark=${file%.tar.gz.age}.wal
		start="" at=""
		if [ -f "$mark" ] && [ ! -L "$mark" ]; then
			read -r start at _ < <(head -c 64 "$mark") || :
		fi
		[[ $start =~ ^[0-9A-F]{24}$ && $at =~ ^[0-9]{1,12}$ ]] || return 0
		if [ -z "$first" ] || [[ $start < $first ]]; then first=$start; fi
		if [ -z "$since" ] || [ "$at" -lt "$since" ]; then since=$at; fi
	done <<<"$kept"
	[ -z "$first" ] || printf '%s %s\n' "$first" "$since"
}

# when <seconds since the epoch>: that time in UTC as rsync --list-only
# prints it under TZ=UTC; GNU date, else BSD date.
when() {
	date -u -d "@$1" '+%Y/%m/%d %H:%M:%S' 2>/dev/null || date -u -r "$1" '+%Y/%m/%d %H:%M:%S'
}

# prune_wal <base> <keep>: the WAL files run_wal shipped to WAL_ARCHIVE_TO
# go once they are older than BACKUP_KEEP_DAYS, as the backups, so erased
# personal data leaves the archive with them: every file of a segment
# (<24 hex>.age, and with any suffix: .partial, a promotion's last one,
# and .<offset>.backup, a backup's history), whatever PostgreSQL named it.
# Only what a restore needs stays: a timeline's history file
# (<timeline>.history.age, no data in it) and, while the base backups
# kept have markers, the files of the first segment of the oldest one and
# of later ones that were shipped after the earliest one began (an hour
# of slack for the clock). The files of earlier segments go at once, as
# no backup kept needs them, and so do those of later names shipped
# before: they come from another database (one restored into a new data
# directory starts its numbers again). Nothing else is PostgreSQL's
# archive, and nothing else goes: the destination may be a home (host:)
# that holds other files (prune_listed). run_backup calls it after ||,
# where errexit is off: every step that can fail returns by hand.
prune_wal() {
	local base=$1 keep=$2 dest need start="" since="" cut
	dest=$(destination WAL_ARCHIVE_TO) || return 1
	[ -n "$dest" ] || return 0
	need=$(wal_start "$base" "$keep") ||
		{ echo "schedule.sh: could not read the base backups in $base to prune the WAL archive" >&2; return 1; }
	if [ -n "$need" ]; then
		start=${need% *}
		since=$(when "$((${need#* } - 3600))") && [ -n "$since" ] || return 1
	fi
	cut=$(when "$(($(date +%s) - (keep + 1) * 86400))") && [ -n "$cut" ] || return 1
	prune_listed "$dest" "the WAL archive" wal_gone "$start" "$since" "$cut"
}

# wal_gone <start> <since> <cut>: of the listing on stdin, the names of
# the files prune_wal removes, one a line.
wal_gone() {
	local start=$1 since=$2 cut=$3 mode day time name
	while read -r mode _ day time name; do
		# A segment's file as run_wal ships it, which no file list reads as
		# a path; a history file (8 hex digits) is none.
		[[ $mode == -* && $name =~ ^([0-9A-F]{24})(\.[0-9A-Za-z._-]*)?\.age$ ]] || continue
		if [ -n "$start" ]; then
			[[ ${BASH_REMATCH[1]} < $start || "$day $time" < $since ]] || continue
		else
			[[ "$day $time" < $cut ]] || continue
		fi
		printf '%s\n' "$name" || return 1
	done
}

# backup: backup.sh into a new directory of the day, then the copy off
# the host and the end of what is older than BACKUP_KEEP_DAYS, at
# BACKUP_COPY_TO (prune_copy) and WAL_ARCHIVE_TO (prune_wal) too. A failed
# copy, or a failed prune of it, still prunes the rest (the days
# kept are a promise about personal data), is recorded
# (BackupCopyFailing) and fails the run, so the journal or syslog shows
# it; so does a failed prune of the WAL archive. rsync and its ssh get
# no lock descriptor: an ssh master that stays (ControlPersist) would
# hold the host's lock.
run_backup() {
	local base dir copy keep copied=0 pruned=0
	host_lock schedule.sh
	base=$(backup_root)
	copy=$(destination BACKUP_COPY_TO)
	keep=$(keep_days)
	dir=$base/$(date +%F)
	if [ -e "$dir" ] || [ -L "$dir" ]; then dir=$dir-$(date +%H%M%S); fi
	# backup.sh of a release before 0.4.4 (after a rollback) reads these
	# only from the environment; they may stand in .env alone.
	BACKUP_UNENCRYPTED=${BACKUP_UNENCRYPTED:-$(compose_setting BACKUP_UNENCRYPTED)} \
		BACKUP_RECIPIENTS=${BACKUP_RECIPIENTS:-$(compose_setting BACKUP_RECIPIENTS)} "$here/backup.sh" "$dir"
	[ -z "$copy" ] || rsync -a "$base/" "$copy" 9>&- || copied=$?
	# Only what the backups put there: a directory of a day (YYYY-MM-DD,
	# also with a time or before a release) and a base backup.
	find -P "$base" -mindepth 1 -maxdepth 1 \( -name '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*' -o -name 'base-*' \) \
		-mtime "+$keep" -exec rm -rf {} +
	prune_wal "$base" "$keep" || pruned=1
	record_prune "$pruned"
	[ "$copied" = 0 ] || echo "schedule.sh: the backup in $dir is complete, but the copy to $copy failed (rsync status $copied)" >&2
	[ -z "$copy" ] || [ "$copied" != 0 ] || prune_copy "$copy" "$keep" || copied=1
	record_copy "$copy" "$copied"
	[ "$copied" = 0 ] && [ "$pruned" = 0 ] || exit 1
}

# prune_releases <backup dir>: of the backups deploy.sh release took
# before a deploy, only the given one stays, the way back from the
# release that now runs; deploy.sh runs this once that release passed
# its smoke test (a rollback removes no backup). Removed is a directory
# directly in BACKUP_ROOT (resolved as the daily run resolves it)
# named exactly as deploy.sh names them (release_backup_pattern, upgrade.sh),
# and nothing else: no symlink and nothing it points at, no daily backup
# (those go by BACKUP_KEEP_DAYS), no other entry. The backup kept must be
# complete (images.env.previous and deploy.previous.tar.gz), else nothing
# goes. It needs no safe_paths: deploy.sh runs from this tree already,
# and the check guards the timers that run it later.
prune_releases() {
	local kept base found name path
	host_lock schedule.sh
	[ -n "${1:-}" ] && [ -d "$1" ] && [ ! -L "$1" ] && [ -f "$1/images.env.previous" ] && [ -f "$1/deploy.previous.tar.gz" ] ||
		{ echo "schedule.sh: '${1:-}' is no complete backup of deploy.sh release; no backup removed" >&2; exit 1; }
	kept=$(cd -P "$1" && pwd -P)
	base=$(backup_root)
	[ -d "$base" ] || return 0
	found=$(find -P "$base" -mindepth 1 -maxdepth 1 -type d -name '*-before-v*' -print)
	while IFS= read -r path; do
		name=${path##*/}
		[[ $name =~ ^$release_backup_pattern$ ]] || continue
		path=$base/$name
		[ "$path" != "$kept" ] && [ -d "$path" ] && [ ! -L "$path" ] || continue
		rm -rf -- "$path"
		echo "schedule.sh: removed $path; the backup before the running release is $kept"
	done <<<"$found"
}

# audit: deploy.sh audit, named as the schedule's run, which never verifies
# the chain without its kept head (restored_before, deploy.sh).
run_audit() {
	host_lock schedule.sh
	AIYORI_SCHEDULED=1 "$here/deploy.sh" audit
}

# wal: each segment PostgreSQL archived into wal-archive (archive_command,
# deploy/OPERATIONS.md) over a minute ago, read out of the container,
# encrypted to the backup key on the host, removed from the volume, then
# moved to WAL_ARCHIVE_TO. It takes no lock: it only reads finished
# segments, and every 5 minutes must not wait for a release. A run
# succeeds, and records its time, only when everything archived was
# shipped and PostgreSQL archives (archiving): a run that finds nothing
# to ship because no segment arrives is a failure too.
run_wal() {
	local status=0
	[ -n "$(compose_setting WAL_ARCHIVE_TO)" ] || { echo "schedule.sh: WAL_ARCHIVE_TO is not set in $here/.env" >&2; exit 1; }
	{ ship_wal && archiving; } || status=1
	record_wal "$status"
	exit "$status"
}

# ship_wal runs where errexit is off: every step returns by hand.
ship_wal() {
	local dest rcpt out found path name
	dest=$(destination WAL_ARCHIVE_TO) && rcpt=$(recipients) && out=$(backup_root -wal) && (umask 077 && mkdir -p "$out") || return 1
	found=$(compose exec -T postgres find /var/lib/postgresql/wal-archive -maxdepth 1 -type f -mmin +1 ! -name '*.age') ||
		{ echo "schedule.sh: could not list wal-archive in the postgres volume" >&2; return 1; }
	for path in $found; do
		name=${path##*/}
		[[ $name =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || { echo "schedule.sh: skipped $path in wal-archive" >&2; continue; }
		compose exec -T postgres cat "/var/lib/postgresql/wal-archive/$name" |
			age --encrypt --recipients-file "$rcpt" >"$out/.$name.part" &&
			mv "$out/.$name.part" "$out/$name.age" &&
			compose exec -T postgres rm -f "/var/lib/postgresql/wal-archive/$name" ||
			{ echo "schedule.sh: could not encrypt $path" >&2; return 1; }
	done
	rsync -a --remove-source-files --include '*.age' --exclude '*' "$out/" "$dest" 9>&- ||
		{ echo "schedule.sh: could not move the WAL archive to $dest" >&2; return 1; }
}

# archiving: PostgreSQL's archiver is on and its last attempt succeeded.
archiving() {
	local ok
	ok=$(compose exec -T postgres psql -U postgres -Atc "SELECT current_setting('archive_mode') <> 'off' AND (last_failed_time IS NULL OR coalesce(last_archived_time > last_failed_time, false)) FROM pg_stat_archiver") || return 1
	[ "$ok" = t ] || { echo "schedule.sh: PostgreSQL does not archive its log: archive_mode is off or archive_command fails (pg_stat_archiver; deploy/OPERATIONS.md, Backup and restore)" >&2; return 1; }
}

# base: the weekly base backup the archived segments replay onto, into
# BACKUP_ROOT, which the daily run copies and prunes, and beside it
# (base-<date>.wal) the segment that was current before it began and
# when it began: the backup starts at a checkpoint after that, so the
# segments before it are not needed to restore it (prune_wal). The marker
# takes its name only once the backup is complete, and the backup's
# time, so the daily run removes the two together. Then the WAL archive
# is pruned too, for a host whose daily backup a hand-made line keeps,
# and the prune recorded.
run_base() {
	local rcpt base keep file start pruned=0
	host_lock schedule.sh
	rcpt=$(recipients)
	base=$(backup_root)
	keep=$(keep_days)
	file=$base/base-$(date +%F)
	(umask 077 && mkdir -p "$base")
	start=$(compose exec -T postgres psql -U postgres -Atc 'SELECT pg_walfile_name(pg_current_wal_lsn())')
	[[ $start =~ ^[0-9A-F]{24}$ ]] || { echo "schedule.sh: PostgreSQL named '$start' as its current WAL segment" >&2; exit 1; }
	(umask 077 && printf '%s %s\n' "$start" "$(date +%s)" >"$file.wal.part")
	compose exec -T postgres pg_basebackup -U postgres -D - -Ft -X none -c fast | gzip |
		age --encrypt --recipients-file "$rcpt" >"$file.tar.gz.age.part"
	# The backup before the marker: a marker of a later segment beside an
	# earlier backup of the day would let the segments it needs go.
	mv "$file.tar.gz.age.part" "$file.tar.gz.age"
	touch -r "$file.tar.gz.age" "$file.wal.part"
	mv "$file.wal.part" "$file.wal"
	record_base 0
	prune_wal "$base" "$keep" || pruned=1
	record_prune "$pruned"
	[ "$pruned" = 0 ] || exit 1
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

# cron_block: the crontab block, output to syslog through logger where
# the host has it; without the daily backup when a hand-made line of
# another shape keeps it (hand_backup).
cron_block() {
	local job log
	printf '%s\n' "$begin"
	for job in ${hand_backup:-"$(at 0) * * * backup"} "$(at 75) 1 * * audit" ${wal:+"*/5 * * * * wal"} ${wal:+"$(at 45) * * 0 base"}; do
		[ "$job" != kept ] || continue
		log=""
		! command -v logger >/dev/null 2>&1 || log=" 2>&1 | logger -t aiyori-${job##* }"
		printf '%s %s/schedule.sh run %s%s\n' "${job% *}" "$here" "${job##* }" "$log"
	done
	printf '%s\n' "$end"
}

# crontab_of <user> <crontab arguments...>: the crontab of user, or of
# the caller when user is empty.
crontab_of() {
	local user=$1
	shift
	if [ -n "$user" ]; then crontab -u "$user" "$@"; else crontab "$@"; fi
}

# crontab_read <user>: the crontab; none is empty, any other failure
# stops the install before a crontab is written over.
crontab_read() {
	local out err rc=0
	err=$(mktemp)
	out=$(crontab_of "$1" -l 2>"$err") || rc=$?
	if [ "$rc" != 0 ] && ! grep -qi 'no crontab for' "$err"; then
		cat "$err" >&2
		rm -f "$err"
		echo "schedule.sh: could not read the crontab of ${1:-$(id -un)}; it stays as it is" >&2
		return 1
	fi
	rm -f "$err"
	printf '%s' "$out"
}

# cron_tables: the crontabs to look at: the caller's (-) and, under sudo,
# the one of the user who called sudo, where a hand-made line may be.
cron_tables() {
	command -v crontab >/dev/null 2>&1 || return 0
	echo "-"
	! is_root || [ -z "${SUDO_USER:-}" ] || [ "$SUDO_USER" = root ] || printf '%s\n' "$SUDO_USER"
}

# home_of <user>: the directory cron starts that user's lines in.
home_of() {
	local h=""
	h=$(getent passwd "${1:-$(id -un)}" 2>/dev/null | cut -d: -f6) || true
	[ -n "$h" ] || [ -n "$1" ] || h=${HOME:-}
	printf '%s\n' "$h"
}

# ours <dir>: dir is this host's root, physically.
ours() { [ -n "$1" ] && [ "$(cd -P "$1" 2>/dev/null && pwd -P)" = "$root" ]; }

# The documented lines, word for word (OPERATIONS.md up to 0.4.3).
IFS= read -r doc_backup <<'EOF'
deploy/compose/backup.sh /var/backups/aiyori/$(date +\%F)
EOF
doc_copy=' && rsync -a --delete /var/backups/aiyori/ '
doc_prune=' && find /var/backups/aiyori -mindepth 1 -maxdepth 1 -mtime +'
doc_prune_end=' -exec rm -rf {} +'
IFS= read -r doc_wal <<'EOF'
cd /var/lib/docker/volumes/aiyori_postgres/_data/wal-archive && find . -type f -mmin +1 ! -name '*.age' -exec sh -c 'age -R
EOF
IFS= read -r doc_wal_mid <<'EOF'
deploy/compose/.state/backup-recipients.txt -o "$1.age" "$1" && rm "$1"' _ {} \; && rsync -a --remove-source-files --include '*.age' --exclude '*' ./
EOF
IFS= read -r doc_base <<'EOF'
$COMPOSE exec -T postgres pg_basebackup -U postgres -D - -Ft -X none -c fast | gzip | age -R
EOF
IFS= read -r doc_base_end <<'EOF'
deploy/compose/.state/backup-recipients.txt >/var/backups/aiyori/base-$(date +\%F).tar.gz.age
EOF
# Each of these ends in a blank before what follows, which a heredoc
# line cannot keep.
doc_wal="$doc_wal " doc_wal_mid="$doc_wal_mid " doc_base="$doc_base "
doc_comments=(
	"# crontab of the operator who runs Compose, in the directory that holds deploy/"
	"# every 5 minutes: encrypt the archived segments older than a minute (cp may still write a newer one), then move them off the host"
	"# weekly: a base backup the segments replay onto (keep the segments since the oldest one kept)"
)

# hand_parse <user> <line> sets h_kind to backup, audit, wal or base for a
# documented line of this host's deploy/, to custom for any other line
# that runs backup.sh and not clearly another instance's (elsewhere),
# and to nothing otherwise; for a
# documented line also what it named (h_copy, h_keep, h_wal, h_unenc,
# h_rcpt). Its directory is its absolute path, else its "cd <dir> &&",
# else the home cron starts it in.
hand_parse() {
	documented "$@"
	[ -z "$h_kind" ] || return 0
	[[ $2 == *deploy/compose/backup.sh* ]] && ! [[ $2 =~ ^[[:space:]]*# ]] || return 0
	elsewhere "$1" "$2" || h_kind=custom
}

# elsewhere <user> <line>: the backup.sh the line runs is clearly another
# instance's: the directory it names (its path, else its cd, else the
# home cron starts it in) exists, holds deploy/compose/backup.sh and is
# not this host's. Any other line that mentions backup.sh, wrapped in
# nice, flock, timeout or bash -c, or relative as ./deploy/compose/...,
# counts as this host's: in doubt the line stays and the schedule leaves
# the daily backup to it, as a second backup would take the day's
# directory first and stop the line before its copy off the host.
elsewhere() {
	local p="" cd="" dir real re_p='(^|[^A-Za-z0-9_./~-])([A-Za-z0-9_./~-]*)deploy/compose/backup\.sh' re_cd='(^|[^A-Za-z0-9_])cd[[:space:]]+([A-Za-z0-9_./~-]+)'
	if [[ $2 =~ $re_p ]]; then p=${BASH_REMATCH[2]}; fi
	if [[ $2 =~ $re_cd ]]; then cd=${BASH_REMATCH[2]}; fi
	if [[ $p == /* ]]; then
		dir=$p
	elif [[ $cd == /* ]]; then
		dir=$cd/$p
	else
		dir=$(home_of "$1")/${cd:+$cd/}$p
	fi
	real=$(cd -P "$dir" 2>/dev/null && pwd -P) || return 1
	[ "$real" != "$root" ] && [ -f "$real/deploy/compose/backup.sh" ]
}

# documented <user> <line>: hand_parse's documented shapes.
documented() {
	local line=$2 cmd cd="" prefix="" rest mid
	h_kind="" h_copy="" h_keep="" h_wal="" h_unenc="" h_rcpt=""
	[[ $line =~ ^[[:space:]]*([^[:space:]#]+[[:space:]]+){5}(.*[^[:space:]])[[:space:]]*$ ]] || return 0
	cmd=${BASH_REMATCH[2]}
	assignments
	if [[ $cmd == "$doc_wal"* ]]; then
		rest=${cmd#"$doc_wal"}
		mid=${rest%%"$doc_wal_mid"*}
		h_wal=${rest#*"$doc_wal_mid"}
		prefix=$mid
		if [ "$mid" != "$rest" ] && [ "$mid$doc_wal_mid" = "${rest%"$h_wal"}" ] && plain "$h_wal" && [[ $prefix == /* ]] && ours "$prefix"; then
			h_kind=wal
		fi
		return 0
	fi
	if [[ $cmd =~ ^cd[[:space:]]+([^[:space:]]+)[[:space:]]+\&\&[[:space:]]+(.*)$ ]]; then
		cd=${BASH_REMATCH[1]} cmd=${BASH_REMATCH[2]}
	fi
	assignments
	if [[ $cmd == "$doc_base"*"$doc_base_end" ]]; then
		prefix=${cmd#"$doc_base"}
		prefix=${prefix%"$doc_base_end"}
		anchored "$1" "$prefix" "$cd" && h_kind=base
		return 0
	fi
	[[ $cmd =~ ^([^[:space:]]*)(deploy/compose/(backup\.sh|deploy\.sh)[[:space:]].*)$ ]] || return 0
	prefix=${BASH_REMATCH[1]} rest=${BASH_REMATCH[2]}
	anchored "$1" "$prefix" "$cd" || return 0
	if [[ $rest =~ ^deploy/compose/deploy\.sh[[:space:]]+audit$ ]]; then
		h_kind=audit
		return 0
	fi
	[[ $rest == deploy/compose/backup.sh* ]] || return 0
	h_kind=custom
	[[ $rest == "$doc_backup"* ]] || return 0
	rest=${rest#"$doc_backup"}
	if [[ $rest == "$doc_copy"* ]]; then
		rest=${rest#"$doc_copy"}
		h_copy=${rest%% *}
		rest=${rest#"$h_copy"}
		plain "$h_copy" || return 0
	fi
	if [[ $rest == "$doc_prune"*"$doc_prune_end" ]]; then
		h_keep=${rest#"$doc_prune"}
		h_keep=${h_keep%"$doc_prune_end"}
		[[ $h_keep =~ ^[1-9][0-9]{0,3}$ ]] || return 0
		rest=""
	fi
	[ -z "$rest" ] || return 0
	if [ -n "$h_rcpt" ] && [[ $h_rcpt != /* ]]; then h_rcpt=$h_base/$h_rcpt; fi
	if [ -n "$h_unenc" ] && [ "$h_unenc" != yes ]; then return 0; fi
	if [ -n "$h_rcpt" ] && ! plain "$h_rcpt"; then return 0; fi
	h_kind=backup
}

# assignments: the BACKUP_UNENCRYPTED= and BACKUP_RECIPIENTS= before the
# command in cmd, taken off it into h_unenc and h_rcpt.
assignments() {
	while [[ $cmd =~ ^(BACKUP_UNENCRYPTED|BACKUP_RECIPIENTS)=([^[:space:]]+)[[:space:]]+(.*)$ ]]; do
		if [ "${BASH_REMATCH[1]}" = BACKUP_UNENCRYPTED ]; then h_unenc=${BASH_REMATCH[2]}; else h_rcpt=${BASH_REMATCH[2]}; fi
		cmd=${BASH_REMATCH[3]}
	done
}

# anchored <user> <prefix> <cd>: the line's deploy/ is this host's; sets
# h_base to the directory it runs from.
anchored() {
	if [ -n "$2" ]; then
		[[ $2 == /* ]] || return 1
		h_base=${2%/}
	elif [ -n "$3" ]; then
		h_base=$3
		[[ $h_base == /* ]] || h_base=$(home_of "$1")/$h_base
	else
		h_base=$(home_of "$1")
	fi
	ours "$h_base"
}

# scan: every crontab read, what the documented lines named taken into
# .env unless it sets it, and hand_backup set when another line backs up
# this host.
scan() {
	local user tab line name value
	hand_backup=""
	adopt_copy="" adopt_keep="" adopt_wal="" adopt_unenc="" adopt_rcpt=""
	for user in $(cron_tables); do
		[ "$user" != - ] || user=""
		tab=$(crontab_read "$user") || exit 1
		while IFS= read -r line; do
			hand_parse "$user" "$line"
			case $h_kind in
			backup)
				adopt_copy=${adopt_copy:-$h_copy} adopt_keep=${adopt_keep:-$h_keep}
				adopt_unenc=${adopt_unenc:-$h_unenc} adopt_rcpt=${adopt_rcpt:-$h_rcpt}
				;;
			wal) adopt_wal=${adopt_wal:-$h_wal} ;;
			custom)
				hand_backup=kept
				echo "schedule.sh: a crontab line of ${user:-$(id -un)} backs up this host in a form the schedule does not know; it stays, and the schedule leaves the daily backup to it (the WAL archive goes by BACKUP_KEEP_DAYS in .env: set it to the days the line keeps). Remove it and run deploy/compose/deploy.sh schedule to have the schedule take over: $line" >&2
				;;
			esac
		done <<<"$tab"
	done
	for name in BACKUP_COPY_TO BACKUP_KEEP_DAYS WAL_ARCHIVE_TO BACKUP_UNENCRYPTED BACKUP_RECIPIENTS; do
		case $name in
		BACKUP_COPY_TO) value=$adopt_copy ;;
		BACKUP_KEEP_DAYS) value=$adopt_keep ;;
		WAL_ARCHIVE_TO) value=$adopt_wal ;;
		BACKUP_UNENCRYPTED) value=$adopt_unenc ;;
		BACKUP_RECIPIENTS) value=$adopt_rcpt ;;
		esac
		[ "$name" != BACKUP_KEEP_DAYS ] || [ "$value" != 14 ] || continue
		compose_adopt "$name" "$value" "the crontab line the schedule replaces"
	done
}

# cron_write <user> <block>: the crontab without this schedule's earlier
# block and without the documented lines it replaces (the WAL ones only
# when it runs the WAL archive), each with its documented comment, and
# with block at its end when given; written only when it changes.
cron_write() {
	local user=$1 block=$2 current new="" line held="" skip="" c
	[ "$user" != - ] || user=""
	current=$(crontab_read "$user") || exit 1
	while IFS= read -r line; do
		if [ -n "$skip" ]; then
			[ "$line" != "$end" ] || skip=""
			continue
		fi
		if [[ $line == "# BEGIN aiyori schedule"* ]]; then
			skip=1
			continue
		fi
		for c in "${doc_comments[@]}"; do
			if [ "$line" = "$c" ]; then
				[ -z "$held" ] || new=$new$held$'\n'
				held=$line
				continue 2
			fi
		done
		hand_parse "$user" "$line"
		case $h_kind in
		backup | audit) held=""; continue ;;
		wal | base) if [ -n "$wal" ]; then held=""; continue; fi ;;
		esac
		[ -z "$held" ] || new=$new$held$'\n'
		held=""
		new=$new$line$'\n'
	done <<<"$current"
	[ -z "$held" ] || new=$new$held$'\n'
	new=${new%$'\n'}
	[ -z "$block" ] || new=${new:+$new$'\n'}$block
	[ "$new" != "$current" ] || return 0
	printf '%s\n' "$new" | crontab_of "$user" -
	echo "schedule.sh: updated the crontab of ${user:-$(id -un)}"
}

# mark: the time this host first had a schedule and the age BackupTooOld
# allows, for node-exporter (.state/metrics/schedule.prom). With them the
# alert fires on a host that never records a backup, once that age has
# passed since the schedule came; a fresh host stays quiet for that long.
# Written first, so a schedule that fails to install still alerts.
mark() {
	local file=$state/metrics/schedule.prom since="" max_age
	max_age=${BACKUP_MAX_AGE_HOURS:-$(compose_setting BACKUP_MAX_AGE_HOURS)}
	max_age=${max_age:-26}
	[[ $max_age =~ ^[1-9][0-9]*$ ]] || { echo "schedule.sh: BACKUP_MAX_AGE_HOURS is '$max_age', want whole hours above 0" >&2; exit 1; }
	[ ! -f "$file" ] || since=$(sed -n 's/^aiyori_backup_scheduled_timestamp_seconds \([0-9][0-9]*\)$/\1/p' "$file")
	since=${since:-$(date +%s)}
	printf '%s\n' \
		"# HELP aiyori_backup_scheduled_timestamp_seconds When schedule.sh first installed the daily backup on this host." \
		"# TYPE aiyori_backup_scheduled_timestamp_seconds gauge" \
		"aiyori_backup_scheduled_timestamp_seconds $since" \
		"# HELP aiyori_backup_scheduled_max_age_seconds How long after that BackupTooOld fires while no backup is recorded (BACKUP_MAX_AGE_HOURS)." \
		"# TYPE aiyori_backup_scheduled_max_age_seconds gauge" \
		"aiyori_backup_scheduled_max_age_seconds $((max_age * 3600))" | metrics_write schedule.prom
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

# drop_timer <job>: a timer the schedule no longer runs, stopped and gone.
drop_timer() {
	[ -f "$units/aiyori-$1.timer" ] || return 0
	systemctl disable --now "aiyori-$1.timer" >/dev/null 2>&1 || true
	rm -f "$units/aiyori-$1.timer" "$units/aiyori-$1.service"
	changed=1
}

systemd_install() {
	local time timers=()
	time=$(backup_time)
	changed=""
	umask 022
	if [ -z "$hand_backup" ]; then
		timer backup "daily backup (backup.sh)" "*-*-* $time:00" 30min true
		timers+=(aiyori-backup.timer)
	else
		drop_timer backup
	fi
	timer audit "monthly audit-verify (deploy.sh audit)" "*-*-01 $time:00" 30min true
	timers+=(aiyori-audit.timer)
	if [ -n "$wal" ]; then
		timer wal "WAL archive to WAL_ARCHIVE_TO" "*:0/5" 0 false
		timer base "weekly base backup for the WAL archive" "Sun *-*-* $time:00" 30min true
		timers+=(aiyori-wal.timer aiyori-base.timer)
	else
		drop_timer wal
		drop_timer base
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
	scan
	backup_root >/dev/null
	keep_days >/dev/null
	destination BACKUP_COPY_TO >/dev/null
	wal=$(destination WAL_ARCHIVE_TO)
	[ -z "$wal" ] || backup_root -wal >/dev/null
	# From here on the age of both counts, also of a run that never comes.
	record_wal 1
	record_base 1
	if is_root && command -v systemctl >/dev/null 2>&1 && [ -d "$systemd_run" ]; then
		systemd_install
		for user in $(cron_tables); do cron_write "$user" ""; done
		return
	fi
	command -v crontab >/dev/null 2>&1 ||
		{ echo "schedule.sh: no crontab on this host and no systemd for $(id -un): install cron, or run deploy.sh as root on a host with systemd" >&2; exit 1; }
	for user in $(cron_tables); do
		if [ "$user" = - ]; then cron_write - "$(cron_block)"; else cron_write "$user" ""; fi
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
"prune "*) prune_releases "${2:-}" ;;
*) echo "usage: schedule.sh install | run backup|audit|wal|base | prune <backup dir>" >&2; exit 2 ;;
esac
