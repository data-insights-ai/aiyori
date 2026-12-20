# Kubernetes

The decision is [ADR 0021](../adr/0021-kubernetes.md); this page holds how it works and why.

Larger operators run Kubernetes with several replicas and external
PostgreSQL, Redis and object storage. The deployment there must keep
what `deploy/compose/compose.yaml` promises and `hardening_test.go`
checks, without drifting from it.

## Kustomize, tested for parity

`deploy/kubernetes/` holds a base, the components `tracing` and
`external-secrets`, a `dev` overlay (kind) and an example `production`
overlay (`deploy/OPERATIONS.md`). The base is plain manifests that
kubeconform validates and the tests read.

- **Environment**: compose.yaml's variables by name, values from one
  ConfigMap, no `envFrom`.
- **Hardening**: non-root, read-only root, all capabilities dropped, no
  privilege escalation, seccomp `RuntimeDefault`, no service account
  token except for OpenSandbox, images by digest; the namespace enforces
  the `restricted` pod security standard.
- **Keys**: one Secret per key, mounted under `/run/secrets`.
- **Certificates**: cert-manager from an internal CA (ECDSA P-256, 30
  days, renewed 10 days before), in the files the binary reloads.
- **Networks**: each Compose network is a label; after a default deny,
  policies allow members to reach the listener's port; `egress` reaches
  public addresses only; only web is reached from outside.

The parity tests render every build against compose.yaml: each service
has a workload (or a stated reason) with the same networks, variables,
secrets, volumes, image and certificate, and the NetworkPolicies allow
exactly Compose's edges for every pair of pods and port; nothing but
DNS and the sandbox edges leaves for another namespace.

## External services

PostgreSQL, Redis and the bucket are reached under the names in their
certificates and must authenticate clients by certificate of the
internal CA; a managed database that cannot is not supported, since
passwords would undo ADR 0004. With
several nodes, attachments go to a bucket.

## Deploy order

`deploy.sh` applies everything but the api, work and web Deployments,
waits for the migrate Job, then applies those. Expand-only migrations
let the running release work on the new schema, and a rollback is the
previous release's images; a contracting release stops the one
before (`STOP` in `deploy/upgrade.env`).

## Several replicas

- Realtime: Centrifuge's broker, history and presence on Redis.
- Outbox relay, the api's rounds: rows claimed with `SKIP LOCKED` or a
  conditional update; order across replicas is not kept.
- Jobs: River, one leader for periodic jobs; the api's client never
  leads.
- Rate limits (per person, API key or client address) and a person's
  concurrent model calls are counted in Redis; while Redis fails each
  replica counts alone. `AI_MAX_RUNS` stays per replica.
- Stopping an answer in another replica takes effect at its next write,
  within 700 ms.
- Web: one public certificate through cert-manager, not ACME per pod.

## Sandboxes

OpenSandbox ([Agent tools and sandbox](../explanation/agent-tools.md)) runs with Compose's servers, sandboxes in
`aiyori-sandbox` and `aiyori-sandbox-internet`, `sandbox-proxy` the only
way out. Admission policies replace `docker-proxy` and are at least
as strict:

- A **ValidatingAdmissionPolicy** refuses every sandbox pod that breaks
  a `docker-proxy` rule: allowed images, the RuntimeClass, no host
  network, PID, IPC, `hostPort` or volumes but sized emptyDir, not
  privileged, capabilities dropped, non-root, read-only root, limits on
  every container. A **MutatingAdmissionPolicy** first fills in what
  OpenSandbox leaves out, never overriding a pod's value, so a pod that
  asks for more is refused. Both need Kubernetes 1.36, the oldest
  supported.
- Pod Security Admission enforces `restricted` on the sandbox and
  controller namespaces; a ResourceQuota allows two pods per namespace;
  processes are capped by the kubelet's `podPidsLimit`.
- Roles, no ClusterRole: a server creates and deletes BatchSandboxes in
  its namespace, only reads pods and reads no Secret; nobody has exec.
- A sandbox is reached only by its servers on execd's port and reaches
  nothing or the proxy, with no DNS.

A gVisor or Kata RuntimeClass is set in the production overlay. Without
one, sandboxes share the node's kernel, weaker than Compose's gVisor;
the operator then runs only skills they trust.

## Alternatives weighed

- **Helm**: templates the tests cannot read unrendered.
- **A service mesh**: the workloads already speak mutual TLS.
- **Migrate in an init container**: every replica would migrate.
- **One Secret per workload**: shared keys would drift on rotation.
- **Sandboxes without admission policies**: servers could create any
  pod in their namespaces.
- **Kyverno or Gatekeeper**: another webhook and operator to run.
- **One server running many sandboxes**: Aiyori clears a server's
  sandboxes per run and admission counts servers; the Compose shape
  keeps one code path.
- **csi-driver-spiffe**: per-pod identities buy nothing over one
  certificate per workload.
