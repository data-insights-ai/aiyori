#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Deploys an overlay without a person (ADR 0034), as a sequence of Jobs:
#
#   deploy/kubernetes/deploy.sh <overlay directory> [vX.Y.Z]
#   deploy/kubernetes/deploy.sh rollback <overlay directory>   # the release before, with its database after a stop
#   deploy/kubernetes/deploy.sh restore <overlay directory>    # the Job backup's database under the running release
#
# 1. With a version: the release's deploy/upgrade.env against the release
#    the namespace runs (its record, step 6; without one, the tag of its
#    api's image): older than FROM is refused, older than STOP stops the
#    api and the work role (step 4), which needs the overlay's Job backup
#    with BACKUP_IDENTITY, the age identity its dump is encrypted to, or
#    BACKUP_TAKEN=yes. With or without a version, an overlay whose
#    sandbox/ leaves the cluster's part (sandbox/cluster) to the platform
#    is refused while the cluster's record (cluster.sh) is missing or
#    older than CLUSTER of deploy/kubernetes/upgrade.env; one that holds
#    that part applies it in step 2.
# 2. The overlay's sandbox/ (the instance's sandbox namespaces and
#    OpenSandbox controller, ADR 0021), and waits for the controller.
# 3. Everything but the Jobs and the api, work and web Deployments, into
#    the namespace the overlay names (certificates, policies, settings);
#    every key the ExternalSecrets read that the store lacks (push_keys);
#    Redis again when its ACL changed; the Job provision of the overlay's
#    platform/ (an instance on a shared cluster), in the platform's namespace.
# 4. The stop, and the Job backup where the overlay has it.
# 5. migrate, then rekey, which re-wraps every sealed value under the
#    current key-encryption keys; then the Deployments, which roll their
#    pods; then audit-verify against the head kept last, and first-admin
#    where the overlay has it.
# 6. The monthly check of the audit chain (monthly_audit), and the record
#    of the deploy: the version, the new head, the ACL's
#    checksum and the manifests, and the same of the release it replaced,
#    for rollback. A namespace of its own
#    keeps it as its ConfigMap release; an instance on a shared platform
#    as release-<instance> in the platform's namespace, out of the
#    tenant's reach.
#
# A failure before step 4 changes nothing that runs; one before migrate
# starts the stopped roles again. A failure after migrate began goes back
# by itself: when the release had stopped the one before, the Jobs reset
# (platform/) and restore put the backup's database back, decrypted
# here; then the recorded manifests of the release before are applied
# again, refused when an object lies outside the instance's
# namespaces (confined). A signal (HUP, INT, TERM) is such a failure; once
# nobody reads the output, it goes to deploy/kubernetes/.state/deploy.log.
#
# rollback goes back by hand to the release the record names as the one
# before: as that way back, with the restore when that upgrade had stopped
# it, then audit-verify against the head of then. restore puts the last Job
# backup's database under the running release, which migrates it. Both need
# only the overlay, and run again from the start when they were stopped.
# Where the provider backs the database up, the operator restores it first
# and says so with DATABASE_RESTORED=yes; a deploy then starts the audit
# chain from the restored one and keeps the old head in the record.
# Migrations are expand-only, so without a stop the running release keeps
# working until its pods are replaced. KUBECTL names the client (default
# kubectl); it reads the manifests on stdin. Run from the repository root
# or a release bundle.
set -eu
usage="usage: deploy.sh <overlay> [vX.Y.Z] | rollback <overlay> | restore <overlay>"
command=deploy
case "${1:-}" in rollback | restore) command=$1; shift; [ $# = 1 ] || { echo "$usage" >&2; exit 2; } ;; esac
overlay=${1:?$usage}
version=${2:-}
here=$(dirname "$0")
kubectl=${KUBECTL:-kubectl}
# Everything temporary lies here, generated keys too (push_keys), and goes
# with the script however it ends.
umask 077
work=$(mktemp -d)
manifests=$work/manifests previous=$work/previous platform=$work/platform
decrypted=$work/decrypted sandbox=$work/sandbox recorded=$work/recorded
for f in "$manifests" "$previous" "$platform" "$decrypted" "$sandbox" "$recorded"; do : >"$f"; done
# undo is what a failure leaves to do: nothing yet, or back. A shell that a
# signal ends may skip its EXIT trap (dash) or run it with status 0: it
# exits by itself instead.
undo=
trap 'status=$?; [ "$status" -eq 0 ] || [ -z "$undo" ] || { unattended "$status"; "$undo"; }; rm -rf "$work"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 141' PIPE
trap 'exit 143' TERM

# unattended <status>: a way back runs to its end: no further signal
# stops it (restore has its own answer to one), and its output goes to
# .state/deploy.log once nobody can read it, since a write that fails
# would stop it too.
unattended() {
	trap '' HUP INT PIPE TERM
	case $1 in
	129 | 141) ;;
	*) if echo "deploy.sh: the deploy did not finish (status $1)" >&2; then return 0; fi ;;
	esac
	mkdir -p "$here/.state"
	exec >>"$here/.state/deploy.log" 2>&1
	echo "deploy.sh: $(date): the deploy was cut off (status $1)"
}
# shellcheck source=../upgrade.sh
. "$here/../upgrade.sh"
# A release only: a pre-release deploys to a Compose host
# (deploy/OPERATIONS.md, Pre-releases), since CLUSTER names the release,
# which a cluster's part at its pre-release would not satisfy.
[ -z "$version" ] || is_version "$version" || { echo "$usage" >&2; exit 2; }
# The Jobs of the sequence, each labeled aiyori.io/job with its name.
jobs="backup migrate rekey close-anonymous-polls audit-verify first-admin restore-check restore"

# build <dir> [file]: the rendered manifests, into the file (default
# $manifests). The production overlay's example address of the API server
# (OPERATIONS.md, "The production overlay") would cut the servers and the
# controller off from it: an overlay must name its cluster's.
build() {
	go tool -modfile="$here/../../tools/go.mod" kustomize build --load-restrictor LoadRestrictionsNone "$1" >"${2:-$manifests}"
	if grep -q 'cidr: 10\.0\.0\.10/32' "${2:-$manifests}"; then
		echo "$1 keeps the example API server address 10.0.0.10/32: set the cluster's (kubectl get endpoints kubernetes)" >&2
		exit 1
	fi
}

