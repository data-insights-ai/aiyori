# 0004 Internal mutual TLS

## Decision

Every connection between services is TLS 1.3 with a client certificate
per workload from an internal CA: web → api; api, work, migrate →
PostgreSQL, Redis; `monitor` (Prometheus) → the internal port of api
and work, exporters, Alertmanager; exporters → their servers; api, work
→ `collector`.

- **Identity.** Certificates name the workload as common name, SPIFFE
  ID (`spiffe://aiyori/<name>`) and, for servers, DNS name. PostgreSQL
  maps the common name to one login. The api admits `ALLOWED_PEERS`;
  the internal port `monitor` and the role; exporters and Alertmanager
  `monitor` (`client_allowed_sans`). Redis's exporter and the collector
  admit any certificate of the CA, so their networks
  (`redis-metrics`, a NetworkPolicy on Kubernetes) limit who reaches
  them. Redis adds an ACL user per workload.
- **No database passwords.** `pg_hba.conf` accepts only `hostssl …
  cert`, and peer authentication for the superuser in the container.
- **Lifetime and revocation.** There is no revocation list: a leaf ends
  instead. Leaves last 30 days, renewed 10 days before by `certs-renew`,
  so a copied workload key is usable for 30 days at most; everything
  reloads without a restart. On Kubernetes cert-manager's durations
  apply.
- **CA rollover.** The CA lasts five years. `certs` checks that its key
  is its certificate's and refuses one that ended. 120 days before its
  end it creates the next CA, which every workload trusts as well; 60
  days before, the next one signs and every leaf is reissued; the old one
  stays trusted until it ends. Between the steps every workload renews
  and reloads at least once. `InternalCAExpiring` alerts 28 days before
  the end of a CA that did not roll over.
- **Issuer.** The `certs` role (`internal/pki`), without network. The
  CA key stays in its volume. On Kubernetes cert-manager issues the
  same files (ADR 0021).

## Alternatives

- **Plain TCP on private networks**: a compromised neighbour reads
  plaintext and shared passwords.
- **Unix sockets**: do not carry over to Kubernetes.
- **TLS with passwords**: rotation and storage for no gain.
- **A service mesh only**: sidecars for one server.
- **step-ca or SPIRE**: another service for nine certificates
  (`deploy/compose/certs.json`).
- **A revocation list or OCSP**: every server would have to fetch and
  check it; a short lifetime gives the same bound without a service.
- **Leaves of 90 days**: a copied key would stay usable for three months.
- **Replacing the CA by hand when it ends**: an outage every five years,
  for a step a program does safely.
