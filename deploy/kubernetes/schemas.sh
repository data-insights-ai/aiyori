#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Puts the schemas of schemas.sha256 into the cache directory $1, fetching
# only those missing and checking each against its checksum, so make
# k8s-lint validates against exactly these files and runs offline once they
# are cached. Prints kubeconform's -schema-location arguments.
set -eu
cache=${1:?usage: schemas.sh <cache directory>}
here=$(dirname "$0")
kubernetes=https://raw.githubusercontent.com/yannh/kubernetes-json-schema/88b0235585da4efb0e4bc6cc00baccf0e327e54d/v1.36.4-standalone-strict
crds=https://raw.githubusercontent.com/datreeio/CRDs-catalog/784ec895547a36e548e6810b41f27baade3a0890
grep -v '^#' "$here/schemas.sha256" | while read -r sum file; do
	target="$cache/$file"
	if [ ! -f "$target" ] || ! echo "$sum  $target" | shasum -a 256 -c - >/dev/null 2>&1; then
		case $file in
		kubernetes/*) url="$kubernetes/${file#kubernetes/}" ;;
		crds/*) url="$crds/${file#crds/}" ;;
		*) echo "schemas.sha256: unknown catalog of $file" >&2; exit 1 ;;
		esac
		mkdir -p "$(dirname "$target")"
		curl --fail --silent --show-error --location --retry 5 --retry-all-errors --output "$target.part" "$url"
		echo "$sum  $target.part" | shasum -a 256 -c - >/dev/null || { echo "schema $file does not match its checksum" >&2; exit 1; }
		mv "$target.part" "$target"
	fi
done
echo "-schema-location $cache/kubernetes/{{.ResourceKind}}{{.KindSuffix}}.json -schema-location $cache/crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