# namespace_of <kind> <name> [file]: the namespace the manifests (default
# $manifests) give the object.
namespace_of() {
	awk -v k="$1" -v n="$2" '/^---/ { kind = ""; name = "" } /^kind: / { kind = $2 } /^  name: / { name = $2 }
		/^  namespace: / && kind == k && name == n { print $2; exit }' "${3:-$manifests}"
}

has() { grep -q "^    aiyori.io/job: $1\$" "$manifests"; }

# recipients: the age keys (age1...) of the rendered ConfigMap
# backup-recipients, one a line, as kustomize prints a file of plain LF
# lines. SSH and plugin keys are left out: age-keygen -y, which the
# identity is checked with, reads neither identity.
recipients() {
	awk 'function done() { if (cm) printf "%s", keys; cm = 0; keys = "" }
		/^---/ { done(); next }
		{ sub(/\r$/, ""); sub(/[ \t]+$/, "") }
		/^  name: backup-recipients/ { cm = 1 }
		/^    age1[0-9a-z]+$/ { sub(/^ +/, ""); keys = keys $0 "\n" }
		END { done() }' "$manifests"
}

# confined <file>: every object of the manifests is in the instance's
# namespace or one of its sandbox namespaces, and the only cluster-scoped
# kind is those namespaces themselves; anything else refuses the file, so
# no manifest this script applies, with the deployer's credential, reaches
# the platform's namespace or the cluster (a ClusterRoleBinding, a Pod
# that mounts the administrator's Secret).
confined() {
	awk -v ns="$ns" '
		function allowed(n) { return n == ns || index(n, ns "-sandbox") == 1 }
		function check() {
			if (kind == "") return
			if (bad == "" && (kind == "Namespace" ? (space != "" || !allowed(name)) : !allowed(space))) bad = kind " " name " in \"" space "\""
		}
		/^---/ { check(); kind = name = space = ""; meta = 0; next }
		/^kind: / { kind = $2 }
		/^metadata:/ { meta = 1; next }
		/^[^ ]/ { meta = 0 }
		meta && /^  name: / { name = $2 }
		meta && /^  namespace: / { space = $2 }
		END { check(); if (bad != "") { print bad; exit 1 } }' "$1" >&2 || {
		echo "deploy.sh: refused, an object outside $ns and its sandbox namespaces (above)" >&2
		return 1
	}
}

# run_job <name> [timeout] [manifests]: the Job anew (its pod template
# cannot change), from the manifests (default $manifests), until it
# completes; its log when it does not.
run_job() {
	$kubectl -n "$ns" delete job "$1" --ignore-not-found --wait=true
	$kubectl apply --server-side -l "aiyori.io/job=$1" -f - <"${3:-$manifests}"
	if ! $kubectl -n "$ns" wait --for=condition=complete "job/$1" --timeout="${2:-10m}"; then
		$kubectl -n "$ns" logs "job/$1" >&2 || :
		echo "deploy.sh: the Job $1 failed" >&2
		return 1
	fi
}

# A release before anonymous_polls_since knows no anonymous poll (docs/explanation/documents-and-polls.md): it shows one as a form and would store each vote with its voter.
anonymous_polls_since=v0.5.0

# knows_anonymous_polls <manifests>: they hold the Job
# close-anonymous-polls, as those of anonymous_polls_since and later do.
knows_anonymous_polls() { grep -q '^    aiyori.io/job: close-anonymous-polls$' "$1"; }

# close_anonymous_polls <manifests>: the Job close-anonymous-polls of
# those manifests, a release's that knows anonymous polls, closes every
# open one, sealed and audited as at its time, before a release that
# knows none runs. The api and the work role stop first, so no poll is
# made or voted on after the Job read them; the release that runs next
# scales them up again, or back() does (stopped). A failure never stops
# the way back or the deploy.
close_anonymous_polls() {
	if knows_anonymous_polls "$1"; then
		stopped=1
		stop_roles || :
		run_job close-anonymous-polls 10m "$1" && return
	fi
	echo "deploy.sh: the open anonymous polls could not be closed (above); the release before shows them as forms that record each voter, so close them in it (deploy/OPERATIONS.md, Roll back)" >&2
}

# The overlay's platform/ (an instance on a shared cluster, ADR 0034): its
# Jobs that act as the cluster's administrator, in the platform's
# namespace, labeled with the instance; the instance's namespace never
# holds that credential.
has_platform() { [ -s "$platform" ] && grep -q "^    aiyori.io/job: $1\$" "$platform"; }

# run_platform_job <job> [timeout]: as run_job, for the instance's Job of
# that kind in the platform's namespace, selected by instance and kind so
# no other instance's Job is touched.
run_platform_job() {
	selector="aiyori.io/job=$1,aiyori.io/instance=$instance"
	$kubectl -n "$pns" delete job -l "$selector" --ignore-not-found --wait=true
	$kubectl apply --server-side -l "$selector" -f - <"$platform"
	if ! $kubectl -n "$pns" wait --for=condition=complete job -l "$selector" --timeout="${2:-10m}"; then
		$kubectl -n "$pns" logs -l "$selector" --tail=-1 >&2 || :
		echo "deploy.sh: the platform's Job $1 failed" >&2
		return 1
	fi
}

