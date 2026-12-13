# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Sourced by deploy/compose/deploy.sh and deploy/kubernetes/deploy.sh:
# what deploy/upgrade.env asks of an upgrade (ADR 0034). POSIX sh.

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

# older <vA.B.C> <vX.Y.Z> succeeds when the first release is older.
older() {
	older_a=${1#v}. older_b=${2#v}.
	for _ in 1 2 3; do
		older_x=${older_a%%.*} older_y=${older_b%%.*}
		[ "$older_x" -lt "$older_y" ] && return 0
		[ "$older_x" -gt "$older_y" ] && return 1
		older_a=${older_a#*.} older_b=${older_b#*.}
	done
	return 1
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
