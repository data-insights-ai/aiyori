#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# The maintainer's side of a release (.claude/skills/release), in two
# steps with the editing of the notes between them:
#
#   dev/release.sh notes vX.Y.Z   # gate on merged main, then CHANGELOG.md's section
#   dev/release.sh tag vX.Y.Z     # docs, release commit, tag, push, wait for the workflow
#   dev/release.sh push vX.Y.Z    # the push of tag alone, again after it failed
#
# Each takes a pre-release too, on main only: a beta vX.Y.Z-beta.N while
# the version's features land, a release candidate vX.Y.Z-rc.N once it is
# complete (N from 1). The same gate and checks as its release vX.Y.Z (the
# API against the last release, never a pre-release), but notes writes its
# notes into build/release/notes-vX.Y.Z-beta.N.md (or -rc.N) instead of
# CHANGELOG.md, and tag puts them into the annotated tag on the gated head
# of main, with no release commit, and pushes the tag alone. A pre-release
# comes before its release and after the pre-releases of it tagged
# before, so a version takes no beta after its first candidate.
#
# Both refuse a version that may not ship the API changes since the last
# tag: a break of a client of it (oasdiff ERR, or a commit marked
# breaking) needs a new minor in 0.x, a new major from 1.0
# (`make api-breaking`, ADR 0033), and a deploy/upgrade.env that does not
# fit the version: a new minor's FROM is not the latest release of the
# minor before, a schema contraction that STOP does not name, or a change
# of the cluster's part (deploy/kubernetes/sandbox/cluster) that CLUSTER
# of deploy/kubernetes/upgrade.env does not name.
# Both refuse while dev/unfinished.txt names a feature merged before it
# is complete.
# Both run on main, or for a hotfix on hotfix/vX.Y.Z, a branch from the
# latest release's tag whose version is its next patch.
# notes refuses anything but a clean branch equal to its origin, then runs
# the gate: `make check-generated lint test` (generated code committed),
# every fuzz target a few minutes in all (`make fuzz`), and the heavy
# suites `make test-integration` and `make test-e2e` side by side, each
# into its log under build/release/, integration on this commit's
# aiyori-postgres image (make postgres-image); then the migrations once
# against the load-test seed (seed_migrations). A rerun on the same commit reuses
# the passes of unit, fuzz, integration and e2e (passes; FRESH=1 runs
# them again). Once every step has passed it reports the Go coverage of
# the unit and integration tests and records the gated commit in
# build/release/gated-vX.Y.Z. Then
# `make changelog` writes the section to edit, with its API changes.
# tag refuses a HEAD other than the gated one, a tag that exists or a
# CHANGELOG.md without the version's section; builds the docs (the site
# shows the changelog), commits `chore(release): vX.Y.Z` signed off,
# makes the annotated tag (signed when git's tag.gpgSign says so; hosts
# trust the release workflow's signatures, not the tag's), pushes
# main and the tag atomically (push: from a hotfix branch with a merge
# into main that keeps main's tree), and follows the release workflow
# until it ends.
# make exports SHELLOPTS (Makefile); keep this script's nounset away
# from the tools it starts, whose shell wrappers do not expect it.
export -n SHELLOPTS
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

# The tag's form (release_pattern) and the order of releases (older).
# shellcheck source=../deploy/upgrade.sh
. "$(dirname "${BASH_SOURCE[0]}")/../deploy/upgrade.sh"
step=${1:-} version=${2:-}
[[ $version =~ ^$release_pattern$ ]] || { echo "usage: dev/release.sh notes|tag|push vX.Y.Z[-beta.N|-rc.N]" >&2; exit 2; }

# final is the release a pre-release (vX.Y.Z-beta.N, vX.Y.Z-rc.N) comes
# before, or the version itself. A pre-release is gated, checked and
# signed as its release and deployed like one, but writes no section of
# CHANGELOG.md: its notes go into its annotated tag, which the release
# workflow publishes as a GitHub pre-release. It is tagged on main's head
# as it is, without a release commit.
final=${version%%-*} prerelease=""
[ "$final" = "$version" ] || prerelease=1