# restore: the database of the Job backup in place of the one migrate
# changed. The dump is encrypted to the operator's age keys and the
# identity (BACKUP_IDENTITY) stays on this machine: a Job's pod waits for
# the dump on its standard input; this script reads the encrypted dump
# out of that pod, decrypts it here and streams it in (stream). Before the
# platform's Job reset drops the database, the Job restore-check checks
# the backup as the Compose path does: its checksums, then the whole dump
# decrypted and its table of contents read by pg_restore --list, so a
# wrong identity or a broken backup leaves the database as it is. Then the Job restore starts and waits, ready,
# before the reset: a pod that cannot start (the volume, its image, the
# quota) fails the way back while nothing is dropped. pg_restore reads the
# dump's table of contents before it connects, so the waiting pod holds no
# session the reset would end.
#
# One rule: until the reset starts, every failure and an interruption
# delete both Jobs, whose pods would otherwise wait on their input and
# keep the volume backups. Once it started, nothing deletes the Jobs reset
# and restore: a failure, a timeout or an interruption leaves them as they
# are and says how to watch the restore (restore_left); only the Job's
# activeDeadlineSeconds ends it.
restore() {
	# shellcheck disable=SC2086 # the signals' names
	trap 'end_restore; trap - EXIT; rm -rf "$work"; exit 130' $signals
	if ! start restore-check || ! stream restore-check; then
		echo "deploy.sh: the backup does not match its SHA256SUMS, decrypt with BACKUP_IDENTITY or read as a dump; the database is as migrate left it" >&2
		end_restore
		return 1
	fi
	end_restore
	if ! start restore; then
		echo "deploy.sh: the Job restore did not start; nothing was dropped, the database is as migrate left it" >&2
		end_restore
		return 1
	fi
	# shellcheck disable=SC2086
	trap 'restore_left "deploy.sh was interrupted" || :; trap - EXIT; rm -rf "$work"; exit 130' $signals
	if has_platform reset && ! run_platform_job reset 30m; then
		restore_left "the Job reset failed"
		return 1
	fi
	if ! stream restore; then
		restore_left "the restore did not complete"
		return 1
	fi
	# shellcheck disable=SC2086
	trap '' $signals
}

# signals: those that stop restore. In the way back of a deploy the end of
# the terminal is not one of them (unattended).
signals="INT TERM"

# start <job>: the Job anew and its pod running, waiting for its input.
start() {
	$kubectl -n "$ns" delete job "$1" --ignore-not-found --cascade=foreground --wait=true
	$kubectl apply --server-side -l "aiyori.io/job=$1" -f - <"$manifests"
	$kubectl -n "$ns" wait --for=jsonpath='{.status.ready}'=1 "job/$1" --timeout=5m
}

# stream <job>: the decrypted dump streamed into the Job's pod, then the
# Job complete; its log when it is not. Once the whole dump was sent, the
# Job has 30 minutes whatever the attach returned: an idle connection is
# cut while pg_restore builds indexes, and the pod goes on.
stream() {
	decrypted_into "$1" $kubectl -n "$ns" attach -i "job/$1" -c "$1" || :
	if [ "$(cat "$decrypted")" != 0 ] ||
		! $kubectl -n "$ns" wait --for=condition=complete "job/$1" --timeout=30m; then
		$kubectl -n "$ns" logs "job/$1" >&2 || :
		return 1
	fi
}

# decrypted_into <job> <command>: the backup's dump, read out of the
# Job's pod and decrypted here, on the command's standard input; it fails
# when reading, decrypting (age checks every chunk and the end; its status
# is left in $decrypted) or the command fails. The command reads the
# stream to its end, so age never stops early on a closed pipe.
decrypted_into() {
	job=$1
	shift
	echo 1 >"$decrypted"
	{
		$kubectl -n "$ns" exec "job/$job" -c "$job" -- cat /backups/last/database.dump.age |
			age --decrypt --identity "$BACKUP_IDENTITY"
		echo $? >"$decrypted"
	} | "$@" >&2 && [ "$(cat "$decrypted")" = 0 ]
}

# end_restore: both Jobs and their pods gone, so none holds the volume
# backups. Only before a reset, or for a restore that completed.
end_restore() { $kubectl -n "$ns" delete job restore-check restore --ignore-not-found --cascade=foreground --wait=true >/dev/null || :; }

