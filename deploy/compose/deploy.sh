#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Installs, starts, upgrades or rolls back a Compose host by
# deploy/OPERATIONS.md, without a person (ADR 0034). It runs from a
# release's unpacked deploy/ bundle and needs no git checkout and no
# Makefile: the directory that holds deploy/ is the host's root.
#
#   deploy/compose/deploy.sh install vX.Y.Z # the first release of a new host: verify, unpack deploy/, start, smoke test, first admin
#   deploy/compose/deploy.sh start          # secrets, database logins, Redis ACL, every service
#   deploy/compose/deploy.sh release vX.Y.Z # verify, stop if asked, backup, unpack deploy/, start, smoke test, audit chain
#   deploy/compose/deploy.sh verify vX.Y.Z <empty dir>  # only the checks; dir/images.checked
#   deploy/compose/deploy.sh rollback <backup dir>      # the deploy/, images and, after a stop, database a release replaced
#   deploy/compose/deploy.sh restore <backup dir> [vX.Y.Z] # a backup onto this host, new or broken: secrets, database, attachments, schedule
#   deploy/compose/deploy.sh prune <backup dir>         # after a release: of the backups before a release only this one, of the images only those still needed
#   deploy/compose/deploy.sh smoke          # the API and /docs/ through Caddy
#   deploy/compose/deploy.sh audit          # audit-verify against the head kept last, keeping the new one
#   deploy/compose/deploy.sh schedule       # install or update the daily backup and monthly audit (schedule.sh)
#
# start is what `make dev-up` and a release share: secrets.sh, PostgreSQL
# first so init.sql finds its extensions, init.sql again for logins a
# release adds, Redis again when the ACL changed (it reads it only at
# start), then `up --wait`, which runs certs, migrate and rekey before the
# api and the work role.
#
# release stops at its first failure. It checks before it changes
# anything (verify): GitHub names the tag's commit and it is on main,
# and the release's images.env and deploy/ bundle carry the release
# workflow's keyless certificate for a push of that tag at that commit,
# checked before either is read (docs/adr/0028-release-trust.md);
# images.env, never sourced, holds exactly three images by digest
# (check-images); those images and their SBOMs carry the same
# certificate. A personal signature on the git tag is not needed. Then
# the bundle's deploy/upgrade.env (deploy/upgrade.sh) against the release
# the host runs (.state/release, or before that record its api image's
# version): a host older than its FROM is refused, one older than its STOP
# stops the api and the work role first, and starts them again when the
# backup then fails; such a release needs the backup's age identity in
# BACKUP_IDENTITY first. Then a backup into BACKUP_DIR (default
# /var/backups/aiyori/<date>-before-<tag>, with the time after it when the
# day has that already) with the running images as
# images.env.previous, the running deploy/ as deploy.previous.tar.gz and,
# after a stop, the mark "stopped"; the bundle's deploy/ over the host's
# (its .state and .env stay), the checked lines in deploy/compose/.env,
# start, smoke, and audit-verify against the head the last run kept
# (.state/audit-head). Then it records the release and keeps one way back
# (prune): its backup, the release's images and those the backup rolls
# back to; older ones go. A failure after the backup, and a signal that
# stops the script (an SSH session that drops, Ctrl-C), rolls back by
# itself: rollback puts the deploy/ and the images back and, when the
# release had stopped the one before, the backup's database, which that
# release could no longer use; of the images it then removes only those
# of the failed release, and no backup. A release that could not even do
# that (the host lost power) is finished by the next one (unfinished).
# install is release without the
# backup, for a host that has no secrets yet; with FIRST_ADMIN_EMAIL in
# .env it invites the first admin.
#
# install, release and start (on a host that has run a release) install
# the host's schedule (schedule.sh): the daily backup, the monthly audit
# and the WAL archive where it is on. start does it too because a
# release runs the new start from the release before's script; a host
# has run a release when .state/release exists, which a developer's
# `make dev-up` never writes. A schedule that does not install fails
# nothing: it says so, and BackupTooOld fires (schedule.sh, mark).
#
# install, release, rollback, restore, start and audit hold the host's lock
# (host_lock, compose.sh), so a scheduled backup waits for them and they
# for it.
#
# make exports SHELLOPTS (Makefile); keep this script's nounset away
# from the tools it starts, whose shell wrappers do not expect it.
export -n SHELLOPTS
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
state=${AIYORI_STATE:-$here/.state}
# The signer a release's files and images must carry. Readonly before anything is
# downloaded, so nothing read later can steer the signature check.
readonly repository=${AIYORI_REPOSITORY:-data-insights-ai/aiyori}
readonly issuer=https://token.actions.githubusercontent.com
# shellcheck source=compose.sh
. "$here/compose.sh"
# shellcheck source=../upgrade.sh
. "$here/../upgrade.sh"

# traefik_alone: behind Traefik, Caddy believes a PROXY protocol header
# from TRAEFIK_ADDRESS alone, which holds only while nothing but Traefik
# and web is on TRAEFIK_NETWORK: another container there could take that
# address (ARP needs no more than Docker's default capabilities) and name
# any client. So start refuses a network with a third member.
traefik_alone() {
	local net address name ip others=""
	net=$(compose_setting TRAEFIK_NETWORK)
	[ -n "$net" ] || return 0
	address=$(compose_setting TRAEFIK_ADDRESS)
	while read -r name ip; do
		[ -n "$name" ] || continue
		case "$name" in aiyori-web-[0-9]*) continue ;; esac
		[ "${ip%/*}" = "$address" ] || others="$others $name"
	done < <(docker network inspect -f '{{range .Containers}}{{.Name}} {{.IPv4Address}}{{"\n"}}{{end}}' "$net")
	[ -z "$others" ] || {
		echo "deploy.sh: $net holds more than Traefik ($address) and web:$others; give Aiyori a network of its own with Traefik (deploy/OPERATIONS.md, Behind a reverse proxy)" >&2
		return 1
	}
}

# cpus_fit: no CPU limit of compose.yaml's *_CPUS settings, as the
# environment, .env or its default sets it, exceeds the CPUs Docker has:
# Docker would refuse to create that container midway through `up`, so
# start refuses before it with the setting to lower.
cpus_fit() {
	local have name default value over=""
	have=$(docker info --format '{{.NCPU}}' 2>/dev/null || true)
	printf '%s\n' "$have" | grep -Eq '^[0-9]+$' || return 0
	while read -r name default; do
		value=${!name:-$(compose_setting "$name")}
		value=${value:-$default}
		awk -v v="$value" -v n="$have" 'BEGIN { exit !(v + 0 > n + 0) }' || continue
		over="$over $name=$value"
	done < <(sed -n 's/.*cpus: "\${\([A-Z_]*_CPUS\):-\([0-9.]*\)}".*/\1 \2/p' "$here/compose.yaml")
	[ -z "$over" ] || {
		echo "deploy.sh: Docker has $have CPUs, fewer than$over; set each to at most $have in deploy/compose/.env (deploy/OPERATIONS.md, Sizing)" >&2
		return 1
	}
}

start() {
	local acl=""
	traefik_alone
	cpus_fit
	[ ! -f "$state/secrets/redis_users_acl" ] || acl=$(cksum <"$state/secrets/redis_users_acl")
	"$here/secrets.sh" "$state"
	remount
	postgres_up
	compose exec -T postgres psql -q -U postgres -d aiyori -v ON_ERROR_STOP=1 -f /docker-entrypoint-initdb.d/init.sql >/dev/null
	[ "$acl" = "$(cksum <"$state/secrets/redis_users_acl")" ] || compose up -d --force-recreate --wait redis
	compose up -d --wait
	[ ! -f "$state/release" ] || schedule
}

# postgres_18 is the last released image of PostgreSQL 18, which reads the
# data of a host whose container of it is gone (a stack that was taken down).
readonly postgres_18=ghcr.io/data-insights-ai/aiyori-postgres@sha256:73b9ffb7e8d450113abedcabedf8df7dcfb73dea724382f53c42f3da729b38dd

# postgres_up starts PostgreSQL, the only way this script does: a new major
# does not read the data of the one before, so its data moves first
# (postgres/upgrade.sh), with the server of the image that ran until now.
# The data before stays beside it, and a move that is cut off starts over.
postgres_up() {
	local plan ran image=$postgres_18
	# The release a rollback unpacked may know no upgrade; the script then
	# still lies there, but its container does not have it.
	if grep -qs 'postgres/upgrade\.sh' "$here/compose.yaml"; then
		plan=$(postgres_data plan) || return 1
		if [ "$plan" = upgrade ]; then
			echo "deploy.sh: PostgreSQL has a new major version; moving its data, nothing runs meanwhile"
			compose stop api work postgres || return 1
			# By its id: a development image's name is the new one's already.
			ran=$(compose ps -aq postgres) || ran=""
			[ -z "$ran" ] || [ "$(postgres_env container "$ran")" != 18 ] || image=$(docker container inspect --format '{{.Image}}' "$ran") || return 1
			# shellcheck disable=SC2016 # the container's own variables
			AIYORI_POSTGRES_IMAGE=$image postgres_run /bin/sh -c '
				set -e
				server=/var/lib/postgresql/$PG_MAJOR/server
				rm -rf "$server"
				mkdir "$server"
				cd /usr/local
				cp -RP bin lib share "$server/"' &&
				postgres_data run || return 1
		fi
	fi
	compose up -d --wait postgres
}

