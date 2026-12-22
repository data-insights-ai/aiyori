# Many instances on one platform

The decision is [ADR 0034](../adr/0034-many-instances-on-one-platform.md); this page holds how it works and why.

datAInsights hosts Aiyori for many organizations on shared
infrastructure. Aiyori serves one workspace per installation, with one
internal CA (ADR 0004), key set, audit chain (ADR 0011) and sign-on
([Single sign-on](../explanation/sign-on.md)). The platform's business side (booking, billing, GitOps
repository, release rings, DNS) is not in this repository.

## An instance per organization

An instance is one organization's Aiyori in its own namespace
(`aiyori-<instance>`) with the workloads of `deploy/kubernetes/base`,
its own sandbox namespaces, internal CA, keys, audit chain, sign-on,
Redis, bucket and database. Each is upgraded on its own. Instances
share infrastructure, never data:

| Shared by the platform | Each instance's own |
|---|---|
| a PostgreSQL cluster | its database, logins and backups |
| the mail relay (`SMTP_HOST`) | sender and recipients |
| one Prometheus, Alertmanager and PostgreSQL exporter | its Redis exporter |
| cert-manager, the database client CA (`aiyori-db`), External Secrets, the load balancer | its internal CA, secret store and public certificate |
| OpenSandbox's CRDs, admission policies, RuntimeClass and capacity (`deploy/kubernetes/sandbox/cluster`) | its sandbox namespaces, OpenSandbox controller and allowed images |

A database per instance keeps organizations apart even when a query is
wrong, and keeps chains, keys, backups, exports, deletion, upgrades and
rollbacks per customer, without changing the product.

## The database on a shared cluster

Logins are global in a cluster, and the migrations grant to fixed names
and check `current_user`. So:

- The groups `aiyori_migrate`, `aiyori_app`, `aiyori_work` and
  `aiyori_audit_retention` cannot log in and hold rights only inside
  databases. Provisioning refuses a group with more
  (`deploy/OPERATIONS.md` lists the checks), so a single-instance
  cluster, whose `init.sql` makes logins of these names, never becomes
  a platform's.
- Each instance has a role named after its database and the logins
  `<instance>_migrate`, `_app`, `_work` and `_audit_retention`, members
  of it and of their group, which they take at sign-in (`ALTER ROLE …
  SET role`), so grants and `current_user` checks match a Compose host.
  The migrate login owns the database; only the instance's role may
  connect (`samerole`).
- PostgreSQL has one `ssl_ca_file` for all clients, so the cluster
  trusts one client CA, the ClusterIssuer `aiyori-db`, not each
  instance's. Its approval policy signs a request from
  `aiyori-<instance>` only for that organization (`CN=api,O=<instance>`,
  mapped by `clientname=DN` to `<instance>_app`). The api and work role
  present it as `DATABASE_TLS_CERT`.
- `aiyori provision -instance <name>` runs before every deploy with an
  administrator's `CREATEDB` and `CREATEROLE`, no superuser, creates
  what is missing and changes nothing in place. It refuses a role or
  database of the instance's names that is not its own (instance names
  have no underscore). That credential could
  drop every instance, so provisioning and the reset before a restore
  run as Jobs in `aiyori-platform`, never in an instance's namespace.
- pgvector is not trusted; where the administrator cannot create it,
  the superuser runs `aiyori provision -platform` once to make the
  template `aiyori_template`.
- Only the platform's `postgres-exporter` has `pg_monitor` (as
  `aiyori_monitor`, without statement text), since it shows every
  instance's sessions.

Compose keeps its own PostgreSQL and `init.sql`.

## Redis, secrets, monitoring

Redis keys name no workspace, so each instance runs its own Redis
(under 20 MiB idle). An instance's keys come from a `SecretStore` named
`aiyori` that reads only its keys. `deploy/kubernetes/deploy.sh` adds
a key a release needs and the store lacks (`PushSecret`, only if
absent); it never replaces one.

The platform's Prometheus and Alertmanager in `aiyori-monitoring` watch
every instance; every series carries the instance's name. An instance
runs only its Redis exporter. The metrics ports admit only the
platform's Prometheus, by a NetworkPolicy and by a client certificate
of the platform's monitoring CA with the ID
`spiffe://aiyori-platform/monitor` (`MONITOR_CA_CERT`). Metrics name no
message, statement or person. A Compose host keeps its own monitoring.