# restore_state: the Job restore as kubectl sees it.
restore_state() {
	case $($kubectl -n "$ns" get job restore -o 'jsonpath={.status.active}/{.status.succeeded}/{.status.failed}' 2>/dev/null || echo unknown) in
	*/[1-9]*/*) echo complete ;;
	*/*/[1-9]*) echo failed ;;
	[1-9]*/*) echo "still running" ;;
	*) echo "in a state kubectl does not tell" ;;
	esac
}

# restore_left <what happened>: after the reset, the Jobs stay; how the
# operator follows the restore.
restore_left() {
	cat >&2 <<-MSG
	deploy.sh: $1 once the reset had started: count the database as dropped. The Jobs reset and restore are left as they are; the Job restore is $(restore_state). Follow it:
	  kubectl -n $ns wait --for=condition=complete job/restore --timeout=12h
	  kubectl -n $ns logs -f job/restore
	Once it completed, run this again with DATABASE_RESTORED=yes: $again; the api and the work role stay stopped until then. Its activeDeadlineSeconds ends it. If it failed, delete it (kubectl -n $ns delete job restore) and run the same without DATABASE_RESTORED (deploy/OPERATIONS.md, Roll back on a cluster)
	MSG
}

rollouts() {
	for d in api work web; do
		$kubectl -n "$ns" rollout status "deployment/$d" --timeout=10m
	done
}

# stop_roles: the api and the work role at no replica, their pods gone;
# a namespace without them (a first deploy) has nothing to stop. The
# first stop keeps their replicas for start_roles.
stop_roles() {
	$kubectl -n "$ns" get deployment/api deployment/work >/dev/null 2>&1 || return 0
	[ -n "$replicas" ] || replicas="$($kubectl -n "$ns" get deployment/api -o 'jsonpath={.spec.replicas}') $($kubectl -n "$ns" get deployment/work -o 'jsonpath={.spec.replicas}')"
	$kubectl -n "$ns" scale deployment/api deployment/work --replicas=0
	selector='app.kubernetes.io/name in (api,work)'
	[ -z "$($kubectl -n "$ns" get pod -l "$selector" -o name)" ] ||
		$kubectl -n "$ns" wait --for=delete pod -l "$selector" --timeout=5m
}

# start_roles: the api and the work role at the replicas stop_roles found.
start_roles() {
	# shellcheck disable=SC2086 # two numbers
	set -- $replicas
	$kubectl -n "$ns" scale deployment/api --replicas="${1:-1}" && $kubectl -n "$ns" scale deployment/work --replicas="${2:-1}"
}

# back: the way back after a failure from step 4 on. Before migrate the
# database is as it was: a stop is undone and the release before runs on.
back() {
	echo "deploy.sh: the deploy failed; going back to ${running:-the release before}" >&2
	anchor_back
	if [ "$migrating" = 0 ]; then
		if [ "$stopped" = 0 ] || start_roles; then
			echo "deploy.sh: nothing was migrated; the release before runs again" >&2
		else
			echo "deploy.sh: the api and the work role did not start again; scale them up (deploy/OPERATIONS.md, Many instances on one platform)" >&2
		fi
		return
	fi
	if [ "$plan" = stop ] && [ "$stopped" = 1 ] && [ "$backed_up" = 0 ]; then
		echo "deploy.sh: the api and the work role stay stopped: restore the database's backup, then run DATABASE_RESTORED=yes $again" >&2
		return
	fi
	if [ "$plan" = stop ] && [ "$backed_up" = 1 ]; then
		stop_roles || :
		if ! restore; then
			echo "deploy.sh: the restore failed; the api and the work role stay stopped (deploy/OPERATIONS.md, Roll back on a cluster)" >&2
			return
		fi
	fi
	if [ ! -s "$previous" ]; then
		echo "deploy.sh: no release before is recorded; deploy it again with its overlay" >&2
		return
	fi
	gunzip <"$previous" >"$recorded" && confined "$recorded" || {
		echo "deploy.sh: the recorded release before is refused; deploy it again with its overlay" >&2
		return
	}
	# A restored database holds none of this release's anonymous polls.
	if ! { [ "$plan" = stop ] && [ "$backed_up" = 1 ]; } && ! knows_anonymous_polls "$recorded"; then
		close_anonymous_polls "$manifests"
	fi
	if $kubectl apply --server-side --force-conflicts -l '!aiyori.io/job' -f - <"$recorded" && rollouts; then
		monthly_audit "$recorded"
		echo "deploy.sh: rolled back; the release before runs again" >&2
	else
		echo "deploy.sh: the rollback failed too (deploy/OPERATIONS.md, Roll back on a cluster)" >&2
	fi
}

# monthly_audit <manifests>: the CronJob audit-verify, the Job of that name
# on the first of each month, made of its spec here, so an overlay changes
# both at once. A check that fails starts again until it verifies, a month
# at most: its pod stays, and is the target AuditVerifyFailing sees down.
# A credential that may not write CronJobs is named and stops nothing.
monthly_audit() {
	awk -v ns="$ns" '
		function flush() { if (job && spec != "") printf "%s", head spec; job = 0; inspec = 0; spec = "" }
		BEGIN {
			head = "apiVersion: batch/v1\nkind: CronJob\nmetadata:\n  name: audit-verify\n  namespace: " ns "\n" \
				"  labels:\n    app.kubernetes.io/name: audit-verify\n    app.kubernetes.io/part-of: aiyori\n" \
				"spec:\n  schedule: \"0 4 1 * *\"\n  concurrencyPolicy: Replace\n  successfulJobsHistoryLimit: 1\n  failedJobsHistoryLimit: 1\n" \
				"  jobTemplate:\n    spec:\n      backoffLimit: 10000\n"
		}
		/^---/ { flush(); next }
		/^    aiyori.io\/job: audit-verify$/ { job = 1 }
		/^spec:/ { inspec = 1; next }
		/^[^ ]/ { inspec = 0 }
		inspec && /^  backoffLimit: / { next }
		inspec { sub(/^      restartPolicy: Never$/, "      restartPolicy: OnFailure"); spec = spec "    " $0 "\n" }
		END { flush() }' "$1" >"$work/cronjob"
	[ ! -s "$work/cronjob" ] || $kubectl apply --server-side --force-conflicts -f - <"$work/cronjob" >/dev/null ||
		echo "deploy.sh: the monthly check of the audit chain is not scheduled: this credential needs get, create and patch on cronjobs.batch in $ns" >&2
}

# api_image <manifests>: the image of the Deployment api.
api_image() {
	awk '/^---/ { kind = name = "" } /^kind: / { kind = $2 } /^  name: / { name = $2 }
		kind == "Deployment" && name == "api" && /^ *(- )?image: / { print $NF; exit }' "$1"
}

# image_version: the vX.Y.Z an image reference is tagged with.
image_version() { sed -n 's/^[^@]*:\(v[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)\(@.*\)\{0,1\}$/\1/p'; }

# deployed_version: the release a deploy without a version puts there: the
# recorded one while the api's image stays, else the image's tag. An image
# by digest names none; the record then says so, and the next upgrade
# stops the roles first, the safe side.
deployed_version() {
	image=$(api_image "$manifests")
	if [ -n "$running" ] && [ -s "$previous" ] && gunzip <"$previous" >"$work/current" && [ "$(api_image "$work/current")" = "$image" ]; then
		echo "$running"
		return
	fi
	tagged=$(printf '%s\n' "$image" | image_version)
	[ -n "$tagged" ] || echo "deploy.sh: neither a version was given nor does the api's image name one, so the record has none: deploy with vX.Y.Z" >&2
	echo "$tagged"
}

# anchor <head or empty>: the head audit-verify checks the chain against,
# in the ConfigMap release of the instance's namespace. On a shared
# platform that is a copy of the head the platform kept; a tenant who
# changes it before the Job reads it only fails the deploy, which goes back
# to the release the platform recorded. In a namespace of its own it is the
# record itself, which keeps the head before as held-audit-head until the
# chain passed: anchor_back, or the next run (read_record), takes it back.
anchor() {
	anchored=1
	if [ "$state_ns" != "$ns" ] || [ -z "$present" ]; then
		$kubectl -n "$ns" create configmap release --from-literal=audit-head="$1" --dry-run=client -o yaml |
			$kubectl apply --server-side --force-conflicts -f -
	elif [ -n "$held_head" ] || [ "$last_head" != "$1" ]; then
		$kubectl -n "$ns" patch configmap release --type merge -p "{\"data\":{\"audit-head\":\"$1\",\"held-audit-head\":\"$last_head\"}}"
	fi
}

# anchor_back: after a deploy that failed, the head kept before is again the
# one the monthly check and the next deploy hold the chain to.
anchor_back() {
	[ -n "$anchored" ] || return 0
	if [ "$state_ns" != "$ns" ] || [ -z "$present" ]; then
		anchor "$last_head" >/dev/null
	else
		$kubectl -n "$ns" patch configmap release --type merge -p "{\"data\":{\"audit-head\":\"$last_head\",\"held-audit-head\":\"\"}}" >/dev/null
	fi || echo "deploy.sh: the audit head kept before could not be put back into the ConfigMap release of $ns; the next deploy does" >&2
}

# verify_audit <manifests>: the Job audit-verify, and the head it prints in
# head. The log is the instance's namespace's, so a tenant's to influence:
# only a head goes on from here.
verify_audit() {
	run_job audit-verify 10m "$1" || return 1
	head=$($kubectl -n "$ns" logs job/audit-verify | tail -n 1)
	is_audit_head "$head" || { echo "deploy.sh: audit-verify ended its log with no head" >&2; return 1; }
	# An empty chain's head anchors nothing, and a chain that had entries is
	# never empty again: also a restored one starts with some.
	case $head/${last_head:-0:} in 0:*/0:*) ;; 0:*) echo "deploy.sh: audit-verify saw no entry, but the chain had some" >&2; return 1 ;; esac
}