# postgres_run <program> <argument>...: a one-off container on the host's
# data, hardened as the service. When this script is stopped its container
# runs on, and two servers on the same data destroy it: so it has a name of
# its own, and whoever starts anything on the data removes it first.
postgres_run() {
	local program=$1
	shift
	postgres_alone || return 1
	compose run --name "$postgres_one" --rm --no-deps -T --entrypoint "$program" postgres "$@"
}
readonly postgres_one=aiyori-postgres-upgrade
postgres_alone() {
	docker rm -f "$postgres_one" >/dev/null 2>&1 || :
	[ -z "$(docker ps -aq --filter "name=^/$postgres_one$")" ] ||
		{ echo "deploy.sh: could not remove the container $postgres_one, which works on the database's files" >&2; return 1; }
}

# postgres_data <command>...: upgrade.sh in the image .env names.
postgres_data() { postgres_run /usr/local/bin/upgrade.sh "$@"; }

# postgres_env image|container <name>: the major version of PostgreSQL in it.
postgres_env() {
	docker "$1" inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$2" 2>/dev/null | sed -n 's/^PG_MAJOR=//p' || true
}

# postgres_image <images.env>: the PostgreSQL image it names.
postgres_image() { sed -n 's/^AIYORI_POSTGRES_IMAGE=//p' "$1" 2>/dev/null | tail -n 1; }

# postgres_leave <images.env> <own|others>...: before the host goes to the
# images named, back or by a restore, and PostgreSQL's major differs with
# them, or the one here is not known: stops everything on the database and
# removes the data the backup's takes the place of, with the image to come,
# as the one here may be gone. Without that image nothing changes.
postgres_leave() {
	local image kind major
	image=$(postgres_image "$1")
	shift
	[ "$image" != "$(postgres_image "$here/.env")" ] || return 1
	docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null || :
	major=$(postgres_env image "$image")
	[ -n "$major" ] ||
		{ echo "deploy.sh: the PostgreSQL image $image is not on this host and cannot be pulled; nothing changed" >&2; return 2; }
	[ "$major" != "$(postgres_env image "$(postgres_image "$here/.env")")" ] || return 1
	compose stop api work postgres || return 2
	for kind; do
		AIYORI_POSTGRES_IMAGE=$image postgres_data forget "$kind" || return 2
	done
}

# schedule: the host's schedule, installed or updated (schedule.sh). Only a
# host that ran a release comes here, and is marked as one whose backups
# are its own to schedule: a development stack and a cluster have no such
# mark, so BackupNotScheduled stays silent there.
schedule() {
	printf '%s\n' "# HELP aiyori_compose_host Always 1 on a Compose host that runs a release." "# TYPE aiyori_compose_host gauge" "aiyori_compose_host 1" | metrics_write host.prom ||
		echo "deploy.sh: $state/metrics cannot be written, so BackupNotScheduled cannot fire" >&2
	"$here/schedule.sh" install ||
		echo "deploy.sh: the daily backup is not scheduled; fix what schedule.sh named and run deploy/compose/deploy.sh schedule (deploy/OPERATIONS.md, Backup and restore)" >&2
}

# check_images <images.env>: the file is data from the network, never
# sourced. It passes only as exactly the three image lines, each an image
# by digest, and prints them; any other line refuses it.
check_images() {
	local line key seen=" " out=""
	while IFS= read -r line || [ -n "$line" ]; do
		if ! printf '%s\n' "$line" | grep -Eq '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=[a-z0-9./_:-]+@sha256:[0-9a-f]{64}$'; then
			echo "deploy.sh: $1: refused, a line is not an image by digest" >&2
			return 1
		fi
		key=${line%%=*}
		case "$seen" in *" $key "*) echo "deploy.sh: $1: refused, $key twice" >&2; return 1 ;; esac
		seen="$seen$key "
		out="$out$line
"
	done <"$1"
	for key in AIYORI_IMAGE AIYORI_WEB_IMAGE AIYORI_POSTGRES_IMAGE; do
		case "$seen" in *" $key "*) ;; *) echo "deploy.sh: $1: refused, no $key" >&2; return 1 ;; esac
	done
	printf '%s' "$out"
}

# valid_tag <tag>: exactly vX.Y.Z or a pre-release vX.Y.Z-beta.N or
# vX.Y.Z-rc.N (N from 1), so the tag never reads as an option or a path. A
# pre-release is verified, deployed and rolled back as a release
# (deploy/OPERATIONS.md, Pre-releases). Matched as one string, not line
# by line, so a value of several lines cannot pass on one good line.
valid_tag() {
	[[ ${1:-} =~ ^$release_pattern$ ]]
}

# github <path> prints GitHub's API answer for repos/$repository/<path>.
# The repository is public, so a host signs in nowhere; a read-only,
# fine-grained token in GH_TOKEN only lifts the rate limit, and goes to
# curl on stdin, never on its command line. Without a token nothing is
# piped: a curl that does not read the header can exit before printf
# writes it, and pipefail then fails the call on SIGPIPE.
github() {
	local get=(curl -fsS --proto =https --tlsv1.2 -H 'Accept: application/vnd.github+json')
	if [ -n "${GH_TOKEN:-}" ]; then
		printf 'Authorization: Bearer %s\n' "$GH_TOKEN" | "${get[@]}" -H @- "https://api.github.com/repos/$repository/$1"
	else
		"${get[@]}" "https://api.github.com/repos/$repository/$1"
	fi
}

# tag_commit <tag> prints the commit GitHub's API names for the tag,
# through an annotated tag object; anything but one commit's hash fails.
# Asked by its full ref, so a branch of the same name cannot stand in.
tag_commit() {
	local kind sha
	read -r kind sha < <(github "git/ref/tags/$1" | jq -r '.object.type + " " + .object.sha') || return 1
	if [ "$kind" = tag ]; then
		read -r kind sha < <(github "git/tags/$sha" | jq -r '.object.type + " " + .object.sha') || return 1
	fi
	[ "$kind" = commit ] && printf '%s\n' "$sha" | grep -Eq '^[0-9a-f]{40}$' || return 1
	printf '%s\n' "$sha"
}

# on_main <sha>: the commit is main's head or one of its ancestors, as
# GitHub compares them.
on_main() {
	local main status
	main=$(github git/ref/heads/main | jq -r .object.sha) || return 1
	status=$(github "compare/$1...$main" | jq -r .status) || return 1
	[ "$status" = ahead ] || [ "$status" = identical ]
}

