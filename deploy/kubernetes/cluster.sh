#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Applies the cluster's part of a release on a shared platform without a
# person (ADR 0034), as the cluster's administrator, before any instance
# deploys that release:
#
#   deploy/kubernetes/cluster.sh <cluster overlay> vX.Y.Z
#
# The overlay is the platform's copy of overlays/cluster: OpenSandbox's
# CRDs, the admission policies and the sandboxes' floor
# (sandbox/cluster), nothing an instance owns and no credential. It is
# applied server-side, its CRDs waited for until Established, and the
# release recorded as the ConfigMap cluster-release in aiyori-platform,
# which deploy.sh reads against deploy/kubernetes/upgrade.env's CLUSTER
# before it changes anything. The cluster's part only grows (a CRD keeps
# every field an older controller writes), so instances of an older
# release run on it, and a release older than the recorded one is
# refused: it would take from the CRDs what newer instances use. Running
# it again with the same release changes nothing. KUBECTL names the
# client (default kubectl). Run from a checkout of the release's tag.
set -eu
overlay=${1:-} version=${2:-}
here=$(dirname "$0")
kubectl=${KUBECTL:-kubectl}
# shellcheck source=../upgrade.sh
. "$here/../upgrade.sh"
[ -n "$overlay" ] && is_version "$version" ||
	{ echo "usage: cluster.sh <cluster overlay> vX.Y.Z" >&2; exit 2; }
manifests=$(mktemp)
trap 'rm -f "$manifests"' EXIT

# A record that cannot be read (Forbidden, the API server) refuses with
# kubectl's error: read as none, it would let an older release go back.
recorded=$($kubectl -n aiyori-platform get configmap cluster-release --ignore-not-found -o 'jsonpath={.data.version}') ||
	{ echo "cluster.sh: refused, the ConfigMap cluster-release of aiyori-platform cannot be read (above)" >&2; exit 1; }
if [ -n "$recorded" ]; then
	is_version "$recorded" || { echo "cluster.sh: refused, the recorded release is no vX.Y.Z" >&2; exit 1; }
	if older "$version" "$recorded"; then
		echo "cluster.sh: refused, the cluster's part is at $recorded, newer than $version; instances of $recorded may need it" >&2
		exit 1
	fi
fi
go tool -modfile="$here/../../tools/go.mod" kustomize build --load-restrictor LoadRestrictionsNone "$overlay" >"$manifests"
crds=$(awk '/^---/ { crd = 0 } /^kind: CustomResourceDefinition$/ { crd = 1 } crd && /^  name: / { print "customresourcedefinition/" $2 }' "$manifests")
[ -n "$crds" ] || { echo "cluster.sh: refused, $overlay holds no CRD; it is not the cluster's part (overlays/cluster)" >&2; exit 1; }
# kustomize puts the namespace and the CRDs first.
$kubectl apply --server-side -f - <"$manifests"
# shellcheck disable=SC2086 # the CRDs' names
$kubectl wait --for=condition=Established $crds --timeout=2m
$kubectl -n aiyori-platform create configmap cluster-release --from-literal=version="$version" --dry-run=client -o yaml |
	$kubectl apply --server-side --force-conflicts -f -
echo "cluster: $version applied; recorded in the ConfigMap cluster-release of aiyori-platform"
