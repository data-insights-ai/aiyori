#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# The maintainer's side of a release (.claude/skills/release), in two
# steps with the editing of the notes between them:
#
#   dev/release.sh notes vX.Y.Z   # gate on merged main, then CHANGELOG.md's section
#   dev/release.sh tag vX.Y.Z     # docs, release commit, tag, push, wait for the workflow
#   dev/release.sh push vX.Y.Z    # the push of tag alone, again after it failed
#
# Both refuse a version that may not ship the API changes since the last
# tag: a break of a client of it (oasdiff ERR, or a commit marked
# breaking) needs a new minor in 0.x, a new major from 1.0
# (`make api-breaking`, ADR 0033), and a deploy/upgrade.env that does not
# fit the version: a new minor's FROM is not the latest release of the
# minor before, a schema contraction that STOP does not name, or a change
# of the cluster's part (deploy/kubernetes/sandbox/cluster) that CLUSTER
# of deploy/kubernetes/upgrade.env does not name.
# Both run on main, or for a hotfix on hotfix/vX.Y.Z, a branch from the
# latest release's tag whose version is its next patch.
# notes refuses anything but a clean branch equal to its origin, then runs
# the gate: `make check-generated lint test` (generated code committed),
# every fuzz target a few minutes in all (`make fuzz`), and the heavy
# suites `make test-integration` and `make test-e2e` side by side, each
# into its log under build/release/; then the migrations once against
# the load-test seed (seed_migrations); reports the Go coverage of the
# unit and integration tests and records the gated commit in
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

step=${1:-} version=${2:-}
printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || { echo "usage: dev/release.sh notes|tag|push vX.Y.Z" >&2; exit 2; }

# branch is main for a release, or hotfix/vX.Y.Z for a hotfix: a branch
# from the latest release's tag whose version is that release's next
# patch (.claude/skills/release, Hotfix).
branch=main
[ "$(git rev-parse --abbrev-ref HEAD)" != "hotfix/$version" ] || branch=hotfix/$version