# verify <tag> <dir>: a release is trusted as a commit on main, which
# only maintainers update, built by the release workflow from a v* tag
# (docs/adr/0028-release-trust.md).
# The host asks GitHub for the tag's commit and takes it only when it is
# on main. Then it downloads the release's images.env and deploy/
# bundle into dir and checks both, before reading either, against a
# keyless certificate of the release workflow pinned to this repository,
# a push of exactly this tag and exactly that commit: a workflow changed
# on another commit, or a tag moved after signing, does not pass. Then
# images.env into dir/images.checked, and the images' and SBOMs'
# signatures under the same pins. It needs curl, jq and cosign v3 or
# later (cosign_v3), no checkout and no GitHub account.
verify() {
	local tag=$1 dir=$2 identity bundle sha file image line
	valid_tag "$tag" || { echo "usage: deploy.sh verify vX.Y.Z <empty directory>" >&2; exit 2; }
	[ -n "$dir" ] && [ -d "$dir" ] && [ -z "$(ls -A "$dir")" ] || { echo "deploy.sh: verify needs an empty directory, not '$dir'" >&2; exit 2; }
	cosign_v3
	sha=$(tag_commit "$tag") || { echo "deploy.sh: no tag $tag in $repository" >&2; exit 1; }
	on_main "$sha" || { echo "deploy.sh: $tag ($sha) is not on main" >&2; exit 1; }
	identity="https://github.com/$repository/.github/workflows/release.yml@refs/tags/$tag"
	bundle=deploy-$tag.tar.gz
	readonly identity bundle sha
	local pinned=(--certificate-oidc-issuer "$issuer" --certificate-identity "$identity" \
			--certificate-github-workflow-trigger push --certificate-github-workflow-ref "refs/tags/$tag" \
			--certificate-github-workflow-repository "$repository" --certificate-github-workflow-sha "$sha")
	# A public release's assets download without an account; one missing
	# leaves no file, which the loop below refuses.
	for file in images.env images.env.sigstore.json "$bundle" "$bundle.sigstore.json"; do
		curl -fsSL --proto =https --proto-redir =https --tlsv1.2 -o "$dir/$file" \
			"https://github.com/$repository/releases/download/$tag/$file" || rm -f "$dir/$file"
	done
	for file in images.env "$bundle"; do
		[ -f "$dir/$file" ] && [ -f "$dir/$file.sigstore.json" ] ||
			{ echo "deploy.sh: $tag has no signed $file" >&2; exit 1; }
		cosign verify-blob --bundle "$dir/$file.sigstore.json" "${pinned[@]}" "$dir/$file" >/dev/null ||
			{ echo "deploy.sh: $file of $tag is not signed by the release workflow for $sha" >&2; exit 1; }
	done
	check_images "$dir/images.env" >"$dir/images.checked"
	while IFS= read -r line; do
		image=${line#*=}
		cosign verify "${pinned[@]}" "$image" >/dev/null
		cosign verify-attestation --type spdxjson "${pinned[@]}" "$image" >/dev/null
	done <"$dir/images.checked"
	echo "verified: $tag ($sha); images in $dir/images.checked, deploy/ in $dir/$bundle"
}

# cosign_v3: the release workflow signs with cosign v3, which keeps an
# image's signatures and attestations as OCI referrers in Sigstore's
# bundle format. cosign 2 looks only where it put them itself and
# answers "no signatures found", and a distribution's build (Debian's
# 2.5.0) names itself "devel", so only a release version v3 or later
# passes: the binary of the sigstore release (deploy/OPERATIONS.md,
# Deploy a release).
cosign_v3() {
	local version
	version=$(cosign version 2>&1 | sed -n 's/^[[:space:]]*GitVersion:[[:space:]]*//p') || true
	[[ $version =~ ^v([0-9]+)\.[0-9]+\.[0-9]+ ]] && [ "${BASH_REMATCH[1]}" -ge 3 ] ||
		{ echo "deploy.sh: verify needs cosign v3 or later, not '${version:-no cosign}': install cosign-linux-<arch> of a sigstore/cosign release, checked against its cosign_checksums.txt (deploy/OPERATIONS.md, Deploy a release)" >&2; exit 1; }
}

# unpack <archive>: a deploy/ tree over the host's. It takes only regular
# files and directories (no link can point a later write elsewhere), all
# under deploy/ by canonical names (no empty, . or .. step), and never a
# host's own .state or
# deploy/compose/.env*, which stay as they are. A file a later release
# removed stays too, unused. Each check reads its whole input, so a
# pipe's early exit cannot pass for a clean archive.
unpack() {
	local names types
	names=$(tar -tzf "$1") && types=$(tar -tvzf "$1" | cut -c1) || refuse_archive "$1" "not a tar.gz archive"
	[ -z "$(printf '%s\n' "$types" | grep -v '^[-d]$')" ] || refuse_archive "$1" "a member that is no regular file or directory"
	# Canonical names only: deploy//compose/.env or deploy/./compose/.env
	# would slip past the .state and .env rule below.
	[ -z "$(printf '%s\n' "$names" | grep -Ev '^deploy(/[^/]+)*/?$')" ] || refuse_archive "$1" "a member outside deploy/ or with an empty step"
	[ -z "$(printf '%s\n' "$names" | grep -E '(^|/)\.{1,2}(/|$)')" ] || refuse_archive "$1" "a member with a . or .. step"
	[ -z "$(printf '%s\n' "$names" | grep -E '^deploy/([^/]+/)*\.state(/|$)|^deploy/compose/\.env')" ] || refuse_archive "$1" "a member in a host's .state or .env"
	tar -xzf "$1" -C "$root" --no-same-owner
	tighten
}

# tighten: no group may write what a root schedule runs (schedule.sh).
# Bundles up to 0.4.3 hold 0664 and 0775 (git's tar.umask), which a root
# tar keeps, and files a later bundle no longer carries stay. Only an
# entry of this user and its own group loses the group's write bit: no
# one else could have written it. Any other loose entry (another owner,
# another group that may write, write for others) may have been changed
# and is only named; schedule.sh then refuses the tree until the
# operator checked and fixed it.
tighten() {
	local uid gid loose err
	uid=$(id -u) gid=$(id -g)
	# Best effort: a directory this user cannot read (one root left after a
	# sudo run on an operator's host) must not fail the release after its
	# unpack. What stays loose, schedule.sh refuses.
	if ! err=$(find -P "$root/deploy" -user "$uid" -group "$gid" ! -type l -perm -020 ! -perm -002 -exec chmod g-w {} + 2>&1); then
		printf 'deploy.sh: could not take the group'\''s write bit everywhere in %s; a root schedule refuses the tree until it is fixed:\n%s\n' "$root/deploy" "$err" >&2
	fi
	loose=$(find -P "$root/deploy" ! -type l \( \( ! -user "$uid" ! -user 0 \) -o -perm -002 -o \( -perm -020 ! -group "$gid" \) \) -print 2>/dev/null | head -n 5) || true
	[ -z "$loose" ] ||
		printf 'deploy.sh: another user may have changed these; check them against the release before a root schedule runs them:\n%s\n' "$loose" >&2
}

refuse_archive() {
	echo "deploy.sh: $1: refused, $2" >&2
	exit 1
}

# use_images <checked images.env>: its three lines replace those in .env,
# the rest of .env (PUBLIC_HOST and the like) stays.
use_images() {
	local env=$here/.env
	touch "$env"
	grep -vE '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=' "$env" >"$env.new" || true
	cat "$1" >>"$env.new"
	mv "$env.new" "$env"
}

# put <dir with a verified release> <tag>: its images into .env, its
# deploy/ over the host's, then start and smoke with the unpacked
# deploy.sh, so a release starts with its own compose() and start, never
# with the ones of the release before. The images go first: they tell an
# unfinished release (unfinished).
put() {
	use_images "$1/images.checked"
	unpack "$1/deploy-$2.tar.gz"
	"$here/deploy.sh" start
	"$here/deploy.sh" smoke
}

# install <tag>: the first release of a host, which has no secrets yet and
# so nothing to back up. The operator unpacked this release's bundle to
# get this script; install verifies the release as release does and puts
# the verified bundle over it. With FIRST_ADMIN_EMAIL in .env it invites
# that address as the first admin, once (aiyori invite -once), and prints
# the link to send to it.
install() {
	local tag=${1:-} admin
	valid_tag "$tag" || { echo "usage: deploy.sh install vX.Y.Z" >&2; exit 2; }
	[ ! -e "$state/secrets" ] || { echo "deploy.sh: $state/secrets exists: this host runs Aiyori already; upgrade with deploy.sh release" >&2; exit 1; }
	# Global, so the trap still sees it when the script exits.
	download=$(mktemp -d)
	trap 'rm -rf "$download"' EXIT
	verify "$tag" "$download"
	# The first certificate is issued only now (trusted).
	export SMOKE_TLS_WAIT=${SMOKE_TLS_WAIT:-300}
	put "$download" "$tag"
	"$here/deploy.sh" audit
	printf '%s\n' "$tag" >"$state/release"
	schedule
	admin=$(compose_setting FIRST_ADMIN_EMAIL)
	if [ -n "$admin" ]; then
		compose run --rm --no-deps -T api invite -once -role admin -email "$admin"
		echo "installed: $tag. Send the link above to $admin (deploy/OPERATIONS.md, The first admin)."
	else
		echo "installed: $tag. Invite the first admin (deploy/OPERATIONS.md, The first admin)."
	fi
}

# release <tag> upgrades the host without a person (ADR 0034): the plan of
# the release's upgrade.env, a stop when it asks for one, the backup, the
# release, the audit chain, and on a failure after the backup a rollback
# to it. undo names what a failure, or a signal that stops the script,
# leaves to do: nothing, restart_roles or back.
release() {
	local tag=${1:-} plan running=""
	valid_tag "$tag" || { echo "usage: deploy.sh release vX.Y.Z" >&2; exit 2; }
	# Global, so the trap still sees them when the script exits.
	undo="" resumed="" backup=$(unfinished)
	if [ -n "$backup" ]; then
		resumed=1
		echo "deploy.sh: a release was stopped before it finished; $tag goes on from it, with $backup as its way back" >&2
	else
		backup=${BACKUP_DIR:-$(backup_root_named)/$(date +%F)-before-$tag}
		[ -n "${BACKUP_DIR:-}" ] || [ ! -e "$backup" ] || backup=$backup-$(date +%H%M%S)
		[ ! -e "$backup" ] || { echo "deploy.sh: $backup exists; a backup goes into a new directory" >&2; exit 1; }
	fi
	download=$(mktemp -d)
	trap 'status=$?; rm -rf "$download"; [ "$status" -eq 0 ] || [ -z "$undo" ] || { unattended "$status"; "$undo"; }' EXIT
	# A shell that a signal ends runs its EXIT trap with the status of the
	# command before, often 0: it exits by itself instead.
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 141' PIPE
	trap 'exit 143' TERM

	verify "$tag" "$download"
	running=$(running_release)
	plan=$(bundle_plan "$download/deploy-$tag.tar.gz" "$running") || exit 1
	# Its way back restores the backup's database, which only the
	# identity the operator keeps off the host decrypts: asked for before
	# anything stops.
	if [ "$plan" = stop ] && [ "${BACKUP_UNENCRYPTED:-$(compose_setting BACKUP_UNENCRYPTED)}" != yes ] && [ ! -r "${BACKUP_IDENTITY:-}" ]; then
		echo "deploy.sh: $tag stops the release before, and a failure restores the backup's database: run again with BACKUP_IDENTITY naming the age identity file (deploy/OPERATIONS.md, Backup and restore)" >&2
		exit 1
	fi
	if [ "$plan" = stop ]; then
		echo "deploy.sh: $tag stops the api and the work role of ${running:-the running release} first (deploy/upgrade.env)"
		# Until the backup is complete nothing has changed but the stop: a
		# failure starts the roles again.
		undo=restart_roles
		compose stop api work
	fi
	[ -n "$resumed" ] || "$here/backup.sh" "$backup"
	# A stop's way back restores this backup: it must decrypt now, while a
	# failure still only starts the roles again.
	[ "$plan" != stop ] || restorable "$backup"
	[ "$plan" != stop ] || : >"$backup/stopped"
	if [ -z "$resumed" ]; then
		[ -z "$running" ] || printf '%s\n' "$running" >"$backup/release.previous"
		host_images >"$backup/images.env.previous"
		tar -czf "$backup/deploy.previous.tar.gz" -C "$root" --exclude .state --exclude .env --exclude .env.new deploy
	fi
	# From here on the host changes: a failure goes back to the backup.
	undo=back
	put "$download" "$tag"
	"$here/deploy.sh" audit
	printf '%s\n' "$tag" >"$state/release"
	undo=""
	schedule
	# The release's own script, as for start: a fix to the clean-up applies
	# from the release that ships it.
	"$here/deploy.sh" prune "$backup" ||
		echo "deploy.sh: $tag runs, but not everything old could be removed (above); the next release tries again" >&2
	echo "deployed: $tag; backup in $backup."
}

# bundle_plan <bundle> <running release or empty>: upgrade_plan by the
# verified bundle's upgrade.env; a release before it had none.
bundle_plan() {
	local settings
	settings=$(tar -xzOf "$1" deploy/upgrade.env 2>/dev/null || true)
	settings=$(printf '%s\n' "$settings" | upgrade_settings) || return 1
	# shellcheck disable=SC2086 # FROM and STOP, two words
	upgrade_plan "$2" $settings
}

# host_images: the lines of .env that name the images the host runs.
host_images() {
	[ ! -f "$here/.env" ] || grep -E '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=' "$here/.env" || true
}

# unfinished: the backup of a release that neither finished nor went back,
# since nothing was left to do it: the host lost power, or the deploy.sh
# of 0.5.0 or older was stopped. That is the newest backup before a
# release whose way back is the recorded release, while .env names other
# images than it. Its deploy/, images and database are the way back still;
# a new backup would keep the half-made upgrade as one. A release that
# finished recorded itself, and a rollback put the images back. The
# deploy.sh of 0.5.0 and older unpacks deploy/ before it writes the images:
# stopped in between, deploy/ is another release's than the recorded one,
# and no rollback has looked at the backup (images.checked).
unfinished() {
	local running dir bundle newest=""
	running=$(cat "$state/release" 2>/dev/null) && [ -n "$running" ] || return 0
	while IFS= read -r dir; do
		[ -f "$dir/images.env.previous" ] && [ -f "$dir/deploy.previous.tar.gz" ] &&
			[ "$(cat "$dir/release.previous" 2>/dev/null)" = "$running" ] || continue
		[ -n "$newest" ] && [ ! "$dir" -nt "$newest" ] || newest=$dir
	done < <([ -z "${BACKUP_DIR:-}" ] || printf '%s\n' "$BACKUP_DIR"; release_backups)
	[ -n "$newest" ] || return 0
	if [ "$(host_images)" = "$(cat "$newest/images.env.previous")" ]; then
		bundle=$(cat "$root/deploy/bundle-version" 2>/dev/null) && valid_tag "$bundle" && [ "$bundle" != "$running" ] &&
			[ ! -f "$newest/images.checked" ] || return 0
	fi
	printf '%s\n' "$newest"
}

# unattended <status>: what is left to do after a failure runs to its end:
# no further signal stops it or a command it starts, and its output goes
# to .state/release.log once nobody can read it (the terminal hung up or
# the pipe closed), since a write that fails would stop it too.
unattended() {
	trap '' HUP INT PIPE TERM
	case $1 in
	129 | 141) ;;
	*) if echo "deploy.sh: the release did not finish (status $1)" >&2; then return 0; fi ;;
	esac
	exec >>"$state/release.log" 2>&1
	echo "deploy.sh: $(date): the release was cut off (status $1)"
}