# branch is main for a release, or hotfix/vX.Y.Z for a hotfix: a branch
# from the latest release's tag whose version is that release's next
# patch (.claude/skills/release, Hotfix). A hotfix is a release, never a
# pre-release.
branch=main
[ "$(git rev-parse --abbrev-ref HEAD)" != "hotfix/$version" ] || branch=hotfix/$version
[ -z "$prerelease" ] || [ "$branch" = main ] || { echo "release: a hotfix is a release vX.Y.Z, not a pre-release" >&2; exit 1; }

# releases lists the release tags, newest first; a pre-release is none.
releases() {
	git tag -l 'v*.*.*' --sort=-v:refname "$@" | grep -Ex 'v[0-9]+\.[0-9]+\.[0-9]+' || true
}

# unfinished: dev/unfinished.txt names no feature merged before it is
# complete, so no release ships one in a half state.
unfinished() {
	local left
	[ -f dev/unfinished.txt ] || return 0
	left=$(grep -v -e "^#" -e "^[[:space:]]*$" dev/unfinished.txt || true)
	[ -z "$left" ] || { echo "release: dev/unfinished.txt names features that are not complete:" >&2; sed "s/^/  /" <<<"$left" >&2; exit 1; }
}

# on_branch [tagged]: HEAD is the branch, equal to its origin, and the
# version is free. With tagged (push), HEAD is the release commit on top
# of its origin instead, and the version tags it.
on_branch() {
	git fetch --quiet origin "$branch" main --tags
	unfinished
	[ "$(git rev-parse --abbrev-ref HEAD)" = "$branch" ] || { echo "release: not on main (or on hotfix/$version for a hotfix)" >&2; exit 1; }
	if [ -z "${1:-}" ]; then
		[ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$branch")" ] || { echo "release: $branch differs from origin/$branch" >&2; exit 1; }
		! git rev-parse -q --verify "refs/tags/$version" >/dev/null || { echo "release: $version exists" >&2; exit 1; }
	elif [ -n "$prerelease" ]; then
		[ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$branch")" ] || { echo "release: a pre-release tags origin/$branch as it is" >&2; exit 1; }
		[ "$(git rev-parse -q --verify "refs/tags/$version^{commit}")" = "$(git rev-parse HEAD)" ] || { echo "release: $version does not tag HEAD" >&2; exit 1; }
	else
		! git merge-base --is-ancestor HEAD origin/main || { echo "release: $version is on main already" >&2; exit 1; }
		# A hotfix branch holds the release commit already when CI on it failed
		# in an earlier push.
		[ "$(git rev-parse HEAD^)" = "$(git rev-parse "origin/$branch")" ] ||
			{ [ "$branch" != main ] && [ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$branch")" ]; } || { echo "release: HEAD is not one release commit on origin/$branch" >&2; exit 1; }
		[ "$(git rev-parse -q --verify "refs/tags/$version^{commit}")" = "$(git rev-parse HEAD)" ] || { echo "release: $version does not tag HEAD" >&2; exit 1; }
	fi
	[ -z "$prerelease" ] || prerelease_order
	if [ "$branch" != main ]; then
		local latest patch
		latest=$(releases | grep -vxF "$version" | head -n 1)
		patch=${latest##*.}
		[ "$version" = "${latest%.*}.$((patch + 1))" ] || { echo "release: a hotfix is the next patch of the latest release $latest, not $version" >&2; exit 1; }
		git merge-base --is-ancestor "$latest" HEAD || { echo "release: hotfix/$version does not start from $latest" >&2; exit 1; }
		# Only fixes that are on main already, each taken over by itself, so
		# the merge into main (push) brings nothing that main lacks.
		[ -z "$(git rev-list --merges "$latest..HEAD")" ] || { echo "release: hotfix/$version holds a merge; cherry-pick each fix from main" >&2; exit 1; }
		local top=HEAD commit from
		[ -z "${1:-}" ] || top=HEAD^
		for commit in $(git rev-list "$latest..$top"); do
			from=$(git log -1 --format=%B "$commit" | sed -n "s/^(cherry picked from commit \([0-9a-f]\{40\}\))\$/\1/p" | tail -n 1)
			[ -n "$from" ] && git merge-base --is-ancestor "$from" origin/main ||
				{ echo "release: $commit is not a cherry-pick -x of a commit on main" >&2; exit 1; }
			# The same change as on main, not only its name: a commit that
			# claims a fix but changes something else (and a later one that
			# reverts it) is refused. A pick that needed resolving goes onto
			# main first in a form that applies cleanly.
			[ "$(git diff-tree -p --binary "$commit" | git patch-id --stable | cut -d " " -f 1)" = "$(git diff-tree -p --binary "$from" | git patch-id --stable | cut -d " " -f 1)" ] ||
				{ echo "release: $commit changes something else than $from on main" >&2; exit 1; }
		done
	fi
	make --no-print-directory api-breaking VERSION="$version"
	upgrade_checks
}

# prerelease_order: a pre-release comes before its release, which is not
# tagged yet, and after every pre-release of it tagged before: hosts order
# them by semver (deploy/upgrade.sh older), betas before candidates, so
# a beta after the first candidate is refused. A candidate promises that
# the version is complete; a beta says it is not yet.
prerelease_order() {
	local tag
	! git rev-parse -q --verify "refs/tags/$final" >/dev/null || { echo "release: $final is released; a pre-release comes before its release" >&2; exit 1; }
	for tag in $(git tag -l "$final-*" | grep -vxF "$version" || true); do
		[[ $tag =~ ^$release_pattern$ ]] || continue
		older "$version" "$tag" || continue
		case $version,$tag in
		*-beta.*,*-rc.*) echo "release: $tag exists; $final takes no beta after its first candidate" >&2 ;;
		*) echo "release: $tag exists; the next pre-release of $final is newer" >&2 ;;
		esac
		exit 1
	done
}