# on_branch [tagged]: HEAD is the branch, equal to its origin, and the
# version is free. With tagged (push), HEAD is the release commit on top
# of its origin instead, and the version tags it.
on_branch() {
	git fetch --quiet origin "$branch" main --tags
	[ "$(git rev-parse --abbrev-ref HEAD)" = "$branch" ] || { echo "release: not on main (or on hotfix/$version for a hotfix)" >&2; exit 1; }
	if [ -z "${1:-}" ]; then
		[ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$branch")" ] || { echo "release: $branch differs from origin/$branch" >&2; exit 1; }
		! git rev-parse -q --verify "refs/tags/$version" >/dev/null || { echo "release: $version exists" >&2; exit 1; }
	else
		[ "$(git rev-parse HEAD^)" = "$(git rev-parse "origin/$branch")" ] || { echo "release: HEAD is not one release commit on origin/$branch" >&2; exit 1; }
		[ "$(git rev-parse -q --verify "refs/tags/$version^{commit}")" = "$(git rev-parse HEAD)" ] || { echo "release: $version does not tag HEAD" >&2; exit 1; }
	fi
	if [ "$branch" != main ]; then
		local latest patch
		latest=$(git tag -l 'v*.*.*' --sort=-v:refname | grep -vxF "$version" | head -n 1)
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

# upgrade_checks: deploy/upgrade.env says what the hosts need of this
# release (ADR 0034). FROM is no newer than the last release, and a new
# minor or major (X.Y.0) names the last release, the latest of the minor
# before (ADR 0033). STOP is no newer than this version, and names it
# when a migration since the last release contracts the schema
# (-- contract:), which the release before cannot run on. CLUSTER is no
# newer than this version, and names it when the cluster's part changed
# since the last release, which the instances' deploy.sh then waits for.
upgrade_checks() {
	local settings from stop last contracts cluster=-
	# shellcheck source=../deploy/upgrade.sh
	. "$(dirname "${BASH_SOURCE[0]}")/../deploy/upgrade.sh"
	settings=$(upgrade_settings <deploy/upgrade.env) || exit 1
	read -r from stop <<<"$settings"
	if [ -f deploy/kubernetes/upgrade.env ]; then
		cluster=$(cluster_setting <deploy/kubernetes/upgrade.env) || exit 1
	fi
	last=$(git tag -l 'v*.*.*' --merged HEAD --sort=-v:refname | grep -vxF "$version" | head -n 1 || true)
	if [ -n "$last" ] && [ "$from" != - ] && older "$last" "$from"; then
		echo "release: deploy/upgrade.env: FROM $from is newer than the last release $last" >&2
		exit 1
	fi
	if [ -n "$last" ] && [ "${version##*.}" = 0 ] && [ "$from" != "$last" ]; then
		echo "release: deploy/upgrade.env: a new minor upgrades from the latest release of the minor before: set FROM=$last, not $from" >&2
		exit 1
	fi
	if [ "$stop" != - ] && older "$version" "$stop"; then
		echo "release: deploy/upgrade.env: STOP $stop is newer than $version" >&2
		exit 1
	fi
	if [ "$cluster" != - ] && older "$version" "$cluster"; then
		echo "release: deploy/kubernetes/upgrade.env: CLUSTER $cluster is newer than $version" >&2
		exit 1
	fi
	[ -n "$last" ] || return 0
	if [ -n "$(git diff --name-only "$last" HEAD -- deploy/kubernetes/sandbox/cluster)" ] && [ "$cluster" != "$version" ]; then
		echo "release: the cluster's part (deploy/kubernetes/sandbox/cluster) changed since $last, so instances need it first: set CLUSTER=$version in deploy/kubernetes/upgrade.env" >&2
		exit 1
	fi
	contracts=$(git diff --name-only --diff-filter=A "$last" HEAD -- '*/migrations/*.sql' | xargs -r grep -l -- '^-- contract:' || true)
	if [ -n "$contracts" ] && [ "$stop" != "$version" ]; then
		echo "release: these migrations contract the schema, so the release before must stop: set STOP=$version in deploy/upgrade.env" >&2
		printf '  %s\n' $contracts >&2
		exit 1
	fi
}

notes() {
	on_branch
	[ -z "$(git status --porcelain)" ] || { echo "release: the working tree is not clean" >&2; exit 1; }
	local logs=build/release pids=() failed=0
	mkdir -p "$logs"
	make check-generated lint
	make test COVER="$logs/coverage-unit.out"
	make fuzz
	make test-integration COVER="$logs/coverage-integration.out" >"$logs/integration.log" 2>&1 & pids+=($!)
	make test-e2e >"$logs/e2e.log" 2>&1 & pids+=($!)
	for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
	make --no-print-directory test-services-down >/dev/null 2>&1 || true
	[ "$failed" = 0 ] || { echo "release: a heavy suite failed; see $logs/integration.log, $logs/e2e.log and build/e2e/junit.xml" >&2; exit 1; }
	seed_migrations "$logs"
	coverage "$logs"
	git rev-parse HEAD >"$logs/gated-$version"
	make changelog VERSION="$version"
	echo "release: edit the $version section of CHANGELOG.md, run review-change, then dev/release.sh tag $version"
}

# seed_migrations runs this commit's migrations once against the load-test
# seed: the local stack that `make load` filled (200,000 messages and
# their tables, docs/how-to/run-a-load-test.md), started from the last
# release. `make dev-up` builds this commit's images and runs migrate on
# that database before the roles start, so a migration that waits for a
# lock (lock_timeout) or rewrites a large table fails or shows its time
# here, not on a host. Its log is build/release/seed-migrations.log.
seed_migrations() {
	local state=deploy/compose/.state log=$1/seed-migrations.log start=$SECONDS
	[ -f "$state/load.json" ] || { echo "release: no load-test seed in $state; start the last release's stack and run make load (docs/how-to/run-a-load-test.md)" >&2; exit 1; }
	make dev-up >"$log" 2>&1 || { echo "release: the migrations failed on the load-test seed; see $log" >&2; exit 1; }
	AIYORI_STATE=$PWD/$state deploy/compose/compose logs --no-color migrate >>"$log" 2>&1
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
	grep -q "^## \[${version#v}\]" CHANGELOG.md || { echo "release: CHANGELOG.md has no section [${version#v}]" >&2; exit 1; }
	[ -z "$(git status --porcelain -- ':!CHANGELOG.md')" ] || { echo "release: only CHANGELOG.md may be changed" >&2; exit 1; }
	make docs
	git add CHANGELOG.md
	# An agent that releases passes its trailers (Co-Authored-By and the
	# like) in RELEASE_TRAILERS, one per line.
	git commit --quiet -s -m "chore(release): $version" ${RELEASE_TRAILERS:+-m "$RELEASE_TRAILERS"}
	git tag -a "$version" -m "$version"
	if git cat-file tag "$version" | grep -q -- '^-----BEGIN '; then echo "release: $version is signed"; else echo "release: $version is not signed (git config tag.gpgSign)"; fi
	push
	await_run release.yml --branch "$version" || {
		echo "release: main and the tag $version are pushed already; do not run push again. Its release workflow did not run or failed, so nothing is signed and no host can deploy.sh release $version: once Actions runs, rerun it (gh run list --workflow release.yml --branch $version; gh run rerun <id>). Until then any host runs it from images built locally (make image, docker load, deploy.sh start; deploy/OPERATIONS.md)." >&2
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