# running_release: the release the host runs, as the last release
# recorded it (.state/release); a host deployed before that record (0.2.0
# and older) runs the release its api's image names, by a :vX.Y.Z tag or
# the image's label org.opencontainers.image.version. Nothing else counts;
# an unknown release stops when the release names a STOP.
running_release() {
	local image version=""
	if [ -f "$state/release" ]; then
		grep -E "^$release_pattern\$" "$state/release" || true
		return
	fi
	image=$(compose_setting AIYORI_IMAGE)
	[ -n "$image" ] || return 0
	version=$(printf '%s\n' "$image" | sed -n 's/^[^@]*:\(v[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)\(@.*\)\{0,1\}$/\1/p')
	[ -n "$version" ] || version=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$image" 2>/dev/null || true)
	printf '%s\n' "$version" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' || true
}

# restart_roles: a release failed after its stop and before its backup was
# complete; nothing else changed, so the release before runs on. One that
# went on from an unfinished one has that backup already, and the host is
# half changed.
restart_roles() {
	if [ -n "$resumed" ]; then
		compose start api work || :
		echo "deploy.sh: the unfinished release could not go on (above): run release again, or deploy/compose/deploy.sh rollback $backup" >&2
	elif compose start api work; then
		echo "deploy.sh: release failed before its backup; the api and the work role run again, nothing changed" >&2
	else
		echo "deploy.sh: release failed before its backup and the api and the work role did not start again: deploy/compose/deploy.sh start" >&2
	fi
}

# back: a release failed after its backup. The rollback runs
# as a script of its own, with errexit: the release's deploy.sh once
# put unpacked it, which knows the mark "stopped"; before that the
# database is untouched and the running script suffices. A release that
# went on from an unfinished one restores no database by itself: people
# may have worked on the host since that backup.
back() {
	if [ -n "$resumed" ] && [ -f "$backup/stopped" ]; then
		echo "deploy.sh: release failed; the host stays as it is, as going back restores the database of $backup and loses everything since: run release again, or deploy/compose/deploy.sh rollback $backup" >&2
		return
	fi
	echo "deploy.sh: release failed; rolling back to $backup" >&2
	if "$here/deploy.sh" rollback "$backup"; then
		echo "deploy.sh: rolled back; the release before runs again" >&2
	else
		echo "deploy.sh: the rollback failed too (above): run deploy/compose/deploy.sh rollback $backup again, or restore it (deploy/OPERATIONS.md, Backup and restore)" >&2
	fi
}

# rollback <backup dir>: the deploy/ and the images that ran before the
# release which made the backup, then start. The database stays, as the
# previous release runs on the newer schema (migrations are expand-only),
# unless that release had stopped the one before ("stopped" in the
# backup): then the backup's database comes back too, since the release
# before can no longer use the schema or open the re-wrapped secrets,
# and with it the backup's secrets where the host's differ
# (restore_secrets, compose.sh) and its audit head (restored_head).
# Changed secrets take the whole stack down first, so every container
# starts on the files it mounts: start alone would leave Redis on its old
# ACL. It ends with the audit chain, which stops nothing: the release
# before runs. Stopped halfway, it runs again from its start.
rollback() {
	local backup=${1:-} unpacked=""
	[ -n "$backup" ] && [ -f "$backup/images.env.previous" ] && [ -f "$backup/deploy.previous.tar.gz" ] ||
		{ echo "usage: deploy.sh rollback <backup dir with images.env.previous and deploy.previous.tar.gz>" >&2; exit 2; }
	check_images "$backup/images.env.previous" >/dev/null
	if [ -f "$backup/stopped" ]; then
		postgres_back "$backup"
		restorable "$backup"
		mounted
		restore_secrets "$backup" "$state"
		compose stop api work
		# The head goes back with the database here, so this rollback
		# explains no chain that lacks it later (restored_before).
		: >"$backup/head.settled"
		restore_database "$backup"
		restored_head "$backup"
		remount
	else
		close_anonymous_polls "$backup"
	fi
	[ -n "$unpacked" ] || unpack "$backup/deploy.previous.tar.gz"
	# Only now: it says that deploy/ is this backup's again (unfinished),
	# which a refused or cut off rollback did not get to.
	check_images "$backup/images.env.previous" >"$backup/images.checked"
	use_images "$backup/images.checked"
	if [ -f "$backup/release.previous" ]; then cp "$backup/release.previous" "$state/release"; else rm -f "$state/release"; fi
	"$here/deploy.sh" start
	# With a public certificate (ACME, Traefik) this script waits for it
	# first: the release before may smoke-test without waiting and fail on
	# Traefik's default certificate while the stack it started runs.
	# Caddy's local CA needs no wait, and reading it would run Compose
	# from this script, not the release before's.
	case $(compose_setting PUBLIC_TLS) in '' | internal) ;; *) serving ;; esac
	"$here/deploy.sh" smoke
	audit_put_back || true
	[ -z "$unpacked" ] || postgres_base || true
	# Only the failed release's images go, and no backup: which way back
	# the release now running keeps, and whether the operator went back
	# further on purpose, is not this rollback's to decide. In this
	# script, as the deploy/ just unpacked is the release before's, whose
	# deploy.sh and schedule.sh may know no clean-up.
	prune_images "$backup" ||
		echo "deploy.sh: rolled back, but not everything old could be removed (above); the next release tries again" >&2
	# The deploy.sh of 0.5.0 and older, which may run again now, backs up
	# only into <date>-before-<tag> and refuses the day's second try while
	# that exists.
	if ! grep -q '^release_backup_pattern=' "$here/../upgrade.sh" 2>/dev/null && [[ ${backup##*/} =~ -before-$release_pattern$ ]]; then
		mv "$backup" "$backup-$(date +%H%M%S)"
		backup=$(printf '%s\n' "$backup"-[0-9]* | tail -n 1)
	fi
	echo "rolled back to the release before $backup"
}

# postgres_back <backup dir>: before a rollback to a release of another
# PostgreSQL major, that release's images and deploy/ are put back first and
# this major's data goes, which the older server cannot read: the rollback
# then restores the backup's database into the older one's. The backup is
# read to its end before, as from here on it is the only way. The images go
# first: a rollback cut off after them runs again with this script. It sets
# rollback's unpacked, as the server that starts next mounts these files.
postgres_back() {
	local left=0
	intact "$1"
	backup_read "$1" database.dump | cat >/dev/null ||
		{ echo "deploy.sh: the database of $1 does not decrypt (BACKUP_IDENTITY)" >&2; return 1; }
	postgres_alone
	postgres_leave "$1/images.env.previous" others || left=$?
	case $left in 0) ;; 1) return 0 ;; *) return 1 ;; esac
	check_images "$1/images.env.previous" >"$1/images.back"
	use_images "$1/images.back"
	unpack "$1/deploy.previous.tar.gz"
	unpacked=1
}