# waive_anchor <why>: the chain is verified from its start, so entries
# removed from its end before now do not show: said, kept in the record
# (anchor-waived, and the head before as replaced-audit-head) and, for the
# cluster's own monitoring, a Warning event AuditAnchorWaived on the
# ConfigMap release. A credential that may not write events only loses that.
waive_anchor() {
	echo "deploy.sh: WARNING: THE AUDIT CHAIN IS VERIFIED WITHOUT AN ANCHOR: $1. Entries removed from its end before now do not show; compare with a head kept elsewhere (deploy/OPERATIONS.md, Audit log)" >&2
	[ -z "$last_head" ] || replaced_head=$last_head
	waived=$(date +%s)
	now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	printf '%s\n' 'apiVersion: v1' 'kind: Event' 'type: Warning' 'reason: AuditAnchorWaived' \
		'message: The audit chain was verified without the head kept before (deploy/OPERATIONS.md, Audit log).' \
		"metadata: { name: audit-anchor-waived-$waived, namespace: $ns }" \
		"involvedObject: { apiVersion: v1, kind: ConfigMap, name: release, namespace: $ns }" \
		'source: { component: deploy.sh }' "firstTimestamp: $now" "lastTimestamp: $now" 'count: 1' |
		$kubectl apply --server-side -f - >/dev/null || echo "deploy.sh: no event AuditAnchorWaived: this credential may not write events in $ns" >&2
}

# anchor_monthly: the new head for the monthly check too, which reads it
# from the instance's namespace, where a shared platform keeps no record.
anchor_monthly() { [ "$state_ns" = "$ns" ] || anchor "$head" >/dev/null; }

# kept_field <jsonpath>: recorded, but a read that fails stops the script:
# a head that cannot be read is not one that was never kept, and the chain
# would go unchecked against it.
kept_field() { [ -z "$present" ] || $kubectl -n "$state_ns" get configmap "$state_cm" -o "jsonpath=$1"; }

# read_record: what the record keeps besides the running release: the
# head kept last, the ACL's checksum, the way back (before_*) and the head
# kept when the Job backup last ran. All of it is written back into the
# record (write_record), so a value that is not what it should be stops
# the script before anything changes.
read_record() {
	present=$($kubectl -n "$state_ns" get configmap "$state_cm" --ignore-not-found -o name)
	last_head=$(kept_field '{.data.audit-head}')
	last_acl=$(kept_field '{.data.redis-acl}')
	before_version=$(kept_field '{.data.previous-version}')
	before_head=$(kept_field '{.data.previous-audit-head}')
	before_stopped=$(kept_field '{.data.previous-stopped}')
	recorded '{.binaryData.previous-manifests\.gz}' | base64 -d >"$work/before" 2>/dev/null || : >"$work/before"
	backup_head=$(kept_field '{.data.backup-audit-head}')
	replaced_head=$(kept_field '{.data.replaced-audit-head}')
	held_head=$(kept_field '{.data.held-audit-head}')
	waived=$(kept_field '{.data.anchor-waived}')
	bad=
	for h in "$last_head" "$before_head" "$backup_head" "$replaced_head" "$held_head"; do
		[ -z "$h" ] || is_audit_head "$h" || bad="an audit head"
	done
	[ -z "$held_head" ] || last_head=$held_head
	[ -z "$before_version" ] || is_version "$before_version" || bad="previous-version"
	case $before_stopped in "" | yes) ;; *) bad="previous-stopped" ;; esac
	case $last_acl$waived in *[!0-9]*) bad="redis-acl or anchor-waived" ;; esac
	[ -z "$bad" ] || {
		echo "deploy.sh: refused, $bad in the ConfigMap $state_cm of $state_ns is not what deploy.sh writes there: find out who changed it (deploy/OPERATIONS.md, Audit log)" >&2
		exit 1
	}
}

# write_record <version> <head> <gzipped manifests>: the record, whole.
# kubectl writes the values, so none of them can become a field of its own,
# and the manifests follow as base64 on stdin: $kubectl may run where
# their files are not (make k8s-smoke runs it in the cluster's node). It
# holds no secret.
write_record() {
	$kubectl -n "$state_ns" create configmap "$state_cm" --from-literal=version="$1" --from-literal=audit-head="$2" \
		--from-literal=redis-acl="${acl:-$last_acl}" --from-literal=previous-version="$before_version" \
		--from-literal=previous-audit-head="$before_head" --from-literal=previous-stopped="$before_stopped" \
		--from-literal=backup-audit-head="$backup_head" --from-literal=replaced-audit-head="$replaced_head" \
		--from-literal=held-audit-head= --from-literal=anchor-waived="$waived" \
		--dry-run=client -o yaml >"$work/record"
	{
		cat "$work/record"
		printf 'binaryData:\n  manifests.gz: "%s"\n  previous-manifests.gz: "%s"\n' "$(base64 <"$3" | tr -d '\n')" "$(base64 <"$work/before" | tr -d '\n')"
	} | $kubectl apply --server-side --force-conflicts -f -
}