# upgrade_checks: deploy/upgrade.env says what the hosts need of this
# release (ADR 0034). FROM is no newer than the last release, and a new
# minor or major (X.Y.0) names the last release, the latest of the minor
# before (ADR 0033). STOP is no newer than this version, and names it
# when a migration since the last release contracts the schema
# (-- contract:), which the release before cannot run on. Which one does
# is the expand-only check's to say (internal/app/migrations): an index
# a file drops only to rebuild it declares nothing. CLUSTER is no
# newer than this version, and names it when the cluster's part changed
# since the last release, which the instances' deploy.sh then waits for.
# A pre-release is checked as its release (final) against the last
# release, never against a pre-release: upgrade.env names releases only, which a
# host parses with the deploy.sh of the release it runs.
upgrade_checks() {
	local settings from stop last contracts cluster=-
	settings=$(upgrade_settings <deploy/upgrade.env) || exit 1
	read -r from stop <<<"$settings"
	if [ -f deploy/kubernetes/upgrade.env ]; then
		cluster=$(cluster_setting <deploy/kubernetes/upgrade.env) || exit 1
	fi
	last=$(releases --merged HEAD | grep -vxF "$version" | head -n 1 || true)
	# A release, and a pre-release as its release, is newer than the last
	# one: hosts would take an older one for a downgrade.
	if [ -n "$last" ] && ! older "$last" "$final"; then
		echo "release: $version is not newer than the last release $last" >&2
		exit 1
	fi
	if [ -n "$last" ] && [ "$from" != - ] && older "$last" "$from"; then
		echo "release: deploy/upgrade.env: FROM $from is newer than the last release $last" >&2
		exit 1
	fi
	if [ -n "$last" ] && [ "${final##*.}" = 0 ] && [ "$from" != "$last" ]; then
		echo "release: deploy/upgrade.env: a new minor upgrades from the latest release of the minor before: set FROM=$last, not $from" >&2
		exit 1
	fi
	if [ "$stop" != - ] && older "$final" "$stop"; then
		echo "release: deploy/upgrade.env: STOP $stop is newer than $final" >&2
		exit 1
	fi
	if [ "$cluster" != - ] && older "$final" "$cluster"; then
		echo "release: deploy/kubernetes/upgrade.env: CLUSTER $cluster is newer than $final" >&2
		exit 1
	fi
	[ -n "$last" ] || return 0
	if [ -n "$(git diff --name-only "$last" HEAD -- deploy/kubernetes/sandbox/cluster)" ] && [ "$cluster" != "$final" ]; then
		echo "release: the cluster's part (deploy/kubernetes/sandbox/cluster) changed since $last, so instances need it first: set CLUSTER=$final in deploy/kubernetes/upgrade.env" >&2
		exit 1
	fi
	contracts=$(git diff --name-only --diff-filter=A "$last" HEAD -- '*/migrations/*.sql' | xargs -r grep -l -- '^-- contract:' || true)
	if [ -n "$contracts" ] && [ "$stop" != "$final" ]; then
		echo "release: these migrations contract the schema, so the release before must stop: set STOP=$final in deploy/upgrade.env" >&2
		printf '  %s\n' $contracts >&2
		exit 1
	fi
}

