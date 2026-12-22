# 0021 Kubernetes with Kustomize

## Context

Larger operators run Kubernetes with several replicas and external
PostgreSQL, Redis and object storage. The deployment there must keep
what `deploy/compose/compose.yaml` promises and `hardening_test.go`
checks, without drifting from it.

## Decision

- `deploy/kubernetes/` is plain Kustomize: a base, components and
  overlays, with the same hardening as Compose and the `restricted` pod
  security standard. **Parity tests** render every build against
  compose.yaml: workloads, variables, secrets, images, certificates and
  exactly Compose's network edges.
- External services authenticate clients by certificates of the
  internal CA; passwords would undo ADR 0004.
- Several replicas share state through PostgreSQL (`SKIP LOCKED`, River)
  and Redis (Centrifuge, rate limits).
- Sandboxes run with admission policies at least as strict as
  `docker-proxy`; without a gVisor or Kata RuntimeClass they share the
  node's kernel.

How it works: [Kubernetes](../explanation/kubernetes.md).

## Consequences

- A change to Compose's shape fails the parity tests until Kubernetes
  follows.
- A managed database that cannot authenticate by certificate is not
  supported.

## Alternatives

- **Helm**: templates the tests cannot read unrendered.
- **A service mesh**: the workloads already speak mutual TLS.
- **Kyverno or Gatekeeper**: another webhook and operator to run.