# backup_replaces: the Job backup is about to replace the volume's last
# backup. The record then names the head that belongs to the new one, and
# no longer a way back that needs the old.
backup_replaces() {
	backup_head=$last_head
	set -- "\"backup-audit-head\":\"$backup_head\""
	if [ "$before_stopped" = yes ]; then
		before_version='' before_head='' before_stopped=''
		: >"$work/before"
		set -- "$1,\"previous-version\":\"\",\"previous-audit-head\":\"\",\"previous-stopped\":\"\"},\"binaryData\":{\"previous-manifests.gz\":\"\""
	fi
	[ -z "$present" ] ||
		$kubectl -n "$state_ns" patch configmap "$state_cm" --type merge -p "{\"data\":{$1}}"
}

# by_hand: the commands rollback and restore (the head of this file).
by_hand() {
	read_record
	recorded '{.binaryData.manifests\.gz}' | base64 -d >"$previous" 2>/dev/null || : >"$previous"
	# The Jobs are the running release's, whatever tree this runs from.
	if [ -s "$previous" ] && gunzip <"$previous" >"$recorded" && confined "$recorded"; then
		cp "$recorded" "$manifests"
	else
		echo "deploy.sh: no deploy of $ns is recorded that $command could start from; deploy its release with its overlay" >&2
		exit 1
	fi
	if [ "$command" = rollback ]; then
		to=$before_version database=$before_stopped kept=$before_head
		if [ ! -s "$work/before" ] || ! gunzip <"$work/before" >"$recorded" || ! confined "$recorded"; then
			echo "deploy.sh: the record of $ns names no release to go back to: 0.5.0 and older kept none, a rollback leaves none, and a later Job backup replaced the one it needed (deploy/OPERATIONS.md, Roll back on a cluster)" >&2
			exit 1
		fi
		cp "$work/before" "$previous"
	else
		to=$running database=yes kept=$backup_head
		# The deploy that took the backup kept the head with it, unless it
		# was the first here, which backed up an empty database.
		[ -n "$kept" ] || [ -z "$running" ] || older "$running" v0.5.1 || {
			echo "deploy.sh: refused, the record of $ns holds no audit head for the last Job backup: it was taken before this namespace had data, or the record was changed" >&2
			exit 1
		}
	fi
	if [ "$database" = yes ] && [ "${DATABASE_RESTORED:-}" != yes ]; then
		has backup || {
			echo "deploy.sh: $overlay has no Job backup: restore the database's own backup from before the upgrade, then run DATABASE_RESTORED=yes $again" >&2
			exit 1
		}
		no_leftover_restore
		way_back
	fi
	undo=unfinished
	if [ "$database" = yes ]; then
		stop_roles
		[ "${DATABASE_RESTORED:-}" = yes ] || {
			signals="HUP INT TERM"
			restore || exit 1
			trap 'exit 129' HUP
			trap 'exit 130' INT
			trap 'exit 143' TERM
		}
		[ "$last_head" = "$kept" ] || replaced_head=$last_head
		case $kept in "" | 0:*) waive_anchor "no audit head was kept with the database put back" ;; esac
	else
		kept=$last_head
		knows_anonymous_polls "$recorded" || close_anonymous_polls "$manifests"
	fi
	if [ "$command" = restore ]; then
		run_job migrate 15m "$recorded"
		run_job rekey 10m "$recorded"
	fi
	$kubectl apply --server-side --force-conflicts -l '!aiyori.io/job' -f - <"$recorded"
	rollouts
	monthly_audit "$recorded"
	if [ "$command" = rollback ]; then
		before_version='' before_head='' before_stopped=''
		: >"$work/before"
	fi
	anchor "$kept"
	write_record "$to" "$kept" "$previous"
	undo=
	if ! verify_audit "$recorded"; then
		echo "deploy.sh: ${to:-the release} runs, but its audit chain does not verify against the head kept with that database: treat it as an incident (deploy/OPERATIONS.md, Audit log)" >&2
		exit 1
	fi
	write_record "$to" "$head" "$previous"
	anchor_monthly
	echo "$command: ${to:-the recorded release} runs in $ns; audit chain verified, head kept in the ConfigMap $state_cm of $state_ns"
}

# unfinished: rollback or restore stopped halfway.
unfinished() { echo "deploy.sh: the $command did not finish; run it again: $again" >&2; }

# push_keys: every key the ExternalSecrets read that the store lacks,
# generated as deploy/compose/secrets.sh generates a host's, written
# through External Secrets only where the store has none (PushSecret,
# IfNotExists), so a new release's key needs no hand step and no key is
# ever replaced. Keys secrets.sh does not make (the bucket's, the
# administrator's) stay the platform's. Nothing is printed; the Secret
# goes to the API server on stdin and is deleted once pushed. Then the
# ExternalSecrets read the store again.
push_keys() {
	grep -q '^kind: ExternalSecret$' "$manifests" || return 0
	store=$(awk '/^ *secretStoreRef:$/ { getline k; getline n; sub(/.*kind: /, "", k); sub(/.*name: /, "", n); print k, n; exit }' "$manifests")
	keys=$(sed -n 's/^ *key: aiyori\/\([a-z0-9_]*\)$/\1/p' "$manifests" | sort -u)
	generated=$work/generated
	mkdir "$generated"
	"$here/../compose/secrets.sh" "$generated"
	{
		printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: keys-new\n  namespace: %s\ntype: Opaque\ndata:\n' "$ns"
		for k in $keys; do
			# An older key is empty until a rotation; some stores refuse an
			# empty value, and Aiyori reads none as none.
			[ -s "$generated/secrets/$k" ] || [ ! -f "$generated/secrets/$k" ] || printf none >"$generated/secrets/$k"
			[ ! -f "$generated/secrets/$k" ] || printf '  %s: "%s"\n' "$k" "$(base64 <"$generated/secrets/$k" | tr -d '\n')"
		done
		printf -- '---\napiVersion: external-secrets.io/v1alpha1\nkind: PushSecret\nmetadata:\n  name: keys\n  namespace: %s\n' "$ns"
		printf 'spec:\n  updatePolicy: IfNotExists\n  deletionPolicy: None\n  secretStoreRefs: [{ kind: %s, name: %s }]\n' $store
		printf '  selector: { secret: { name: keys-new } }\n  data:\n'
		for k in $keys; do
			[ ! -f "$generated/secrets/$k" ] || printf '    - match: { secretKey: %s, remoteRef: { remoteKey: aiyori/%s } }\n' "$k" "$k"
		done
	} | $kubectl apply --server-side -f - >/dev/null
	rm -rf "$generated"
	$kubectl -n "$ns" wait --for=condition=Ready pushsecret/keys --timeout=5m
	$kubectl -n "$ns" delete pushsecret/keys secret/keys-new
	$kubectl -n "$ns" annotate externalsecret --all force-sync="$(date +%s)" --overwrite >/dev/null
	$kubectl -n "$ns" wait --for=condition=Ready externalsecret --all --timeout=5m
}

