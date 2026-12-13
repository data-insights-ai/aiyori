#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Creates the cluster's Secrets from the files deploy/compose/secrets.sh
# keeps under <state>/secrets: one Secret per key, named after it with
# dashes, the file as its only entry, as base mounts them. Existing files
# are kept, so running it again adds what a new release needs. For a
# cluster without an external secret store (the dev overlay); production
# uses components/external-secrets. Nothing is printed: the Secrets go to
# KUBECTL (default kubectl) on stdin, applied server-side so no copy lands
# in an annotation.
#   deploy/kubernetes/secrets.sh <state directory> [namespace]
set -eu
state=${1:?usage: secrets.sh <state> [namespace]}
ns=${2:-aiyori}
kubectl=${KUBECTL:-kubectl}
"$(dirname "$0")/../compose/secrets.sh" "$state"
for file in "$state"/secrets/*; do
	key=$(basename "$file")
	printf -- '---\napiVersion: v1\nkind: Secret\nmetadata:\n  name: %s\n  namespace: %s\ntype: Opaque\ndata:\n  %s: "%s"\n' \
		"$(echo "$key" | tr _ -)" "$ns" "$key" "$(base64 <"$file" | tr -d '\n')"
done | $kubectl apply --server-side --force-conflicts -f - >/dev/null
