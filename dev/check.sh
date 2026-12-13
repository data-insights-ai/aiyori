#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# make check: the quick loop while working. Checks what changed against
# the merge base with main (committed, staged, unstaged and new files):
# - Go: golangci-lint and the tests of each package with a changed file;
#   the repository checks (internal/checks: SPDX headers, file and package
#   sizes, layers) whenever a source file changed;
# - web: types, ESLint, knip, jscpd, dependency-cruiser, the token lint and
#   Prettier over the whole app (cached, seconds), and the Vitest tests of
#   each changed feature folder, or all of them for a change outside one;
# - docs: the quick checks; generated code when its sources changed.
# Not covered, so `make lint test` still runs before a commit: tests and
# lint of packages that import a changed package, dead code, web tests of
# other features, commit messages, gitleaks, the Kubernetes manifests, the
# rho-kit linter block, licenses, the docs build with axe, and generated
# files changed alone.
# Written for the bash 3.2 of macOS; the repository's paths hold no
# spaces, so the lists are plain words.
# make exports SHELLOPTS (Makefile); keep this script's nounset away
# from the tools it starts, whose shell wrappers do not expect it.
export -n SHELLOPTS
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

base=${CHECK_BASE:-$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main)}
changed=$({ git diff --name-only --diff-filter=d "$base"; git ls-files --others --exclude-standard; } | sort -u)
if [ -z "$changed" ]; then
	echo "check: nothing changed against $base"
	exit 0
fi

go_pkgs="" web_files="" web_tests="" docs=false generated=false migrations=false workflows=false
for f in $changed; do
	case "$f" in
	go.mod | go.sum) go_pkgs="./..." ;;
	*.gen.go | */postgres/gen/*) ;;
	*.go) go_pkgs="$go_pkgs ./$(dirname "$f")" ;;
	esac
	case "$f" in
	web/*.gen.ts) ;;
	web/*.ts | web/*.tsx | web/*.js | web/*.mjs | web/*.css | web/*.json) web_files="$web_files ${f#web/}" ;;
	esac
	# internal/checks reads every source file of the repository.
	case "$f" in
	*.go | *.ts | *.tsx | *.js | *.mjs | *.sh) go_pkgs="$go_pkgs ./internal/checks" ;;
	esac
	# The tests of a changed feature folder; a change outside the features
	# (app, ui, api, mocks, configuration) can reach every test, so all run.
	case "$f" in
	web/src/features/*/*) web_tests="$web_tests $(echo "$f" | cut -d/ -f2-4)" ;;
	web/*.gen.ts | web/*.md) ;;
	web/*) web_tests=" ALL" ;;
	esac
	case "$f" in
	docs/* | deploy/OPERATIONS.md) docs=true ;;
	api/*.yaml | api/modules/* | */postgres/queries/* | */postgres/migrations/*) generated=true ;;
	esac
	case "$f" in
	*/migrations/*.sql | .squawk.toml) migrations=true ;;
	.github/workflows/*) workflows=true ;;
	esac
done
case "$go_pkgs" in *./...*) go_pkgs="./..." ;; esac
go_pkgs=$(echo $go_pkgs | tr ' ' '\n' | sort -u | tr '\n' ' ')

if $generated; then
	echo "== generated code"
	make --no-print-directory check-generated
fi
if [ -n "${go_pkgs// /}" ]; then
	echo "== go: $go_pkgs"
	extra=$(sed -n 's/^GOLANGCI_EXTRA := //p' Makefile)
	go tool -modfile=tools/lint/go.mod golangci-lint run --allow-parallel-runners --enable "$extra" --build-tags integration $go_pkgs
	go test -race -timeout "$(sed -n 's/^GO_HANG := //p' Makefile)" $go_pkgs
	# GO_NORACE (Makefile) build their whole-program analyses only without -race.
	for p in $(sed -n 's/^GO_NORACE := //p' Makefile); do
		case " $go_pkgs " in *" ./... "* | *" $p "*) go test -timeout "$(sed -n 's/^GO_HANG := //p' Makefile)" "$p" ;; esac
	done
fi
if [ -n "$web_files" ]; then
	echo "== web:$web_files"
	cd web
	corepack pnpm typecheck
	# ESLint and Prettier keep caches; knip, jscpd, dependency-cruiser and
	# the token lint take 0.3 to 2.5 s over the whole app.
	corepack pnpm lint
	corepack pnpm lint:unused
	corepack pnpm lint:copies
	corepack pnpm lint:deps
	corepack pnpm lint:tokens
	corepack pnpm format:check
	case "$web_tests" in
	*" ALL"*) corepack pnpm exec vitest run ;;
	*) corepack pnpm exec vitest run --passWithNoTests $(echo $web_tests | tr ' ' '\n' | sort -u) ;;
	esac
	cd ..
fi
if $migrations; then
	echo "== migrations"
	make --no-print-directory migrations-lint
fi
if $workflows; then
	echo "== workflows"
	make --no-print-directory actions-lint
fi
if $docs; then
	echo "== docs"
	make --no-print-directory docs-check
fi
echo "check: passed for $(echo "$changed" | wc -l | tr -d ' ') changed files; run make lint test before you commit"