# audit_put_back: the audit chain of the release and the database just
# put back, by that release's own deploy.sh; whether it verified is
# recorded here, as that script may not know how.
audit_put_back() {
	local failed=0
	"$here/deploy.sh" audit || failed=1
	audit_recorded "$failed"
	[ "$failed" = 0 ] ||
		echo "deploy.sh: the release put back runs, but its audit chain does not verify (above): treat it as an incident (deploy/OPERATIONS.md, Audit log)" >&2
	return "$failed"
}

# restore <backup dir> [vX.Y.Z]: a backup of backup.sh onto this host, one
# command for a new host and a broken one (deploy/OPERATIONS.md, Backup
# and restore). A new host has this release's unpacked bundle and its .env;
# the release that then runs is the one named, verified as release does,
# else the one the host runs, else the one the backup was taken from,
# unless that is older than the unpacked bundle: then it must be named. A
# release older than the backup's cannot read it and is refused, as is one
# the backup's could not upgrade to. Then the backup's secrets, database
# (migrated by start) and attachments replace the host's, the audit chain
# is verified against the head that travelled with them (a backup of 0.5.1
# or later without one is refused), the release is
# recorded and the schedule installed with the backup's settings where
# .env has none. Everything the host held since that backup is lost.
# Stopped halfway, it runs again from its start.
restore() {
	local backup=${1:-} tag=${2:-} from to fresh="" chain=0 bundle kept
	[ -n "$backup" ] && [ -f "$backup/SHA256SUMS" ] && { [ -f "$backup/database.dump.age" ] || [ -f "$backup/database.dump" ]; } &&
		{ [ -z "$tag" ] || valid_tag "$tag"; } || { echo "usage: deploy.sh restore <backup dir of backup.sh> [vX.Y.Z]" >&2; exit 2; }
	backup=$(cd "$backup" && pwd)
	from=$(backup_release "$backup")
	[ -z "$from" ] || valid_tag "$from" || { echo "deploy.sh: $backup names no release but '$from'" >&2; exit 1; }
	if [ -z "$tag" ] && { [ -z "$(host_images)" ] || [ -z "$(running_release)" ]; }; then
		tag=$from
		# A backup names any release, also one long fixed: an older one than
		# this bundle's only the operator chooses.
		if [ -n "$tag" ]; then
			bundle=$(cat "$root/deploy/bundle-version" 2>/dev/null) || bundle=""
			valid_tag "$bundle" && ! older "$tag" "$bundle" ||
				{ echo "deploy.sh: $backup is of $tag, older than this bundle (${bundle:-of an unknown release}): name the release to run, deploy.sh restore $backup vX.Y.Z" >&2; exit 1; }
		fi
		[ -n "$tag" ] || [ -n "$(host_images)" ] || { echo "deploy.sh: this host runs no release and $backup names none: name the release to run, deploy.sh restore $backup vX.Y.Z" >&2; exit 1; }
	fi
	to=${tag:-$(running_release)}
	if [ -n "$from" ] && [ -n "$to" ] && older "$to" "$from"; then
		echo "deploy.sh: $to is older than $from, the release of $backup, and cannot read its database; restore it with $from or a later release" >&2
		exit 1
	fi
	# Global, so the trap still sees it when the script exits.
	download=$(mktemp -d)
	trap 'rm -rf "$download"' EXIT
	if [ -n "$tag" ]; then
		verify "$tag" "$download"
		bundle_plan "$download/deploy-$tag.tar.gz" "$from" >/dev/null || exit 1
	fi
	intact "$backup"
	kept=$(backup_head "$backup")
	case $kept in '' | 0:*)
		if [ "${DATABASE_RESTORED:-}" != yes ] && keeps_heads "$from"; then
			echo "deploy.sh: $backup is of $from, whose backups hold the head of the audit chain, and has none, or an empty chain's: it was changed, or taken before this host's chain had an entry. If you know why, run again with DATABASE_RESTORED=yes" >&2
			exit 1
		fi ;;
	esac
	attachments_check "$backup"
	[ -d "$state/secrets" ] && [ -n "$(host_images)" ] || fresh=1
	if [ -n "$fresh" ]; then
		# The first certificate is issued only now (trusted).
		export SMOKE_TLS_WAIT=${SMOKE_TLS_WAIT:-300}
	else
		restorable "$backup"
		compose stop api work
		mounted
	fi
	restore_secrets "$backup" "$state"
	restore_settings "$backup"
	if [ -n "$tag" ]; then
		# The backup, which was read above, takes the place of all of it.
		[ -n "$fresh" ] || postgres_leave "$download/images.checked" others own || [ $? -eq 1 ]
		use_images "$download/images.checked"
		unpack "$download/deploy-$tag.tar.gz"
	fi
	"$here/secrets.sh" "$state"
	remount
	# A new host's PostgreSQL starts only now, on the restored secrets.
	restorable "$backup"
	restore_database "$backup"
	restored_head "$backup"
	restore_attachments "$backup"
	"$here/deploy.sh" start
	"$here/deploy.sh" smoke
	to=${tag:-$(running_release)}
	[ -z "$to" ] || printf '%s\n' "$to" >"$state/release"
	schedule
	audit_put_back || chain=1
	echo "restored: $backup${to:+ with $to}. Record it as an incident, and remove the identity file from this host."
	return "$chain"
}

# mounted: the containers' secrets, before restore_secrets may replace
# them, as their checksum in .state until remount used it: a rollback or
# restore that was stopped in between and runs again finds the backup's
# secrets in place already, which the containers do not mount yet.
mounted() { [ -s "$state/secrets.mounted" ] || compose_mounts "$state"/secrets/* >"$state/secrets.mounted"; }

# remount: takes the stack down where the secrets are not those mounted
# noted, so the next start mounts them.
remount() {
	[ -s "$state/secrets.mounted" ] || return 0
	[ "$(cat "$state/secrets.mounted")" = "$(compose_mounts "$state"/secrets/*)" ] || compose down
	rm -f "$state/secrets.mounted"
}

# restore_settings <backup dir>: what the schedule needs on a host that
# lacks it. The settings that travelled with the backup (schedule.env) go
# into .env where it sets none, by their fixed names and only as plain
# words; anything else in the file is ignored. The key later backups are
# encrypted to is the one of the identity the operator supplied, never
# one the backup names: whoever can write a backup store could put their
# own there.
restore_settings() {
	local name value
	for name in $schedule_settings; do
		value=$(sed -n "s/^$name=//p" "$1/schedule.env" 2>/dev/null | head -n 1) || true
		[[ $value =~ ^[A-Za-z0-9_.@~/][A-Za-z0-9_.@~/:+-]*$ ]] || continue
		compose_adopt "$name" "$value" "the backup"
	done
	[ -r "${BACKUP_IDENTITY:-}" ] && [ ! -s "$state/backup-recipients.txt" ] && [ -z "$(compose_setting BACKUP_RECIPIENTS)" ] || return 0
	if age-keygen -y "$BACKUP_IDENTITY" >"$state/backup-recipients.txt"; then
		echo "deploy.sh: this host encrypts its backups to the key of BACKUP_IDENTITY; add any other to $state/backup-recipients.txt"
	else
		rm -f "$state/backup-recipients.txt"
		echo "deploy.sh: write the public key later backups are encrypted to into $state/backup-recipients.txt (deploy/OPERATIONS.md, Backup and restore)" >&2
	fi
}

# has_attachments <backup dir>: it holds the volume; the backup of a host
# with STORAGE=s3 does not.
has_attachments() { [ -f "$1/attachments.tar.gz.age" ] || [ -f "$1/attachments.tar.gz" ]; }

# attachments_check <backup dir>: the attachments decrypt and read to
# their end.
attachments_check() {
	! has_attachments "$1" || backup_read "$1" attachments.tar.gz | tar -tzf - >/dev/null ||
		{ echo "deploy.sh: the attachments of $1 do not decrypt or read (BACKUP_IDENTITY)" >&2; return 1; }
}

# restore_attachments <backup dir>: the backup's files in place of the
# volume's, owned by the user the roles run as. Root in the container,
# with only what that takes: a new volume is root's.
restore_attachments() {
	local image
	has_attachments "$1" || { echo "deploy.sh: $1 holds no attachments; a bucket restores from its own versioning"; return 0; }
	image=$(compose config | compose_image postgres)
	backup_read "$1" attachments.tar.gz |
		docker run --rm -i --network none --read-only --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER \
			--security-opt no-new-privileges --user 0:0 -v aiyori_attachments:/a "$image" \
			sh -c 'find /a -mindepth 1 -delete && tar -C /a -xzf - && chown -R 65532:65532 /a'
	echo "deploy.sh: restored the attachments of $1"
}

# close_anonymous_polls <backup dir>: a release before that knows no
# anonymous poll (docs/explanation/documents-and-polls.md) shows one as a form and would store each vote
# with its voter, so this release closes every open one first, with its
# own image, sealed and audited as at its time. The api and the work role
# stop first, so no poll is made or voted on after the closing read them;
# the release before starts them again. A release that knows them names
# this step in its own deploy.sh, and its polls stay open. A database the
# rollback restores holds none of this release's. It never stops the
# rollback, and gives up after 10 minutes, as the Job on Kubernetes does.
close_anonymous_polls() {
	local previous compose_timeout name
	previous=$(tar -xzOf "$1/deploy.previous.tar.gz" deploy/compose/deploy.sh 2>/dev/null || :)
	case $previous in *close-anonymous-polls*) return ;; esac
	compose stop api work || :
	# A container of its own name, which a timeout leaves running: it is
	# removed then, so it closes nothing after the release before started.
	compose_timeout=10m name=aiyori-close-anonymous-polls-$$
	compose run --name "$name" --rm --no-deps -T api close-anonymous-polls || {
		docker rm -f "$name" >/dev/null 2>&1 || :
		echo "deploy.sh: the open anonymous polls could not be closed (above); the release before shows them as forms that record each voter, so close them in it (deploy/OPERATIONS.md, Roll back)" >&2
	}
}

# postgres_base: with a WAL archive, a base backup of the PostgreSQL that
# took the place of another major's: the archived segments replay only onto
# one of their own database. prune takes it after a release, as the release
# before, whose script runs the release, calls this one's prune.
postgres_base() {
	[ -n "$(compose_setting WAL_ARCHIVE_TO)" ] || return 0
	"$here/schedule.sh" run base && return
	echo "deploy.sh: the base backup of the new PostgreSQL failed (above); until deploy/compose/schedule.sh run base passes, only the daily backup restores it" >&2
	return 1
}

# prune <backup dir>: once a release passed its smoke test, the host
# keeps one way back and no more: of the backups before a release only
# this one, which the release just took (schedule.sh prune), and of
# Aiyori's images only those prune_images keeps. It returns non-zero
# when something could not be removed; that never fails the release.
prune() {
	local failed=0 was now
	"$here/schedule.sh" prune "$1" || failed=1
	prune_images "$1" || failed=1
	# The data a PostgreSQL upgrade left is the way back to the release
	# before it, until the way back is on this major too.
	was=$(postgres_env image "$(postgres_image "$1/images.env.previous")")
	now=$(postgres_env image "$(postgres_image "$here/.env")")
	if [ -n "$was" ] && [ "$was" = "$now" ]; then
		postgres_data forget others || failed=1
	elif [ -n "$was" ]; then
		postgres_base || failed=1
	fi
	return "$failed"
}

# backup_root_named: BACKUP_ROOT as .env names it. Only read here;
# schedule.sh checks it before it removes anything in it.
backup_root_named() {
	compose_setting BACKUP_ROOT | grep . || echo /var/backups/aiyori
}

# release_backups: the backups before a release in BACKUP_ROOT, by the
# name release gives them, one a line.
release_backups() {
	local dir
	for dir in "$(backup_root_named)"/*-before-v*; do
		[[ ${dir##*/} =~ ^$release_backup_pattern$ ]] && [ -d "$dir" ] || continue
		printf '%s\n' "$dir"
	done
}