# restart_redis: Redis reads its ACL only at start; a changed ACL (a new
# user or password, kept by its checksum in the ConfigMap release)
# restarts it. What it holds may be lost (ADR 0007).
restart_redis() {
	$kubectl -n "$ns" get deployment/redis >/dev/null 2>&1 || return 0
	acl=$($kubectl -n "$ns" get secret redis-users-acl -o 'jsonpath={.data.redis_users_acl}' | cksum | cut -d ' ' -f 1)
	[ "$acl" != "$last_acl" ] || return 0
	$kubectl -n "$ns" rollout restart deployment/redis
	$kubectl -n "$ns" rollout status deployment/redis --timeout=5m
}

# recorded <jsonpath>: a field of the record of the last deploy. On a
# shared platform it lives in the platform's namespace, as release-<instance>:
# the instance's namespace is the tenant's to write, and a release, an
# audit head or manifests read from there would steer what this script
# applies with the platform's credential. A namespace of its own keeps it
# as the ConfigMap release.
recorded() { $kubectl -n "$state_ns" get configmap "$state_cm" -o "jsonpath=$1" 2>/dev/null || :; }

if [ -d "$overlay/platform" ]; then
	build "$overlay/platform"
	cp "$manifests" "$platform"
	pns=$(sed -n 's/^  namespace: //p' "$platform" | head -n 1)
	instance=$(sed -n 's/^    aiyori.io\/instance: //p' "$platform" | head -n 1)
fi
build "$overlay"
ns=$(namespace_of Deployment api)
[ -n "$ns" ] || ns=aiyori
confined "$manifests"
state_ns=$ns state_cm=release
[ ! -s "$platform" ] || state_ns=$pns state_cm=release-$instance
# What finishes a way back this script could not: after a failed deploy the
# record still names the release before as the running one.
again="deploy/kubernetes/deploy.sh restore $overlay"
[ "$command" != rollback ] || again="deploy/kubernetes/deploy.sh rollback $overlay"
running=$(recorded '{.data.version}')
# A namespace deployed before the record (0.2.0 and older) runs the
# release its api's image is tagged with or, for an image pinned by
# digest alone as OPERATIONS installs it, the release the operator states
# (RUNNING=vX.Y.Z); nothing the release writes itself, such as its log,
# decides whether it is stopped. On a shared platform the instance's own
# Deployment is no source for it. Without either the upgrade stops the
# release before, the safe side.
if [ -z "$running" ] && [ ! -s "$platform" ]; then
	running=$($kubectl -n "$ns" get deployment/api -o 'jsonpath={.spec.template.spec.containers[0].image}' 2>/dev/null | image_version || :)
	[ -n "$running" ] || running=${RUNNING:-}
fi
if [ -n "$running" ] && ! is_version "$running"; then
	echo "deploy.sh: refused, the recorded release is no vX.Y.Z" >&2
	exit 1
fi
backed_up=0
stopped=0
migrating=0
anchored=
replicas=

# no_leftover_restore: a Job restore an earlier deploy left after its reset
# is the operator's (restore_left): one that completed goes with the next
# backup, any other stops this command before anything changes.
no_leftover_restore() {
	[ -n "$($kubectl -n "$ns" get job restore --ignore-not-found -o name 2>/dev/null)" ] && [ "$(restore_state)" != complete ] || return 0
	echo "deploy.sh: the Job restore of an earlier way back is $(restore_state) in $ns, after its reset dropped the database: follow it (deploy/OPERATIONS.md, Roll back on a cluster), then delete it: kubectl -n $ns delete job restore" >&2
	exit 1
}

# way_back: everything the restore of the Job backup needs, checked before
# anything changes: the identity, one of the ConfigMap's keys; age on this
# machine; and the right to exec and attach in the instance's namespace, the
# only rights it needs beyond applying the Jobs.
way_back() {
	refuse() { echo "deploy.sh: the way back restores the backup's database: $1 (deploy/OPERATIONS.md, Backup and restore)" >&2; exit 1; }
	[ -r "${BACKUP_IDENTITY:-}" ] || refuse "run again with BACKUP_IDENTITY naming the age identity file"
	command -v age >/dev/null && command -v age-keygen >/dev/null || refuse "install age (age and age-keygen) on this machine"
	key=$(age-keygen -y "$BACKUP_IDENTITY") && recipients | grep -qxF "$key" ||
		refuse "BACKUP_IDENTITY is no age identity file (age-keygen; not SSH, plugin or passphrase-protected), or its public key is none of the ConfigMap backup-recipients"
	# kubectl 1.30 and later open exec and attach over WebSockets, which
	# the API server authorizes as get; older ones as create.
	for r in pods/exec pods/attach; do
		for verb in get create; do
			$kubectl auth can-i "$verb" "$r" -n "$ns" >/dev/null || refuse "this credential may not $verb $r in $ns"
		done
	done
}

if [ "$command" != deploy ]; then
	by_hand
	exit
fi
read_record
# The database that release needs is gone since the upgrade: applied like
# this it would start on the newer schema.
if [ -n "$version" ] && [ "$version" = "$before_version" ] && [ "$before_stopped" = yes ] && [ "${DATABASE_RESTORED:-}" != yes ]; then
	echo "deploy.sh: refused, $version was stopped for the upgrade to $running and cannot use its database: deploy/kubernetes/deploy.sh rollback $overlay goes back with the backup's (deploy/OPERATIONS.md, Roll back on a cluster)" >&2
	exit 1
