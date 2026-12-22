# 0034 Many instances on one platform

## Context

datAInsights hosts Aiyori for many organizations on shared
infrastructure. Aiyori serves one workspace per installation, with one
internal CA, key set, audit chain and sign-on.

## Decision

- **An instance per organization**: its own namespace, sandbox
  namespaces, CA, keys, audit chain, Redis, bucket and database.
  Instances share infrastructure (a PostgreSQL cluster, mail relay,
  monitoring, cert-manager), never data.
- On a shared cluster each instance gets its own logins that take the
  fixed group roles the migrations grant to; `aiyori provision` creates
  them from the platform's namespace, never an instance's.
- **Upgrades without a person**: every step is in the deploy scripts,
  driven by `deploy/upgrade.env` (`FROM`, `STOP`) and the cluster's part
  applied first by `cluster.sh`.

How it works: [Many instances on one platform](../explanation/platform.md).

## Consequences

- An instance is the self-hosted product with a platform's overlay.
- Adding an instance is provisioning, not a release.

## Alternatives

- **One database with a tenant column**: one query mistake shows a
  customer another's messages.
- **A PostgreSQL server per instance**: memory, WAL and backups each.
- **An operator or Helm chart**: a second way to deploy beside ADR 0021.