# prune_images <backup dir>: the images of Aiyori's repositories (those
# of the running images and of the backup's images.env.previous) that
# nothing needs. Kept are the running images; every image the
# images.env.previous of this backup or of any backup before a release
# left in BACKUP_ROOT names, as a rollback starts those without verifying
# or pulling them again (they were verified when deployed); and every
# image a container uses, stopped or not. Those files are read as data,
# leniently (an image by tag counts too): what they name is only kept.
# Images are removed by reference, never forced and never by a prune: an
# image that another repository's reference also names (other software
# on the host) only loses Aiyori's. The repositories are matched across
# the Docker daemon, so a daemon runs one Aiyori (deploy/OPERATIONS.md).
# It runs after ||, where errexit is off: every step that can fail
# returns by hand.
prune_images() {
	local running previous keep=" " repos=" " ref repo id file dir containers used list name tag digest failed=0
	running=$(check_images <(grep -E '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=' "$here/.env")) || return 1
	# Its repositories count only as release writes it, by digest.
	previous=$(check_images "$1/images.env.previous" 2>/dev/null) || previous=""
	for ref in $running; do
		ref=${ref#*=}
		id=$(docker image inspect --format '{{.Id}}' -- "$ref") && [ -n "$id" ] ||
			{ echo "deploy.sh: the running image $ref is not on this host; no image removed" >&2; return 1; }
		keep="$keep$id "
	done
	while IFS= read -r dir; do
		file=$dir/images.env.previous
		[ -f "$file" ] || continue
		[ -r "$file" ] || { echo "deploy.sh: cannot read $file; no image removed" >&2; return 1; }
		while IFS= read -r ref; do
			# Gone already: nothing on the host to keep.
			id=$(docker image inspect --format '{{.Id}}' -- "${ref#*=}" 2>/dev/null) && keep="$keep$id "
		done < <(grep -E '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=[A-Za-z0-9./_:@-]+$' "$file")
	done < <(printf '%s\n' "$1"; release_backups)
	containers=$(docker ps -aq --no-trunc) || return 1
	if [ -n "$containers" ]; then
		# shellcheck disable=SC2086 # container IDs, one word each
		used=$(docker container inspect --format '{{.Image}}' $containers) || return 1
		keep="$keep$(printf '%s ' $used)"
	fi
	for ref in $running $previous; do
		ref=${ref#*=}
		repo=${ref%%@*}
		case ${repo##*/} in *:*) repo=${repo%:*} ;; esac
		case $repos in *" $repo "*) ;; *) repos="$repos$repo " ;; esac
	done
	for repo in $repos; do
		list=$(docker image ls --no-trunc --format '{{.ID}} {{.Repository}} {{.Tag}} {{.Digest}}' -- "$repo") || return 1
		while read -r id name tag digest; do
			[ -n "$id" ] && [ "$name" = "$repo" ] || continue
			case $keep in *" $id "*) continue ;; esac
			for ref in "$repo:$tag" "$repo@$digest"; do
				case $ref in *'<none>') continue ;; esac
				# The tag's removal may have taken the image already.
				docker image inspect -- "$ref" >/dev/null 2>&1 || continue
				if docker image rm -- "$ref" >/dev/null; then echo "deploy.sh: removed the image $ref"; else failed=1; fi
			done
		done <<<"$list"
	done
	return "$failed"
}

# intact <backup dir>: the backup matches its checksums, and its secrets,
# where it holds them, decrypt (BACKUP_IDENTITY) and hold only regular
# files (backup_secrets_check, compose.sh).
intact() {
	(cd "$1" && sha256sum -c --quiet SHA256SUMS) || { echo "deploy.sh: $1 does not match its SHA256SUMS" >&2; return 1; }
	[ ! -f "$1/secrets.tar.gz.age" ] || backup_secrets_check "$1" >/dev/null
}

# restorable <backup dir>: the backup is intact, and its dump decrypts and
# starts as an archive pg_restore takes. Checked before anything is
# stopped or dropped, so a missing or wrong identity, or a crafted part,
# leaves the database as it is. From a pipe, pg_restore --list reads
# only the dump's table of contents; cat reads the rest, so age
# authenticates the whole file and is not killed by the closed pipe,
# which pipefail would take for a dump that does not decrypt.
restorable() {
	intact "$1"
	postgres_up ||
		{ echo "deploy.sh: PostgreSQL does not start (above). Only if its data is broken and this restores a backup: remove the data for good (docker volume rm aiyori_postgres) and run this again" >&2; return 1; }
	backup_read "$1" database.dump | { compose exec -T postgres pg_restore --list >/dev/null && cat >/dev/null; } ||
		{ echo "deploy.sh: the database of $1 does not decrypt or read (BACKUP_IDENTITY)" >&2; return 1; }
}

# restore_database <backup dir>: the backup's database in place of the
# current one, called only after restorable passed: a new database with
# init.sql's owner, grants and pgvector, then the dump in one transaction.
restore_database() {
	compose exec -T postgres psql -U postgres -d postgres -v ON_ERROR_STOP=1 -q \
		-c 'DROP DATABASE IF EXISTS aiyori WITH (FORCE)' -c 'CREATE DATABASE aiyori'
	compose exec -T postgres psql -U postgres -d aiyori -v ON_ERROR_STOP=1 -q -f /docker-entrypoint-initdb.d/init.sql >/dev/null
	backup_read "$1" database.dump | compose exec -T postgres pg_restore -U postgres -d aiyori --exit-on-error --single-transaction
	echo "deploy.sh: restored the database of $1"
}

