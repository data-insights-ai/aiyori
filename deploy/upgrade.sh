# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Sourced by deploy/compose/deploy.sh and the Kubernetes deploy.sh and
# cluster.sh: what deploy/upgrade.env and deploy/kubernetes/upgrade.env
# ask of an upgrade (ADR 0034). POSIX sh.

# release_pattern is a release's tag as an extended regular expression,
# without anchors: vX.Y.Z, or a pre-release of it, a beta vX.Y.Z-beta.N or
# a release candidate vX.Y.Z-rc.N with N from 1 (deploy/OPERATIONS.md,
# Pre-releases). No other pre-release.
release_pattern='v[0-9]+\.[0-9]+\.[0-9]+(-(beta|rc)\.[1-9][0-9]*)?'

# release_backup_pattern is the name deploy/compose/deploy.sh gives the
# backup it takes before a release, <YYYY-MM-DD>-before-<tag>, with the
# time after it (-HHMMSS) when the day has one of that release already.
# shellcheck disable=SC2034 # read by the scripts that source this file
release_backup_pattern="[0-9]{4}-[0-9]{2}-[0-9]{2}-before-$release_pattern(-[0-9]{6})?"

# upgrade_settings prints FROM and STOP of the upgrade.env on stdin, each
# a version or "-" when unset. The file is data of a release: parsed,
# never sourced; a line that is no comment, FROM= or STOP= with a version
# refuses it.
upgrade_settings() {
	upgrade_from=- upgrade_stop=-
	while IFS= read -r upgrade_line || [ -n "$upgrade_line" ]; do
		case $upgrade_line in "" | "#"*) continue ;; esac
		if ! printf '%s\n' "$upgrade_line" | grep -Eq '^(FROM|STOP)=(v[0-9]+\.[0-9]+\.[0-9]+)?$'; then
			echo "upgrade.env: refused, a line is not FROM= or STOP= with a version" >&2
			return 1
		fi
		upgrade_value=${upgrade_line#*=}
		case $upgrade_line in
		FROM=*) upgrade_from=${upgrade_value:--} ;;
		STOP=*) upgrade_stop=${upgrade_value:--} ;;
		esac
	done
	echo "$upgrade_from $upgrade_stop"
}

# older <vA.B.C> <vX.Y.Z> succeeds when the first release is older, by
# semver: a pre-release comes before its release and after the release
# before it, its betas before its candidates (v0.4.7 < v0.5.0-beta.1 <
# v0.5.0-beta.2 < v0.5.0-rc.1 < v0.5.0-rc.2 < v0.5.0), so a host on a
# pre-release is older than a STOP of its release.
older() {
	older_a=${1#v} older_b=${2#v} older_pa="" older_pb=""
	case $older_a in *-*) older_pa=${older_a#*-} older_a=${older_a%%-*} ;; esac
	case $older_b in *-*) older_pb=${older_b#*-} older_b=${older_b%%-*} ;; esac
	older_a=$older_a. older_b=$older_b.
	for _ in 1 2 3; do
		older_x=${older_a%%.*} older_y=${older_b%%.*}
		[ "$older_x" -lt "$older_y" ] && return 0
		[ "$older_x" -gt "$older_y" ] && return 1
		older_a=${older_a#*.} older_b=${older_b#*.}
	done
	[ -n "$older_pa" ] || return 1
	[ -n "$older_pb" ] || return 0
	# beta.N and rc.N: "beta" sorts before "rc", the numbers as numbers.
	[ "${older_pa%%.*}" = "${older_pb%%.*}" ] || { [ "${older_pa%%.*}" = beta ]; return; }
	[ "${older_pa#*.}" -lt "${older_pb#*.}" ]
}

# upgrade_plan <running release or empty> <FROM> <STOP> prints "stop" when
# the upgrade stops the api and the work role first, "go" when it does
# not, and refuses a running release older than FROM. A host whose
# release is unknown (deployed before the release was recorded) stops
# whenever the release names a STOP, which is the safe side.
upgrade_plan() {
	if [ -n "$1" ] && [ "$2" != - ] && older "$1" "$2"; then
		echo "upgrade: $1 is older than $2, the oldest release this one upgrades from; deploy the latest release of each minor in between first" >&2
		return 1
	fi
	if [ "$3" != - ] && { [ -z "$1" ] || older "$1" "$3"; }; then
		echo stop
	else
		echo go
	fi
}

# cluster_setting prints CLUSTER of the deploy/kubernetes/upgrade.env on
# stdin, the oldest release of the cluster's part (deploy/kubernetes/
# cluster.sh) an instance of this release runs on, or "-" when unset. It
# is a file of its own because a Compose host parses deploy/upgrade.env
# with the deploy.sh of the release it runs, which refuses any other line.
# Parsed, never sourced; a line that is no comment or CLUSTER= with a
# version refuses it.
cluster_setting() {
	cluster_value=-
	while IFS= read -r cluster_line || [ -n "$cluster_line" ]; do
		case $cluster_line in "" | "#"*) continue ;; esac
		if ! printf '%s\n' "$cluster_line" | grep -Eq '^CLUSTER=(v[0-9]+\.[0-9]+\.[0-9]+)?$'; then
			echo "kubernetes/upgrade.env: refused, a line is not CLUSTER= with a version" >&2
			return 1
		fi
		cluster_value=${cluster_line#CLUSTER=}
		cluster_value=${cluster_value:--}
	done
	echo "$cluster_value"
}

# is_version <value> succeeds when the value is one vX.Y.Z and nothing
# else: grep matches line by line, so a value of several lines (a record
# someone wrote) would pass it on one good line alone. A pre-release is
# no vX.Y.Z: Kubernetes takes only releases, and upgrade.env names only
# releases, which a Compose host parses with the deploy.sh of the release
# it runs.
is_version() {
	case $1 in "" | *[!v0-9.]*) return 1 ;; esac
	printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'
}

# is_audit_head <value> succeeds when the value is one head as audit-verify
# prints it, events:key:hmac:time, and nothing else. A head comes from a
# log, a record or a backup and goes into an argument, a file or the record
# that steers the next deploy: whatever else such a place holds stops here.
is_audit_head() {
	case $1 in "" | *[!0-9A-Za-z:_-]*) return 1 ;; esac
	printf '%s\n' "$1" | grep -Eq '^(0:[0-9A-Za-z_-]{0,32}:([0-9a-f]{2}){0,64}|[1-9][0-9]{0,18}:[0-9A-Za-z_-]{0,32}:([0-9a-f]{2}){1,64}):(-?[0-9]{1,19})?$'
}