notes() {
	on_branch
	[ -z "$(git status --porcelain)" ] || { echo "release: the working tree is not clean" >&2; exit 1; }
	local logs=build/release passes=build/release/passes key step at reused="" failed="" integration="" e2e=""
	mkdir -p "$logs"
	key=$(gate_key)
	# Only this key's passes stay; FRESH=1 keeps none.
	if [ -n "${FRESH:-}" ]; then
		rm -f "$passes"
	elif [ -f "$passes" ]; then
		awk -v k="$key" '$3 == k || index($3, k ":") == 1' "$passes" >"$passes.new" && mv "$passes.new" "$passes"
	fi
	# The integration tests run on aiyori-postgres:dev, which they do not
	# build: before the gate it may hold another worktree's image or the
	# last release's, which the seed stack started from. Building this
	# commit's first means integration is reused, run and keyed on the image
	# that dev-up builds again for the seed, not on whatever the tag held.
	make --no-print-directory postgres-image
	for step in $reusable; do
		if at=$(passed "$step"); then reused="$reused${reused:+, }$step at $at"; fi
	done
	[ -z "$reused" ] || echo "release: reused for ${key%%:*}: $reused (FRESH=1 runs them again)"
	make check-generated lint
	if ! passed unit >/dev/null; then
		make test COVER="$logs/coverage-unit.out"
		pass unit
	fi
	if ! passed fuzz >/dev/null; then
		make fuzz
		pass fuzz
	fi
	if ! passed integration >/dev/null; then
		make test-integration COVER="$logs/coverage-integration.out" >"$logs/integration.log" 2>&1 &
		integration=$!
	fi
	if ! passed e2e >/dev/null; then
		if e2e_ports_free; then
			make test-e2e >"$logs/e2e.log" 2>&1 &
			e2e=$!
		else
			failed="e2e (a port it serves on is held)"
		fi
	fi
	# Both suites are waited for before anything can stop the script, so
	# none is left running with its ports; a pass that cannot be kept is a
	# failure like any other.
	local integrated=1 tested=1
	if [ -n "$integration" ]; then wait "$integration" && integrated=0; fi
	if [ -n "$e2e" ]; then wait "$e2e" && tested=0; fi
	if [ -n "$integration" ]; then
		make --no-print-directory test-services-down >/dev/null 2>&1 || true
		if [ "$integrated" = 0 ] && pass integration; then :; else failed="${failed:+$failed, }integration ($logs/integration.log)"; fi
	fi
	if [ -n "$e2e" ]; then
		if [ "$tested" = 0 ] && pass e2e; then :; else failed="${failed:+$failed, }e2e ($logs/e2e.log, build/e2e/junit.xml)"; fi
		if [ "$tested" != 0 ] && grep -Eq 'already (in )?used|already in use' "$logs/e2e.log"; then
			e2e_ports_free && echo "release: e2e's web server found a port in use that is free again" >&2 || true
		fi
	fi
	[ -z "$failed" ] || { echo "release: failed: $failed; make release-notes again on this commit runs only what has not passed" >&2; exit 1; }
	seed_migrations "$logs"
	for step in $reusable; do
		passed "$step" >/dev/null || { echo "release: $step has no pass for this commit in $passes" >&2; image_moved "$step"; exit 1; }
	done
	still_gating
	coverage "$logs"
	printf '%s\n' "${key%%:*}" >"$logs/gated-$version"
	make changelog VERSION="$version"
	if [ -n "$prerelease" ]; then
		echo "release: edit $(notes_file), run review-change, then dev/release.sh tag $version"
	else
		echo "release: edit the $version section of CHANGELOG.md, run review-change, then dev/release.sh tag $version"
	fi
}