# audit: audit-verify against the head the last run kept, then keep the
# head it prints (.state/audit-head). The first run takes no anchor. A
# failed chain keeps the old head and fails, which a release treats as a
# failed upgrade, and AuditVerifyFailing fires. Only a restore that did not
# put the head back explains a chain that lacks its entries, and only the
# host or its operator may say there was one (restored_before), never the
# database, whose superuser the head is there to catch. The chain is then
# verified from its start and, once it passed every check, its head kept,
# the old one beside it. A host that ran a release and keeps no head has
# lost it: only a person starts it over, never the schedule.
audit() {
	local anchor="" head="" why=""
	[ ! -s "$state/audit-head" ] || anchor=$(cat "$state/audit-head")
	[ -z "$anchor" ] || is_audit_head "$anchor" || {
		audit_recorded 1
		echo "deploy.sh: $state/audit-head holds no audit head, so the chain cannot be verified against it: treat it as an incident (deploy/OPERATIONS.md, Audit log)" >&2
		exit 1
	}
	if [ -z "$anchor" ] && [ -f "$state/release" ]; then
		[ -z "${AIYORI_SCHEDULED:-}" ] || {
			audit_recorded 1
			echo "deploy.sh: this host has run a release and keeps no audit head, so nothing shows whether entries were removed: find out who took $state/audit-head away, then start from the chain as it is with deploy/compose/deploy.sh audit (deploy/OPERATIONS.md, Audit log)" >&2
			exit 1
		}
		why="this host has run a release and keeps no head"
	fi
	if ! head=$(chain_head "$anchor"); then
		head=""
		if [ -n "$anchor" ]; then
			if why=$(restored_before); then
				head=$(chain_head "") || head=""
			# audit-verify fails alike when it cannot run: only a chain it
			# reads without the head lacks that head, and from now on only
			# the operator's word explains it (restored_before).
			elif chain_head "" >/dev/null 2>&1; then
				printf '%s\n' "$anchor" >"$state/audit-head.refused"
			fi
		fi
	fi
	# An empty chain's head anchors nothing.
	case $head in 0:*) ! audit_entries || { echo "deploy.sh: audit-verify saw no entry, but the database has some or does not answer" >&2; head=""; } ;; esac
	if [ -z "$head" ]; then

		audit_recorded 1
		echo "deploy.sh: the audit chain does not verify${anchor:+ against $state/audit-head} (deploy/OPERATIONS.md, Audit log).${anchor:+ If you restored the database by hand, and only then, say so: run the release again, or deploy/compose/deploy.sh audit, with DATABASE_RESTORED=yes before it}" >&2
		exit 1
	fi
	[ -z "$why" ] || { anchor_waived "$why"; set_head_aside; }
	keep_head "$head"
	audit_recorded 0
	echo "audit chain verified; head kept in $state/audit-head"
}

# chain_head <anchor or empty>: the chain's head once it verified; nothing
# when it did not.
chain_head() {
	local printed
	printed=$(compose run --rm --no-deps -T api audit-verify ${1:+-anchor "$1"} | tail -n 1) || return 1
	is_audit_head "$printed" || { echo "deploy.sh: audit-verify printed no head" >&2; return 1; }
	printf '%s\n' "$printed"
}

# backup_head <backup dir>: the head that travels with a backup, empty for
# one of 0.5.0 or older. A backup may come back from another host: what is
# no head is refused.
backup_head() {
	local kept
	[ -s "$1/audit-head" ] || return 0
	kept=$(cat "$1/audit-head")
	is_audit_head "$kept" || { echo "deploy.sh: $1/audit-head holds no audit head" >&2; return 1; }
	printf '%s\n' "$kept"
}

# keep_head <head>: written whole or not at all; an empty file would drop
# the anchor.
keep_head() {
	printf '%s\n' "$1" >"$state/audit-head.new"
	mv -f "$state/audit-head.new" "$state/audit-head"
}

# set_head_aside: the head of a database that is gone, kept for the record
# of the restore. It stays the host's until another is kept or it is
# removed.
set_head_aside() {
	[ ! -s "$state/audit-head" ] || ln -f "$state/audit-head" "$state/audit-head.replaced-$(date +%Y%m%dT%H%M%S)"
}

# backup_release <backup dir>: the release it was taken from, empty when it
# names none. release.previous: a backup before a release, taken before
# 0.5.1.
backup_release() { cat "$1/release" "$1/release.previous" 2>/dev/null | head -n 1 || true; }

# keeps_heads <release>: its backups hold the audit head.
keeps_heads() { valid_tag "$1" && ! older "$1" v0.5.1; }

# restored_head <backup dir>: a restored database comes with the head that
# was kept when it was backed up, so entries removed from its end still
# show. A backup of 0.5.0 or older has none: the host's head holds if it is
# older than the backup, else the audit right after the restore starts
# from the restored chain. A later backup without one, or with something
# else in its place, was changed: restore refused it before; a rollback
# must go on, and its audit holds the chain to the host's own head.
restored_head() {
	local kept
	kept=$(backup_head "$1") || return 0
	if [ -n "$kept" ]; then
		set_head_aside
		keep_head "$kept"
		case $kept in 0:*) anchor_waived "$1 holds the head of an empty chain" ;; esac
	elif [ "${DATABASE_RESTORED:-}" != yes ] && keeps_heads "$(backup_release "$1")"; then
		echo "deploy.sh: $1 lacks its audit head, so the chain is held to the head this host keeps" >&2
	elif [ ! -s "$state/audit-head" ] || [ "$state/audit-head" -nt "$1/SHA256SUMS" ]; then
		set_head_aside
		rm -f "$state/audit-head"
		anchor_waived "$1 holds no audit head"
	fi
}

# restored_before prints why the kept head may name entries the database
# lacks without anyone having removed them, and fails when nothing says so.
# The operator's word is one reason. The other is a rollback by hand with
# the deploy.sh of 0.5.0 or older, which restored the database and left the
# head of the one it dropped, and which nobody should have to explain in
# the upgrade that follows. The backup it restored shows it: taken for a
# stop from the release that runs again (stopped, release.previous), before
# the kept head, and rolled back to since (images.checked, then the record
# of the release). A release that failed and went back by itself kept no
# head after its backup, so there the kept one still holds. This script's
# own rollback settles the head itself (head.settled), and a backup that
# holds a head is none those releases took. It counts once,
# as the new head is younger than that rollback, and never for a head the
# chain has failed against. Backups outside BACKUP_ROOT are not looked for.
restored_before() {
	local running dir head=$state/audit-head
	if [ "${DATABASE_RESTORED:-}" = yes ]; then
		echo "the operator says that the database was restored (DATABASE_RESTORED)"
		return
	fi
	[ "$(cat "$head.refused" 2>/dev/null)" != "$(cat "$head")" ] &&
		running=$(running_release) && [ -n "$running" ] && older "$running" v0.5.0 || return 1
	while IFS= read -r dir; do
		[ -f "$dir/stopped" ] && [ ! -e "$dir/head.settled" ] && [ ! -e "$dir/audit-head" ] &&
			[ "$(cat "$dir/release.previous" 2>/dev/null)" = "$running" ] && [ -f "$dir/SHA256SUMS" ] && [ "$head" -nt "$dir/SHA256SUMS" ] &&
			[ "$dir/images.checked" -nt "$head" ] && [ ! "$dir/images.checked" -nt "$state/release" ] || continue
		echo "the rollback to $running restored the database of $dir and left the newer head"
		return
	done < <(release_backups)
	return 1
}

# anchor_waived <why>: the chain is verified from its start, so entries
# removed from its end before now do not show: said, and recorded for the
# alert AuditAnchorWaived.
anchor_waived() {
	echo "deploy.sh: WARNING: THE AUDIT CHAIN IS VERIFIED WITHOUT AN ANCHOR: $1. Entries removed from its end before now do not show; compare with a head kept off the host (deploy/OPERATIONS.md, Audit log)" >&2
	printf '%s\n' "# HELP aiyori_audit_anchor_waived_timestamp_seconds When the audit chain was last verified without the head kept before." \
		"# TYPE aiyori_audit_anchor_waived_timestamp_seconds gauge" "aiyori_audit_anchor_waived_timestamp_seconds $(date +%s)" | metrics_write audit-anchor.prom ||
		echo "deploy.sh: this could not be recorded in $state/metrics" >&2
}

# audit_entries: the database has audit entries, or does not say.
audit_entries() {
	local has
	has=$(compose exec -T postgres psql -U postgres -d aiyori -Atqc 'SELECT EXISTS (SELECT 1 FROM audit.audit_log_events)') || return 0
	[ "$has" != f ]
}

# audit_recorded <0 or 1>: whether the last check failed, and when one
# last passed, for AuditVerifyFailing and AuditVerifyTooOld.
audit_recorded() {
	local last=""
	[ ! -f "$state/metrics/audit.prom" ] || last=$(sed -n 's/^aiyori_audit_verify_last_success_timestamp_seconds //p' "$state/metrics/audit.prom")
	[ "$1" != 0 ] || last=$(date +%s)
	{
		printf '%s\n' "# HELP aiyori_audit_verify_failed Whether the last deploy.sh audit failed (1) or the chain verified (0)." \
			"# TYPE aiyori_audit_verify_failed gauge" "aiyori_audit_verify_failed $1"
		[ -z "$last" ] || printf '%s\n' "# HELP aiyori_audit_verify_last_success_timestamp_seconds When deploy.sh audit last verified the audit chain." \
			"# TYPE aiyori_audit_verify_last_success_timestamp_seconds gauge" "aiyori_audit_verify_last_success_timestamp_seconds $last"
	} | metrics_write audit.prom ||
		echo "deploy.sh: the result of the audit check could not be recorded in $state/metrics" >&2
}