fi
plan=go
if [ -n "$version" ]; then
	settings=$(upgrade_settings <"$here/../upgrade.env")
	# shellcheck disable=SC2086 # FROM and STOP, two words
	plan=$(upgrade_plan "$running" $settings)
fi
# Without the Job backup, the operator states that the database's own
# backup was taken (BACKUP_TAKEN=yes); the way back is then theirs.
if [ "$plan" = stop ] && ! has backup && [ "${BACKUP_TAKEN:-}" != yes ]; then
	echo "deploy.sh: $version stops the release before and $overlay has no Job backup: back the database up, then run again with BACKUP_TAKEN=yes" >&2
	exit 1
fi
# The Job backup encrypts to the overlay's ConfigMap backup-recipients and
# writes nothing without a key there. A release that stops the one before
# goes back through that backup (way_back).
if has backup && [ -z "$(recipients)" ]; then
	echo "deploy.sh: $overlay has no age public key (age1..., from age-keygen; SSH and plugin keys are not supported) in its ConfigMap backup-recipients; one per line, plain LF lines without trailing spaces (deploy/OPERATIONS.md, Backup and restore)" >&2
	exit 1
fi
! has backup || no_leftover_restore
if [ "$plan" = stop ] && has backup; then way_back; fi
# The cluster's part (sandbox/cluster: OpenSandbox's CRDs, the admission
# policies) must be at least the release this one's controller and
# policies were written for. An overlay that holds it applies it in step
# 2; one that leaves it to the platform needs the platform's cluster.sh to
# have recorded CLUSTER or later, which this deploy, with the instance's
# credential, cannot apply itself.
build "$overlay/sandbox" "$sandbox"
cluster=$(cluster_setting <"$here/upgrade.env")
if [ "$cluster" != - ] && ! grep -q '^kind: CustomResourceDefinition$' "$sandbox"; then
	# Only a missing record means cluster.sh has not run; a read that fails
	# (Forbidden: the platform's overlays/cluster lacks this deployer) says so with kubectl's error.
	at=$($kubectl -n aiyori-platform get configmap cluster-release --ignore-not-found -o 'jsonpath={.data.version}') || {
		echo "deploy.sh: refused, the ConfigMap cluster-release of aiyori-platform cannot be read (above): this credential needs get on it, which the platform's overlays/cluster grants its deployers (deploy/OPERATIONS.md, Many instances on one platform)" >&2
		exit 1
	}
	if ! is_version "$at" || older "$at" "$cluster"; then
		echo "deploy.sh: refused, the cluster's part is at ${at:-no recorded release}, and this release needs $cluster or later: its administrator runs deploy/kubernetes/cluster.sh <cluster overlay> $cluster (or newer) first (deploy/OPERATIONS.md, Many instances on one platform)" >&2
		exit 1
	fi
fi
recorded '{.binaryData.manifests\.gz}' | base64 -d >"$previous" 2>/dev/null || : >"$previous"

# kustomize puts the namespaces first.
$kubectl apply --server-side -f - <"$sandbox"
$kubectl -n "$(namespace_of Deployment opensandbox-controller "$sandbox")" rollout status deployment/opensandbox-controller --timeout=5m

# shellcheck disable=SC2086 # the Jobs' names
$kubectl -n "$ns" delete job $jobs --ignore-not-found --wait=true
$kubectl apply --server-side -l '!aiyori.io/job,aiyori.io/after-migrate!=true' -f - <"$manifests"
push_keys
restart_redis
! has_platform provision || run_platform_job provision

undo=back
# Going back to a release before anonymous polls, the running release,
# which knows them, closes them first with its recorded Job.
if [ -n "$version" ] && older "$version" "$anonymous_polls_since" && [ -s "$previous" ]; then
	if gunzip <"$previous" >"$recorded" && confined "$recorded"; then
		! knows_anonymous_polls "$recorded" || close_anonymous_polls "$recorded"
	else
		echo "deploy.sh: the recorded release is refused, so its anonymous polls stay open; close them in the release before (deploy/OPERATIONS.md, Roll back)" >&2
	fi
fi
if [ "$plan" = stop ]; then
	echo "deploy.sh: $version stops the api and the work role of ${running:-the running release} first (deploy/upgrade.env)"
	stopped=1
	stop_roles
fi
if has backup; then
	# A check an interrupted deploy left, or a restore that completed, would
	# hold the volume; any other restore stopped this deploy above.
	end_restore
	backup_replaces
	run_job backup 30m
	backed_up=1
fi
migrating=1
run_job migrate 15m
run_job rekey
# The manifests are the source of truth: forcing takes back .spec.replicas
# from the stop's scale, which would otherwise conflict and leave the api
# and work at zero after the migration ran.
$kubectl apply --server-side --force-conflicts -l '!aiyori.io/job' -f - <"$manifests"
rollouts
kept=$last_head
running_head=$kept
why=
if [ "${DATABASE_RESTORED:-}" = yes ]; then
	# The head names entries the restored database need not have.
	kept=
	why="the operator says that the database was restored (DATABASE_RESTORED)"
elif [ -z "$kept" ] && [ -n "$present" ]; then
	why="the record of $ns holds no audit head"
fi
anchor "$kept"
verify_audit "$manifests"
[ -z "$why" ] || waive_anchor "$why"
# A first admin's invitation that fails (its mail) leaves the release
# running; the next deploy invites again.
! has first-admin || run_job first-admin || echo "deploy.sh: the first admin was not invited; the release runs, the next deploy tries again" >&2

monthly_audit "$manifests"

[ -n "$version" ] || version=$(deployed_version)
# The same release again keeps the way back it has.
if [ -z "$version" ] || [ "$version" != "$running" ]; then
	before_version=$running before_head=$running_head before_stopped=
	[ "$plan" != stop ] || before_stopped=yes
	cp "$previous" "$work/before"
fi
gzip -9n <"$manifests" >"$recorded"
write_record "$version" "$head" "$recorded"
undo=
anchor_monthly
echo "deployed: ${version:-$overlay} into $ns; audit chain verified, head kept in the ConfigMap $state_cm of $state_ns"