# notes_file: where make changelog writes a pre-release's notes, which tag
# puts into its annotated tag.
notes_file() { printf 'build/release/notes-%s.md\n' "$version"; }

# fits_release refuses notes a GitHub release cannot hold: it takes 125000
# characters, and release.yml appends its footer. Once
# the tag is pushed its text is fixed, and a release workflow that failed
# on it would need the next version.
fits_release() {
	local size
	size=$(wc -c <"$1" | tr -d ' ')
	[ "$size" -le 124000 ] || {
		echo "release: $1 holds $size bytes; a GitHub release takes 125000 characters with the workflow's footer: shorten the notes to 124000" >&2
		exit 1
	}
}

# The gate's steps whose result is a function of the commit and the
# toolchain that ran them. Each pass is a line "step time key"
# (step_key) in build/release/passes, and a rerun with the same key
# runs only the steps without one, so a failure from outside the commit
# (a port another process held, a machine that slept) costs only that
# suite. The rest runs each time: check-generated and lint read the
# vulnerability databases and the release tags, the seed stack can
# change between runs, and the changelog reads the tags. The file is a
# convenience of the maintainer's machine, as gated-vX.Y.Z is: the
# release workflow still takes a tag only on a commit CI passed.
reusable="unit fuzz integration e2e"

# gate_key: HEAD, its tree and the Go and Node versions that run the
# steps; the version to release does not matter, since no step reads it.
# That the working tree is HEAD's is what still_gating checks.
gate_key() {
	printf '%s:%s:%s:%s\n' "$(git rev-parse HEAD)" "$(git rev-parse 'HEAD^{tree}')" "$(go env GOVERSION)" "$(node --version)"
}

# still_gating: HEAD, the toolchain and the clean working tree are still
# those of key. A run takes an hour, and a merge or an edit in this
# checkout meanwhile would otherwise credit the old key, or gate the new
# HEAD, with results of the other.
still_gating() {
	[ "$(gate_key)" = "$key" ] && [ -z "$(git status --porcelain)" ] ||
		{ echo "release: HEAD, the toolchain or the working tree changed during the gate; run it again" >&2; return 1; }
}

# step_key <step>: the key a pass of step holds. The integration tests
# run on the local aiyori-postgres:dev image, which their Compose file
# does not build (notes builds it), so its ID is part of theirs; without
# it nothing is reused or kept.
step_key() {
	local image
	case $1 in
	integration)
		image=$(docker image inspect -f '{{.Id}}' aiyori-postgres:dev 2>/dev/null) && [ -n "$image" ] || return 1
		printf '%s:%s\n' "$key" "$image"
		;;
	*) printf '%s\n' "$key" ;;
	esac
}