# serving: the address smoke checks (smoke_url) and the curl command that
# trusts its certificate (smoke_get), once the address presents a trusted
# certificate (trusted). The address is PUBLIC_URL's
# (https://PUBLIC_HOST:PUBLIC_PORT from .env, by default
# https://localhost:8443) unless SMOKE_URL names another. The
# certificate is checked against SMOKE_CA_FILE when given, else against
# Caddy's local CA while .env's PUBLIC_TLS is empty or internal, else
# against the system's CAs (ACME, Traefik).
serving() {
	local tls
	smoke_url=${SMOKE_URL:-https://$(compose_setting PUBLIC_HOST | grep . || echo localhost):$(compose_setting PUBLIC_PORT | grep . || echo 8443)}
	tls=$(compose_setting PUBLIC_TLS)
	# Global for the trap.
	smoke_ca=$(mktemp)
	trap 'rm -f "$smoke_ca"' EXIT
	if [ -n "${SMOKE_CA_FILE:-}" ]; then
		cat -- "$SMOKE_CA_FILE" >"$smoke_ca"
	elif [ -z "$tls" ] || [ "$tls" = internal ]; then
		compose exec -T web cat /data/caddy/pki/authorities/local/root.crt >"$smoke_ca"
	fi
	# An empty file leaves curl with the system's CAs.
	smoke_get=(curl --fail --silent --show-error)
	[ ! -s "$smoke_ca" ] || smoke_get+=(--cacert "$smoke_ca")
	trusted "$smoke_url" "${smoke_get[@]}"
}

# smoke: the API's health, the app's page with its Content-Security-Policy
# (Trusted Types required), /docs/ with its own and THIRD_PARTY_LICENSES,
# through Caddy as a browser reaches them (serving), then every
# Prometheus target up (targets_up).
smoke() {
	serving
	local url=$smoke_url get=("${smoke_get[@]}")
	"${get[@]}" "$url/api/v1/health"
	echo
	"${get[@]}" --output /dev/null --dump-header - "$url/" |
		grep -i "^content-security-policy: .*require-trusted-types-for 'script'" >/dev/null ||
		{ echo "deploy.sh: the app is not served with its Content-Security-Policy (deploy/web/Caddyfile)" >&2; exit 1; }
	"${get[@]}" --output /dev/null --dump-header - "$url/docs/" |
		grep -i "^content-security-policy: .*script-src 'self' 'sha256-" >/dev/null ||
		{ echo "deploy.sh: /docs/ is not served with the documentation's Content-Security-Policy" >&2; exit 1; }
	"${get[@]}" --output /dev/null "$url/docs/THIRD_PARTY_LICENSES" ||
		{ echo "deploy.sh: /docs/THIRD_PARTY_LICENSES is missing" >&2; exit 1; }
	echo "app and docs: served with their own Content-Security-Policy; docs with THIRD_PARTY_LICENSES"
	targets_up
}

# trusted <url> <curl command...>: waits until url presents a
# certificate the command trusts. Right after web starts, a host behind
# Traefik answers for a few seconds with Traefik's own default
# certificate: Traefik routes HostSNI(PUBLIC_HOST) to web only once its
# Docker provider has seen web healthy, which is after `up --wait`
# returns. web's healthcheck cannot cover that, and must not wait for
# the ACME certificate either: Traefik passes the TLS-ALPN-01 challenge
# that gets it only to a healthy web. On a new host Caddy has no
# certificate at all until Let's Encrypt issued the first one, and the
# handshake fails. So a failed handshake or certificate check (curl's
# exit codes 35 and 60) is retried every 2 seconds for up to
# SMOKE_TLS_WAIT seconds (default 60; install's 300, which covers a
# first issuance and a retry of it); any other failure fails at once,
# and a certificate still missing or untrusted then fails too. The wait
# ends by the clock as well as by its count of pauses, and each call
# gives up after 10 seconds (a timeout fails at once), so a stalled
# connection cannot stretch it.
trusted() {
	local url=$1 wait=${SMOKE_TLS_WAIT:-60} waited=0 deadline rc err tls
	shift
	deadline=$(($(date +%s) + wait))
	while :; do
		rc=0
		err=$("$@" --connect-timeout 5 --max-time 10 --output /dev/null "$url/api/v1/health" 2>&1) || rc=$?
		[ "$rc" -ne 0 ] || return 0
		case $rc in 35 | 60) tls=1 ;; *) tls= ;; esac
		if [ -z "$tls" ] || [ "$waited" -ge "$wait" ] || [ "$(date +%s)" -ge "$deadline" ]; then
			printf '%s\n' "$err" >&2
			[ -z "$tls" ] || echo "deploy.sh: $url presents no trusted certificate after ${wait}s" >&2
			exit 1
		fi
		[ "$waited" -gt 0 ] || echo "deploy.sh: waiting up to ${wait}s for a trusted certificate at $url" >&2
		sleep 2
		waited=$((waited + 2))
	done
}

# targets_up: every target Prometheus scrapes is up, once each has been
# scraped after this check began: a container that restarts in a loop
# passes `up --wait` but not its scrape. A cluster's job audit-verify is
# left out: its pod listens on nothing, so it is a target that is down for
# as long as a check runs (AuditVerifyFailing watches it). Prometheus is queried with
# promtool in its container, as operators do (deploy/OPERATIONS.md,
# Monitoring); SMOKE_PROMTOOL names another promtool command (k8s-smoke's
# in the prometheus pod). It waits up to SMOKE_SCRAPE_WAIT seconds
# (default 120, four scrape intervals). An Alertmanager that is down
# (alertmanager.sh refused a setting) is named always and fails a smoke
# test run by hand, but not a release or rollback, which holds the lock:
# the app runs, and the setting is the host's, not the release's.
targets_up() {
	local since waited=0 down own up='up{job!="audit-verify"}'
	since=$(date +%s)
	until [[ $(prom "count($up) == count(timestamp($up) > $since)" 2>/dev/null) == *'=>'* ]]; do
		[ "$waited" -lt "${SMOKE_SCRAPE_WAIT:-120}" ] ||
			{ echo "deploy.sh: Prometheus has not scraped every target within ${SMOKE_SCRAPE_WAIT:-120}s" >&2; exit 1; }
		sleep 5
		waited=$((waited + 5))
	done
	down=$(prom "$up == 0")
	own=$(printf '%s\n' "$down" | grep -v 'job="alertmanager"') || true
	if [ -n "$own" ]; then
		printf 'deploy.sh: Prometheus targets down (deploy/OPERATIONS.md, Monitoring):\n%s\n' "$down" >&2
		exit 1
	fi
	if [ -n "$down" ]; then
		echo "deploy.sh: Alertmanager is down, so NO ALERT IS SENT; its log names the setting it refuses: deploy/compose/compose logs --since 5m alertmanager (deploy/OPERATIONS.md, Monitoring)" >&2
		[ -n "${AIYORI_LOCKED:-}" ] || exit 1
		return 0
	fi
	echo "monitoring: every Prometheus target is up"
}

# prom <query> prints Prometheus's answer as promtool does: one line a
# series, "<labels> => <value> @[<time>]", nothing for an empty result.
prom() {
	local promtool=(compose exec -T prometheus promtool)
	[ -z "${SMOKE_PROMTOOL:-}" ] || read -ra promtool <<<"$SMOKE_PROMTOOL"
	"${promtool[@]}" query instant http://127.0.0.1:9090 "$1"
}

# waits <refuse|default>: the smoke test's waits are whole seconds up to
# a day, without a leading zero (bash reads 08 as octal), so a typo
# cannot pass for an endless wait or none. install, release and smoke
# refuse another value before they change anything. A rollback is the
# way back from a release that failed, perhaps on that very value (a
# release before 0.4.2 took any): it warns and uses the defaults, for
# itself and the scripts it runs (start, smoke), instead of leaving the
# host between two releases.
waits() {
	local name
	for name in SMOKE_TLS_WAIT SMOKE_SCRAPE_WAIT; do
		[[ ${!name:-0} =~ ^(0|[1-9][0-9]{0,4})$ ]] && [ "${!name:-0}" -le 86400 ] && continue
		[ "$1" = default ] ||
			{ echo "deploy.sh: $name must be whole seconds from 0 to 86400, not '${!name}'" >&2; exit 2; }
		echo "deploy.sh: $name is not whole seconds from 0 to 86400 ('${!name}'); the rollback uses its default" >&2
		unset "$name"
	done
}

# main is read whole before it runs: release and rollback replace this
# file while it runs, and bash reads a script as it goes.
main() {
	case "${1:-}" in
	install | release | restore | smoke) waits refuse ;;
	rollback) waits default ;;
	esac

	case "${1:-}" in
	install | release | rollback | restore | start | audit | prune) host_lock deploy.sh ;;
	esac
	case "${1:-}" in
	install) install "${2:-}" ;;
	start) start ;;
	release) release "${2:-}" ;;
	verify) verify "${2:-}" "${3:-}" ;;
	rollback) rollback "${2:-}" ;;
	restore) restore "${2:-}" "${3:-}" ;;
	smoke) smoke ;;
	prune) prune "${2:?usage: deploy.sh prune <backup dir>}" ;;
	audit) audit ;;
	schedule) "$here/schedule.sh" install ;;
	check-images) check_images "${2:?usage: deploy.sh check-images <images.env>}" ;;
	*) echo "usage: deploy.sh install vX.Y.Z | start | release vX.Y.Z | verify vX.Y.Z <empty directory> | rollback <backup dir> | restore <backup dir> [vX.Y.Z] | prune <backup dir> | smoke | audit | schedule | check-images <images.env>" >&2; exit 2 ;;
	esac
}
main "$@"; exit