## The small profile

`components/instance-small`, the default of `overlays/instance`, runs
one replica per workload with base's limits; one instance requests 310m
CPU and 712 MiB (`deploy/OPERATIONS.md`). Without it an instance gets
base's two replicas.

## Upgrades without a person

No step of an upgrade is left to a person: a platform of many instances
upgrades from its GitOps repository by running scripts. A release's
signed bundle holds `deploy/upgrade.env`: `FROM`, the oldest release it
upgrades from (ADR 0033), and `STOP`, the last release whose upgrade
stops the api and work role first. `dev/release.sh` refuses a release
whose migrations contract the schema unless `STOP` names it.

The cluster's part (OpenSandbox's CRDs, the admission policies, the
sandboxes' floor) is cluster-scoped, so the instance's deployer, which
applies nothing outside its namespaces, cannot apply it. On a shared
platform `deploy/kubernetes/cluster.sh <cluster overlay> vX.Y.Z` applies
it first, with the cluster administrator's credential, waits for its
CRDs and records the release as `cluster-release` in `aiyori-platform`;
then each instance deploys. `CLUSTER` in `deploy/kubernetes/upgrade.env`
names the oldest cluster release an instance needs, and `deploy.sh`
refuses an instance, before it changes anything, while the record is
older or missing; `dev/release.sh` refuses a release that changes the
cluster's part unless `CLUSTER` names it. The cluster's part only grows,
so `cluster.sh` refuses a release older than the recorded one and older
instances run on it. A single-instance overlay that holds the cluster's
part applies it in its own deploy and needs no record. `CLUSTER` has a
file of its own because a Compose host reads `deploy/upgrade.env` with
the parser of the release it runs, which refuses unknown lines.

Both deploy scripts run one sequence: verify, refuse a host older than
`FROM`, stop if `STOP` says so, back up, provision, migrate, `rekey`,
start, check health, `audit-verify` against the last head, record the
release and head. A failure after the backup, or a signal that ends the
script, returns to the previous release, with the backup's database when
the release stopped the one before; a failure before migrate restarts the
stopped roles. `deploy.sh rollback` goes back by hand and `deploy.sh
restore` puts a backup back, on both platforms; each verifies the audit
chain against the head kept with that database.

The deploy record lives in `aiyori-platform`, since a record in the
tenant's namespace would let the tenant choose what the deployer applies
with the platform's credential. The new audit head comes from a Job's log
in the tenant's namespace, so `deploy.sh` records it only in the exact
form `audit-verify` prints, and refuses a record that holds anything but
what it writes. The deployer applies nothing outside the
instance's namespaces. An instance's name is never reused: its
certificates stay valid until they expire. A 0.2.0 host has no record;
its release is read from the api's image.

## The first admin

`FIRST_ADMIN_EMAIL` makes a Job run `aiyori invite -once -mail` on every
deploy: while no admin is enabled it revokes the previous link and mails
a new one to that address, so no log, pod status or event holds it. On
Compose, `deploy.sh install` prints the link instead.

## Consequences

- An instance is the self-hosted product with a platform's overlay; a
  fix for one is a fix for all.
- Adding an instance is provisioning (namespace, secret store, database,
  DNS name), not a release.
- `deploy/kubernetes/overlays/instance` is the example the platform's
  GitOps repository copies; its tests keep every reference inside the
  instance's namespaces.

## Alternatives weighed

- **One database with a tenant column**: one query mistake shows a
  customer another's messages.
- **A schema per instance**: the migrations' schema names are fixed.
- **A PostgreSQL server per instance**: its own memory, WAL, backups and
  failover each.
- **Shared sandbox namespaces**: a server's Role spans its namespace.
- **An operator or Helm chart**: a second way to deploy beside Kustomize
  (ADR 0021), outside the parity tests.
- **Monitoring per instance**: about 0.5 GiB each and an alert mailbox
  per customer.
- **A central Redis exporter**: it would hold every Redis password; one
  per instance needs 24 MiB.