# image_moved <step>: when integration lost its pass because
# aiyori-postgres:dev holds another image than the one it passed on
# (dev-up rebuilt it differently, or another worktree built one), says so;
# the bare "no pass" sent the maintainer looking at the tests.
image_moved() {
	local ran now
	[ "$1" = integration ] && [ -f "$passes" ] || return 0
	ran=$(awk -v k="$key:" '$1 == "integration" && index($3, k) == 1 { i = substr($3, length(k) + 1) } END { print i }' "$passes")
	now=$(docker image inspect -f '{{.Id}}' aiyori-postgres:dev 2>/dev/null || true)
	[ -n "$ran" ] && [ "$ran" != "$now" ] || return 0
	echo "release: integration passed on aiyori-postgres:dev $ran, which is ${now:-gone} now: a build since replaced it with another ID (another worktree, or a build that is not reproducible)" >&2
}

# passed <step> prints the time of the step's pass under its key; unit
# and integration count only with the coverage profile they wrote.
passed() {
	local k
	case $1 in unit | integration) [ -s "$logs/coverage-$1.out" ] || return 1 ;; esac
	k=$(step_key "$1") || return 1
	[ -f "$passes" ] && awk -v s="$1" -v k="$k" '$1 == s && $3 == k { t = $2 } END { if (t == "") exit 1; print t }' "$passes"
}

# pass <step> records the step's pass, only while the run still gates key.
pass() {
	local k
	still_gating || return 1
	k=$(step_key "$1") || { echo "release: no aiyori-postgres:dev image after $1 passed; its pass is not kept" >&2; return 1; }
	printf '%s %s %s\n' "$1" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$k" >>"$passes"
}

# e2e_ports_free: nothing listens on the ports the e2e suite serves the
# app on (web/playwright.config.ts, which never reuses a server);
# otherwise it names each one's holder, which Playwright does not. A
# port that takes a connection while lsof names no process (missing, or
# another user's process it cannot see) is reported without one. The
# connection gets 2 seconds: bash's /dev/tcp has no timeout of its own,
# and where localhost drops rather than refuses, each probe would take
# the system's connect timeout (75 s on macOS); a port that accepts
# nothing within 2 seconds counts as free. Without timeout (exit 127) the
# port is probed without a limit rather than counted as free.
e2e_ports_free() {
	local port pid named probed free=0
	command -v lsof >/dev/null || echo "release: lsof is missing, so a held e2e port is reported without its process" >&2
	for port in "${E2E_PORT:-5174}" "${E2E_PWA_PORT:-5176}" "${E2E_POLICY_PORT:-5177}"; do
		named=""
		if command -v lsof >/dev/null; then
			for pid in $(lsof -nP -t -iTCP:"$port" -sTCP:LISTEN 2>/dev/null || true); do
				echo "release: e2e needs port $port, which PID $pid holds: $(ps -o command= -p "$pid" 2>/dev/null || true)" >&2
				named=1 free=1
			done
		fi
		[ -z "$named" ] || continue
		probed=0
		timeout 2 bash -c 'exec 3<>"/dev/tcp/localhost/$1"' _ "$port" 2>/dev/null || probed=$?
		if [ "$probed" = 127 ]; then
			echo "release: timeout is missing, so port $port is probed without a time limit" >&2
			probed=0
			(exec 3<>"/dev/tcp/localhost/$port") 2>/dev/null || probed=$?
		fi
		if [ "$probed" = 0 ]; then
			echo "release: e2e needs port $port, which a process lsof cannot name holds" >&2
			free=1
		fi
	done
	return "$free"
}

