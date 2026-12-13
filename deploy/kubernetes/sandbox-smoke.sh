#!/bin/sh
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# make k8s-smoke's sandbox part (ADR 0021): runs a script in an offline
# sandbox with the assistant's OpenSandbox client (the work role's code,
# its integration test TestHelperRunsAScript built for the node) from a
# pod on sandbox-control, as the work role calls the servers; then asks
# the API server to admit, without creating them, a pod in a sandbox
# namespace that keeps docker-proxy's rules, which it must admit, and
# three that break one (privileged, another image, a hostPath), which it
# must refuse. Run from the repository root after deploy.sh.
set -eu
kubectl=${KUBECTL:-kubectl}
helper=$(mktemp)
# On a failure, what explains it: the servers' and the controller's logs and
# the sandbox namespaces' events.
diagnose() {
	for d in opensandbox-1 opensandbox-internet-1; do
		$kubectl -n aiyori logs "deployment/$d" --tail=40 2>&1 | grep -v '^ ' >&2 || true
	done
	$kubectl -n aiyori-sandbox-system logs deployment/opensandbox-controller --tail=40 >&2 || true
	$kubectl get events -n aiyori-sandbox --sort-by=.lastTimestamp 2>&1 | tail -20 >&2 || true
}
trap 's=$?; [ "$s" = 0 ] || diagnose; rm -f "$helper"; $kubectl -n aiyori delete pod sandbox-smoke --ignore-not-found --wait=false >/dev/null' EXIT

for d in opensandbox-1 opensandbox-2 opensandbox-internet-1 opensandbox-internet-2 sandbox-proxy; do
	$kubectl -n aiyori rollout status "deployment/$d" --timeout=5m
done
CGO_ENABLED=0 GOOS=linux GOARCH=$(go env GOARCH) go test -c -tags integration -o "$helper" \
	./internal/modules/assistant/internal/sandbox/opensandbox/

$kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Pod
metadata:
  name: sandbox-smoke
  namespace: aiyori
  labels: { app.kubernetes.io/name: sandbox-smoke, network.aiyori.io/sandbox-control: "true" }
spec:
  automountServiceAccountToken: false
  securityContext: { runAsNonRoot: true, runAsUser: 65532, runAsGroup: 65532, seccompProfile: { type: RuntimeDefault } }
  containers:
    - name: helper
      image: busybox:1.37.0@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec
      command: [sleep, "900"]
      resources: { limits: { cpu: 500m, memory: 256Mi } }
      securityContext: { allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: { drop: [ALL] } }
      volumeMounts:
        - { name: tmp, mountPath: /tmp }
        - { name: key, mountPath: /run/secrets, readOnly: true }
  volumes:
    - { name: tmp, emptyDir: { sizeLimit: 128Mi } }
    - { name: key, secret: { secretName: opensandbox-1-api-key } }
EOF
$kubectl -n aiyori wait --for=condition=Ready pod/sandbox-smoke --timeout=3m
$kubectl -n aiyori exec -i sandbox-smoke -- sh -c 'cat >/tmp/helper && chmod +x /tmp/helper' <"$helper"
image=python:3.13.17-slim-trixie@sha256:d98cc29d3266e535dd9da1099688d9cb3ca4753813571e071763d17725460962
out=$($kubectl -n aiyori exec sandbox-smoke -- sh -c "AIYORI_HELPER_SERVER=http://opensandbox-1:8080 AIYORI_HELPER_IMAGE=$image \
	AIYORI_HELPER_KEY=\$(cat /run/secrets/opensandbox_1_api_key) /tmp/helper -test.run TestHelperRunsAScript -test.v -test.timeout 5m" 2>&1) || {
	echo "$out" >&2
	echo "the script did not run in a sandbox" >&2
	exit 1
}
echo "$out" | grep 'OUTPUT: hello from 65534 (exit 0)' || {
	echo "$out" >&2
	exit 1
}

# A sandbox pod as OpenSandbox's controller makes one (without a token,
# which the API server would mount before the policies see the pod), which
# the policies complete and admit, then three that break a rule.
pod() {
	printf 'apiVersion: v1\nkind: Pod\nmetadata: { name: smoke, namespace: aiyori-sandbox }\nspec:\n  automountServiceAccountToken: false\n  containers:\n    - name: sandbox\n      image: %s\n      command: [sleep, "60"]\n      resources: { limits: { cpu: 100m, memory: 64Mi } }\n%s\n' "$1" "${2:-}"
}
pod "$image" | $kubectl create --dry-run=server -f - >/dev/null
echo "sandbox pod: admitted"
refused() {
	if got=$($kubectl create --dry-run=server -f - 2>&1); then
		echo "a sandbox pod with $1 was admitted" >&2
		exit 1
	fi
	echo "$got" | grep -q -e 'sandbox:' -e 'violates PodSecurity' || {
		echo "a sandbox pod with $1 failed otherwise: $got" >&2
		exit 1
	}
	echo "sandbox pod with $1: refused"
}
pod "$image" '      securityContext: { privileged: true }' | refused "privileged: true"
pod "busybox:1.37.0@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec" | refused "another image"
pod "$image" '      volumeMounts: [{ name: node, mountPath: /node }]
  volumes: [{ name: node, hostPath: { path: / } }]' | refused "a hostPath"