# seed_migrations runs this commit's migrations once against the load-test
# seed: the local stack that `make load` filled (200,000 messages and
# their tables, docs/how-to/run-a-load-test.md), started from the last
# release. `make dev-up` builds this commit's images and runs migrate on
# that database before the roles start, so a migration that waits for a
# lock (lock_timeout) or rewrites a large table fails or shows its time
# here, not on a host. STATE is that stack's state, the local stack's
# unless make release-notes was given another. Its log is
# build/release/seed-migrations.log.
seed_migrations() {
	local state=${STATE:-$PWD/deploy/compose/.state} log=$1/seed-migrations.log start=$SECONDS
	[ -f "$state/load.json" ] || { echo "release: no load-test seed in $state; start the last release's stack and run make load (docs/how-to/run-a-load-test.md)" >&2; exit 1; }
	make dev-up STATE="$state" >"$log" 2>&1 || { echo "release: the migrations failed on the load-test seed; see $log" >&2; exit 1; }
	AIYORI_STATE=$state deploy/compose/compose logs --no-color migrate >>"$log" 2>&1
	echo "release: migrated the load-test seed in $((SECONDS - start)) s with the image build ($log)"
}

# coverage reports the Go coverage of the unit and the integration tests,
# each package counting what its own tests cover, and keeps it per
# function in build/release/coverage-*.txt.
coverage() {
	local kind total
	for kind in unit integration; do
		go tool cover -func="$1/coverage-$kind.out" >"$1/coverage-$kind.txt"
		total=$(tail -n 1 "$1/coverage-$kind.txt" | awk '{print $NF}')
		echo "release: Go coverage of the $kind tests: $total ($1/coverage-$kind.txt)"
	done
}

# push publishes the tagged release in one atomic push, so a failure
# leaves origin as it was. It takes only what tag made: on the release
# branch, the commit release-notes gated with one release commit on top
# that changes CHANGELOG.md alone, tagged with the version; any other
# commit could otherwise reach main through the merge below. From main: main and the tag. From a hotfix
# branch: the tag and a merge of it into main whose tree is main's own
# (-s ours), built without switching to main, which another worktree has
# checked out. The fix reached main first (the release skill, Hotfix), so
# the merge adds nothing unreviewed; the release workflow and every host
# take a tag only on main (ADR 0028). Run it again after a failure: it
# merges with origin/main as it is then.
push() {
	on_branch tagged
	local gated=build/release/gated-$version merge since
	# A pre-release is its tag alone, on the gated head of main.
	if [ -n "$prerelease" ]; then
		[ -f "$gated" ] && [ "$(cat "$gated")" = "$(git rev-parse HEAD)" ] || { echo "release: HEAD is not the commit release-notes gated ($gated)" >&2; exit 1; }
		git push origin "refs/tags/$version"
		return
	fi
	[ -f "$gated" ] && [ "$(cat "$gated")" = "$(git rev-parse HEAD^)" ] || { echo "release: HEAD^ is not the commit release-notes gated ($gated)" >&2; exit 1; }
	[ "$(git diff --name-only HEAD^ HEAD)" = CHANGELOG.md ] || { echo "release: the release commit changes more than CHANGELOG.md" >&2; exit 1; }
	if [ "$branch" = main ]; then
		git push --atomic origin HEAD:refs/heads/main "refs/tags/$version"
		return
	fi
	# The release workflow requires CI's success on the tagged commit, and
	# main's merge keeps main's tree, so CI runs on the branch first.
	# Only the run this dispatch starts counts, not an older one of the
	# same commit.
	git push --force origin "HEAD:refs/heads/$branch"
	since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	gh workflow run ci.yml --ref "$branch"
	await_run ci.yml --commit "$(git rev-parse HEAD)" --event workflow_dispatch --created ">=$since"
	merge=$(git commit-tree "origin/main^{tree}" -p origin/main -p HEAD \
		-m "Merge tag '$version'" -m "Signed-off-by: $(git var GIT_COMMITTER_IDENT | sed 's/>.*/>/')${RELEASE_TRAILERS:+
$RELEASE_TRAILERS}")
	git push --atomic origin "$merge:refs/heads/main" "refs/tags/$version" ||
		{ echo "release: nothing was pushed; run dev/release.sh push $version again" >&2; exit 1; }
}

# await_run <workflow> <gh run list filters>... waits for the newest run
# of workflow that the filters name to start, then to succeed; it returns
# 1 when none starts within a minute or the run fails, so a caller can say
# what was already pushed.
await_run() {
	local workflow=$1 run tries=0
	shift
	until run=$(gh run list --workflow "$workflow" "$@" --limit 1 --json databaseId --jq '.[0].databaseId // empty') && [ -n "$run" ]; do
		[ $((tries += 1)) -le 30 ] || { echo "release: no $workflow run for $*" >&2; return 1; }
		sleep 2
	done
	case "$run" in "" | *[!0-9]*) echo "release: gh named no run id" >&2; return 1 ;; esac
	gh run watch "$run" --exit-status
}

tag() {
	on_branch
	local gated=build/release/gated-$version
	[ -f "$gated" ] && [ "$(cat "$gated")" = "$(git rev-parse HEAD)" ] || { echo "release: HEAD is not the commit release-notes gated ($gated)" >&2; exit 1; }
	if [ -n "$prerelease" ]; then
		# No release commit: the tag goes on the gated head of main, and its
		# message, the version and the edited notes, is the GitHub
		# release's text (release.yml). verbatim keeps the notes' "### "
		# headings, which git's default cleanup takes for comments.
		[ -s "$(notes_file)" ] || { echo "release: no notes in $(notes_file); make release-notes VERSION=$version writes them" >&2; exit 1; }
		fits_release "$(notes_file)"
		[ -z "$(git status --porcelain)" ] || { echo "release: a pre-release changes nothing; the working tree is not clean" >&2; exit 1; }
		git tag -a --cleanup=verbatim -F - "$version" < <(printf '%s\n\n' "$version"; cat "$(notes_file)")
	else
		grep -q "^## \[${version#v}\]" CHANGELOG.md || { echo "release: CHANGELOG.md has no section [${version#v}]" >&2; exit 1; }
		# The release's text is its section (release.yml, changelog notes).
		mkdir -p build/release
		awk -v head="## [${version#v}]" 'index($0, head) == 1 { p = 1; next } p && /^## \[/ { exit } p' CHANGELOG.md >"build/release/body-$version.md"
		fits_release "build/release/body-$version.md"
		[ -z "$(git status --porcelain -- ':!CHANGELOG.md')" ] || { echo "release: only CHANGELOG.md may be changed" >&2; exit 1; }
		make docs
		git add CHANGELOG.md
		# An agent that releases passes its trailers (Co-Authored-By and the
		# like) in RELEASE_TRAILERS, one per line.
		git commit --quiet -s -m "chore(release): $version" ${RELEASE_TRAILERS:+-m "$RELEASE_TRAILERS"}
		git tag -a "$version" -m "$version"
	fi
	if git cat-file tag "$version" | grep -q -- '^-----BEGIN '; then echo "release: $version is signed"; else echo "release: $version is not signed (git config tag.gpgSign)"; fi
	push
	await_run release.yml --branch "$version" || {
		echo "release: the tag $version (and for a release main) is pushed already; do not run push again. Its release workflow did not run or failed, so nothing is signed and no host can deploy.sh release $version: once Actions runs, rerun it (gh run list --workflow release.yml --branch $version; gh run rerun <id> --failed). Until then any host runs it from images built locally (make image, docker load, deploy.sh start; deploy/OPERATIONS.md)." >&2
		exit 1
	}
	echo "release: $version published; deploy with deploy/compose/deploy.sh release $version"
}

case "$step" in
notes) notes ;;
tag) tag ;;
push) push ;;
*) echo "usage: dev/release.sh notes|tag|push vX.Y.Z" >&2; exit 2 ;;
esac
