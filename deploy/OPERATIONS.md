# Operating a Compose host or a Kubernetes cluster

How to run Aiyori on one server with Docker Compose and, in the last
section, on Kubernetes. The design is in `docs/adr/0004-internal-mtls.md`,
`docs/adr/0021-kubernetes.md` and
[Security](../docs/explanation/security.md). A host runs the signed images
of a release and the `deploy/` of its bundle, without a git checkout; a
development machine runs images built with `make image`. A new host
starts with [Install Aiyori on a server](../docs/tutorials/install-on-a-server.md).

## Layout

All commands run from the directory that holds `deploy/`: where a
release's bundle was unpacked on a host, the repository on a development
machine. `COMPOSE` stands for

```sh
deploy/compose/compose
```

which runs `docker compose -f deploy/compose/compose.yaml` as the scripts
in `deploy/compose/` do (`compose.sh`): with `deploy/compose/.state`,
with the Traefik overlay when `deploy/compose/.env` names its network
("Behind a reverse proxy (Traefik)"), and with the checksums of the
files each service mounts, so an `up` recreates only a service whose
configuration changed. Never type `docker compose` itself: without the
checksums every `up` recreates PostgreSQL, Redis and the certificates'
services.

`deploy/compose/.state/secrets/` holds the host's secrets. `secrets.sh`
creates them and never prints them. Run `deploy/compose/secrets.sh` before
every deploy: it adds the secrets a new release needs and keeps the
existing ones. What each key protects is in
[Security, Secrets](../docs/explanation/security.md#secrets). Replacing a
key has these consequences:

| Key | After replacing it |
|---|---|
| `realtime_signing_key` | open realtime connections end; nothing else |
| `storage_encryption_key` | every stored file is unreadable |
| `integration_key` | every webhook's, slash command's, workflow's and invited shared channel's signing secret changes: rotate each workflow's signing secret and webhook URL (`rotateWorkflowSigningSecret`, `rotateWorkflowWebhookToken`), hand them to their receivers and connect those shared channels again. The legal hold export key changes too (docs/explanation/legal-holds.md): give counsel the new public key (`getHoldExportKey`) and keep the old one with the exports signed before |
| `secrets_kek`, the AI keys' pair (`ai_keys_private_key`, `ai_keys_public_key`) | rotate them as "Key-encryption keys" describes. A key replaced without it leaves what it sealed unreadable: sign-on client secrets, the GIF key, meeting apps' and connected shared channels' secrets, built-in connectors' and meeting feeds' tokens (`secrets_kek`); AI keys and remote connectors' tokens (the pair). Admins and owners enter them again |
| the audit log's keys | see "Audit log" |

The CA, the workload certificates, the data, the attachments and the
metrics are Docker volumes named `aiyori_*`.

Every Compose network has a fixed /24 subnet in `10.213.0.0/16`
(`compose.yaml`, `demo.yaml`), outside Docker's default address pools.
That range must not collide with a network of the host, a VPN or a route
to it. `hardening_test.go` keeps every subnet in it.

`deploy/compose/.env` (gitignored, read by Compose) holds the host's
settings and no secret: `PUBLIC_HOST`, `PUBLIC_TLS`, `PUBLIC_PORT`,
`SECURITY_CONTACT`, the memory limits, the release's images by digest
("Deploy a release"), the Traefik and tracing settings. Each is in
[Configuration, Compose host](../docs/reference/configuration.md#compose-host).
Set `API_GOMEMLIMIT`, `WORK_GOMEMLIMIT` and `WEB_GOMEMLIMIT` to about 85%
of the memory limit whenever that changes. The api's limit also holds
the files it reads for Drive: each PDF or Office file is read by a process of its own
(`aiyori extract-text`) of at most 128 MiB, two at a time, so up to
256 MiB beside the api's heap. Such a process is the kernel's first
choice when memory runs out, so the api goes on and only that file is
not read; a workspace that reads many large files gives `API_MEMORY`
256 MiB more (and `API_GOMEMLIMIT` 85% of the new limit).

Web's limit (`WEB_MEMORY`, 1.5 GiB) grows with the people online, not
with the workspace. Caddy holds each person's realtime WebSocket (two
TLS connections, 64 KiB of copy buffers, five goroutines) and, for each
response it is compressing, a stateless gzip encoder of about 40 KiB.
With gzip 1 and zstd an encoder took 490 to 630 KiB, and since about a
thousand people refetch at once after each message to all, the encoders
of one burst took more than 700 MiB and the kernel killed Caddy. Its
garbage collector lets the heap grow to twice what is live. A load test
(`make load`, soak with the 200,000 messages of `-history`) with 1,000
people online, each with a WebSocket and about two requests a second
over HTTP/2, used up to 800 MiB; with 256 MiB the kernel kills Caddy at 500 to
600 people and every connection drops at once. Give `WEB_MEMORY` about
512 MiB more per further 500 people online. On Kubernetes every web
replica has this limit and two CPUs (Caddy used 1.6 at 1,000 people)
and requests 1 GiB, so the scheduler keeps room for one replica to hold
everyone while another restarts.

## Sizing

A Compose host needs at least 8 CPUs and 8 GiB of memory for up to
1,000 people online: the load tests below ran 1,000 people online on an
8-CPU host, and the memory limits of the services that always run add
up to about 5.5 GiB at their defaults, which leaves the rest to the
system, Docker and PostgreSQL's page cache. More people online take more
of both (`WEB_MEMORY` above, `API_MAX_IN_FLIGHT` below); smaller hosts
were not measured. Every service has a CPU limit, so none takes the
host from the others; four of them are settings in
`deploy/compose/.env`: `POSTGRES_CPUS` (default 4), `API_CPUS` (4),
`WORK_CPUS` (2) and `WEB_CPUS` (2; Caddy used 1.6 at 1,000 people), the
rest a fraction of one. Docker refuses a limit above the host's CPUs, so
`deploy.sh start` refuses one before it starts anything; on a smaller
host lower the setting it names. The load tests above ran before these
limits; when `docker stats` shows the api or PostgreSQL at its limit on
a larger host, raise its setting.

Each api replica keeps two pools of PostgreSQL connections: one for
requests (`DATABASE_MAX_CONNS`, default 30) and 10 for the outbox relay,
which tells browsers of every change, so a relay never waits behind
requests. The work role keeps up to 25, and an operator's command
(`aiyori <command>`, `audit-prune`) a few while it runs. Together they
must stay below PostgreSQL's `max_connections` (100 unless set), less
the 3 it keeps for its superuser:

    replicas of api × (DATABASE_MAX_CONNS + 10) + replicas of work × 25 + 10 for commands

A Compose host uses 75 of 100. The production overlay's three api and
two work replicas need 180: set `max_connections` to 200 on its
PostgreSQL, or lower `DATABASE_MAX_CONNS` (Compose: in
`deploy/compose/.env`; Kubernetes: a patch of the api Deployment's
environment in the overlay).

The requests' pool needs the rate at which requests take a connection
times how long each holds it (Little's law), with room for bursts:
1,000 people online, each with about two requests a second, took 20,500
connections a second for 0.5 to 0.9 ms each, 11 to 18 at once. A larger
pool does not serve more: PostgreSQL runs as many queries at once as it
has cores, and the rest wait inside it instead of in the pool. Watch
`pgx_pool_acquire_wait_seconds_total` and `pgx_pool_acquired_conns` by
`pgx_instance` (`primary` the requests', `relay` the relay's); raise
`DATABASE_MAX_CONNS` when requests wait while PostgreSQL has cores to
spare.

Each api replica works on at most `API_MAX_IN_FLIGHT` ordinary requests
at once (default 512); as many more wait up to 0.5 s for a free slot, and
the rest get 503 with `Retry-After: 1`, so a replica past its capacity
refuses requests instead of piling them up until it runs out of memory.
A request takes its slot after the address rate limit, so a client over
its limit never waits for one, and once its whole body has arrived, so a
client that sends its body slowly holds none; a body that stalls for 5 s
or comes slower than `UPLOAD_MIN_RATE` is answered 408 without a slot.
All requests together hold at most 64 MiB of body (up to 256 KiB each)
before their slot, and more are refused with 503. That budget is shared
before anyone is signed in, so one client address (behind the trusted
proxies, IPv6 by its /64) holds at most 1 MiB of it, hundreds of
messages from one office; past that its next request gets 503, and it
takes at least 64 hosts to spend the whole budget. Operations that take
a larger body (skill files, transcriptions and the other `x-body-limit`
above 256 KiB) are not read ahead and take no slot; at most 64 of them
run at once per replica, the rest get 503 at once, so slow ones starve
only each other. Their body comes under the same deadline.
Uploads, downloads, streaming operations (`x-stream`) and the realtime
WebSocket do not count: they last minutes and would take the slots of
the short requests. Neither does the A2A call (`callAgentA2A`),
which waits up to 20 s for the model: the agents module lets at most 64
such calls wait at once, 8 per API key, and refuses more at once.
On an 8-CPU Compose host 1,000 people online, each
with about two requests a second, had up to 330 requests in flight in the
bursts of refetches after a message to everyone; 256 refused 4 to 6 % of
the requests, 512 at most 0.3 %. A ramp to 1,500 people kept the api
below 3,400 goroutines and refused about 1 % of the requests from 1,100
on, where without the limit it had piled up 5,600 goroutines at 1,100.
The refusals count against the availability objective (Monitoring). Watch
`bulkhead_in_flight{name="api_requests"}` and
`bulkhead_acquisitions_total{name="api_requests",outcome="full"}`; when
the api refuses while its CPU and PostgreSQL have room, raise the limit;
when they do not, add api replicas or cores.

## Start and stop

```sh
make dev-up      # secrets, images, start, wait until healthy
make dev-down    # stop, keep data
```

For a public host set `PUBLIC_HOST` (the DNS name) and `PUBLIC_TLS` (an
e-mail address for ACME) in the environment of `docker compose`. Publish
443 with `PUBLIC_PORT=443` and open TCP and UDP 443. Caddy proves the name
to the ACME CA only by TLS-ALPN-01 on port 443. No Compose host publishes
port 80. A host whose 443 belongs to Traefik runs behind it (below).
Set `SECURITY_CONTACT` too (`mailto:security@example.org` or an https URL):
web serves it in `/.well-known/security.txt`, so whoever finds a
vulnerability knows whom to tell.

The migrate role and then `rekey` (Key-encryption keys) run before the
api and the work role start.

A role or command that stops at once logs `application error`. Its
`error_message` says why in Aiyori's words, such as which setting is
missing or wrong; `error` and `error_chain` keep the rest redacted, as a
driver's or a provider's text may carry an address or a credential.
When the cause lies outside Aiyori (a refused connection, an unreadable
file), `error_message` names only the step that failed, such as `open
database (DATABASE_URL)`, or is missing; `error_chain` names the kind of
error.

A stop of the work role takes up to 45 seconds: it takes no new job, lets
the running ones finish for 30 seconds and cancels the rest, which
another replica, or the role after the deploy, runs again; an assistant's
answer cut off this way resumes. Kubernetes waits as long
(`terminationGracePeriodSeconds`).

## Behind a reverse proxy (Traefik)

A host whose ports 80 and 443 belong to a Traefik (v3.2 or later, Docker
provider) runs Aiyori behind it with the overlay
`deploy/compose/traefik.yaml`. `COMPOSE`, `deploy.sh`, `backup.sh` and
`restore-test.sh` add the overlay whenever `deploy/compose/.env` gives
`TRAEFIK_NETWORK` a value (`compose.sh`). A command without the overlay
publishes `PUBLIC_PORT` (443) itself, which Traefik holds, and takes web
off Traefik's network.
`deploy/compose/.env` names the host and Traefik:

```sh
PUBLIC_HOST=chat.example.org
PUBLIC_TLS=ops@example.org        # the ACME e-mail address, as on any public host
PUBLIC_PORT=443                   # Traefik's entrypoint: the public URL is https://chat.example.org
TRAEFIK_NETWORK=aiyori-traefik    # a network of Traefik and Aiyori alone
TRAEFIK_ADDRESS=172.30.0.5        # Traefik's IPv4 address on it, one address, no subnet
# TRAEFIK_ENTRYPOINT=websecure    # the entrypoint on 443 (default)
# TRAEFIK_ROUTER=aiyori           # the router's and service's name, if Traefik has one of that name
```

Create that network for Aiyori alone and attach Traefik to it (in
Traefik's own Compose file, as an external network with `ipv4_address`):

```sh
docker network create --subnet 172.30.0.0/29 aiyori-traefik
```

No other container may join it: Caddy believes a client address from
`TRAEFIK_ADDRESS` alone, and a container on the same network could take
that address. `deploy.sh start` refuses a network with any member but
Traefik and web. Traefik reaches other stacks over networks of their own.

web then publishes no port and joins `TRAEFIK_NETWORK`. Traefik passes
connections for `HostSNI(PUBLIC_HOST)` to web's port 8443 with TLS
untouched, so it holds no key.

- **Certificate.** Caddy gets its own by TLS-ALPN-01 through the
  passthrough. A Traefik resolver that uses `tlsChallenge` needs
  `allowACMEByPass: true` on its 443 entrypoint. A certificate that does
  not renew shows in `$COMPOSE logs web`.
- **Client addresses.** Caddy believes Traefik's PROXY protocol header
  only from `TRAEFIK_ADDRESS`. Read the address with:

  ```sh
  docker inspect -f '{{(index .NetworkSettings.Networks "aiyori-traefik").IPAddress}}' <traefik container>
  ```

  If Traefik gets another address, every connection fails until
  `TRAEFIK_ADDRESS` names it and web is recreated. Pin Traefik with
  `ipv4_address` on a network with an IPAM subnet.
- **HTTP/3** is not offered: UDP does not pass a TCP router.

After a deploy, `deploy/compose/deploy.sh smoke` calls the host by its
name, through Traefik, with the system's CAs, and waits for Traefik to
route to the new web container ("Deploy a release").

## Deploy a release

Versions follow semver (ADR 0033): a patch never breaks the public API
(REST, MCP tools, webhook and slash-command payloads, the A2A card,
shares federation). A release that does is a new minor in 0.x (0.1.x →
0.2.0), a new major from 1.0, and its notes list the breaking changes
under "API changes"; `dev/release.sh` refuses a version that does not
fit. The database schema stays expand-only in every release, so the
previous release still runs on it during a rolling deploy, except for a
contraction (`-- contract: vX.Y.Z`): then the release before stops first
and does not run on the new schema (below).

A release says what its upgrade needs in `deploy/upgrade.env`, part of
its signed bundle and read by both deploy scripts (ADR 0034): `FROM`,
the oldest release it upgrades from, and `STOP`, the last release whose
upgrade stops the api and the work role before the migrations. A host
records the release it runs in `deploy/compose/.state/release`; a host
without that record (deployed before it existed) counts as older than
any `STOP`.

**A new major version of PostgreSQL** (0.7.0: from 18 to 19) needs no step
of its own. `deploy.sh start` sees that the volume holds data of the major
before, stops the server, the api and the work role, and moves the data
with `pg_upgrade` (`deploy/compose/postgres/upgrade.sh`) before the new
server starts; each table must hold as many rows after as before. The disk
needs room for a second copy of the database: with less the release goes
back to the one before. A move that was cut off (the host lost power)
starts over with the next `deploy.sh release`. The data before stays in the `postgres` volume
(`18/docker` beside `19/docker`) until the next release, whose way back
is on the new version too, so that much disk stays in use. The settings of
`ALTER SYSTEM` go along. With a WAL archive the release takes a base backup
at the end, as the segments of the new server replay only onto one of its
own. A failure, or `deploy.sh rollback` by hand, removes the new data,
starts the server before on its own and restores the backup's database
into it ("Roll back"). It needs the image of the server before, and pulls
it when the host no longer has it.

When the host lost power, or its disk was full, while 0.6.2's own script
switched to 0.7.0, `.env` can name the new images while `deploy/` is still
the old one, and PostgreSQL refuses to start on the data of 18. Nothing is
lost: put the three `AIYORI_*IMAGE` lines of `images.env.previous`, in the
release's backup, back into `deploy/compose/.env`, run
`deploy/compose/deploy.sh rollback <dir>`, and then the release again.

Only the latest release gets fixes, security fixes included; a fix ships
as its next patch. Upgrade through every minor: from 0.2.x deploy the
latest 0.3.x, then 0.4.x; patches within a minor may be skipped. A
release is built and tested to upgrade from the minor before it, which
is also as far as a rollback goes (docs/explanation/api-compatibility.md, "Support").

A release starts with its section of `CHANGELOG.md`.
`make changelog VERSION=vX.Y.Z` writes it from the commits and the API
changes (oasdiff) since the last tag. A maintainer edits it so it names
every step a deploy needs and commits it as `chore(release): vX.Y.Z`.
The tag goes on that commit (`.claude/skills/release`).

The tag `vX.Y.Z` on `main`, or a pre-release's `vX.Y.Z-beta.N` or
`vX.Y.Z-rc.N` ("Pre-releases"), runs `.github/workflows/release.yml`. It
builds, scans and signs `ghcr.io/data-insights-ai/aiyori`,
`aiyori-web` and `aiyori-postgres`, and publishes a GitHub release with
their SBOMs, their vulnerability reports, `images.env` (the three
images by digest) and `deploy-vX.Y.Z.tar.gz` (the tag's `deploy/`). The
workflow signs `images.env` and the bundle keylessly and attests their
build provenance. It builds only a commit on which CI passed and
releases a version once; a host deploys the images by the digests in
`images.env`, never by their version tag.
A host trusts a release as a commit on protected `main`, built by the
release workflow from a `v*` tag (ADR 0028), not a person's key; whether
the git tag is signed does not matter to it.

That trust holds only while every change to `main` passes an admin of
the repository and nobody but an admin can create, move or delete a
`v*` tag. `main` takes a pull request with a code owner's review of its
last push (a push after an approval needs a new one) and the CI checks
of Go, the web app and the documentation site; the protection
is not enforced for admins, so admins (and their agents) push `main`
directly. Set both once per repository (an owner; the agents do not):

```sh
gh api -X POST repos/data-insights-ai/aiyori/rulesets --input - <<'JSON'
{"name": "release tags", "target": "tag", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
 "rules": [{"type": "creation"}, {"type": "update"}, {"type": "deletion"}],
 "bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}
JSON
gh api -X PUT repos/data-insights-ai/aiyori/branches/main/protection --input - <<'JSON'
{"required_status_checks": {"strict": false, "contexts": [
   "Go lint", "Go tests, generated code, licenses", "Web app types, lint, tests, build",
   "Documentation site"]},
 "enforce_admins": false,
 "required_pull_request_reviews": {"require_code_owner_reviews": true, "required_approving_review_count": 1,
   "require_last_push_approval": true},
 "restrictions": null, "allow_force_pushes": false, "allow_deletions": false}
JSON
```

Role 5 is Admin (GitHub's base repository roles; 2 is Maintain and 4
is Write, which get no bypass). The check names are the jobs of
`.github/workflows/ci.yml`. Rulesets and branch protection need a
public repository or a paid plan; on a private repository without one
both calls answer 403.

Run it on the host with `curl`, `jq` and cosign v3 or later installed.
The release workflow signs with cosign v3, which stores the images'
signatures as OCI referrers in Sigstore's bundle format; cosign 2, such
as Debian's package (2.5.0, which calls itself `devel`), finds none
there and answers "no signatures found", so `deploy.sh verify` refuses
any cosign that does not name a version v3 or later. Install the binary
of the sigstore release pinned here instead of the distribution's
package; its checksums come with this repository's signed `deploy/`
bundle, so a download changed on GitHub does not pass:

```sh
(
  set -eu
  version=v3.1.6
  case $(uname -m) in
  x86_64) arch=amd64 sum=318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6 ;;
  aarch64) arch=arm64 sum=bbb2ebc765f483cf9fac42da8763dddc2b55b350ee12ea0c44a520a6d6d52334 ;;
  *) echo "unsupported $(uname -m)" >&2; exit 1 ;;
  esac
  curl -fsSLO --proto =https --proto-redir =https \
    "https://github.com/sigstore/cosign/releases/download/$version/cosign-linux-$arch"
  echo "$sum  cosign-linux-$arch" | sha256sum -c -
  sudo install -m 0755 "cosign-linux-$arch" /usr/local/bin/cosign
  rm "cosign-linux-$arch"
)
cosign version   # GitVersion: v3.1.6
```

The host needs no git checkout, its `deploy/` comes from the release
bundles, and no GitHub account: it reads the public repository and
releases without one. Never sign in on a host with `gh auth login` or
an admin's token; whoever takes the host would hold it. Only if
GitHub's limit of 60 requests an hour for an address bites, export
`GH_TOKEN` as a fine-grained token with read-only access to public
repositories. A new host takes its first release with
`deploy/compose/deploy.sh install vX.Y.Z` instead, which does the same
without a backup and refuses a host that has secrets
([Install Aiyori on a server](../docs/tutorials/install-on-a-server.md)).

```sh
deploy/compose/deploy.sh release vX.Y.Z
```

It stops at the first failure and changes nothing before its checks
(`deploy.sh verify`) pass: GitHub's API names the tag's commit, and it is
on `main`; `images.env` and the bundle carry the release workflow's
certificate for a push of exactly this tag at exactly that commit in
this repository, checked before either is read, so a workflow changed
on another commit or a tag moved since does not pass; `images.env` holds
exactly the three images by digest (it is parsed, never run); and those
images and their SBOMs carry the same certificate.
Then it reads the bundle's `upgrade.env` (parsed, never run): a host
older than `FROM` is refused before anything changes; a host older than
`STOP` stops the api and the work role first, so nobody meets the errors
of a schema the running release cannot use. Such a release runs only
with `BACKUP_IDENTITY` naming the backup key's identity file, since its
rollback restores the encrypted backup ("Backup and restore"); remove
the file after it. Requests to the api fail until the new release is
up; a backup that fails starts them again. The
release a host runs is the one recorded in `.state/release`; a host
deployed before that record (0.2.0 and older) runs the one its api's
image names (`org.opencontainers.image.version`).
Then it takes a backup with `backup.sh` into `BACKUP_DIR` (default
`/var/backups/aiyori/<date>-before-<tag>`, with the time after it when
that exists, so a release that failed can be tried again the same day),
keeps the running images there as `images.env.previous`, the running `deploy/` as
`deploy.previous.tar.gz`, the running release as `release.previous` and,
after a stop, the mark `stopped`, unpacks the bundle's `deploy/`
over the host's (its `.state` and `.env` stay) so `compose.yaml` matches
the images, writes the new `images.env` into
`deploy/compose/.env` (its other lines stay), and starts: `secrets.sh`
for new secrets, PostgreSQL first so `init.sql` finds pgvector,
`init.sql` again for the logins, their timeouts and the extensions a
release adds, Redis again
when the ACL changed, then `up --wait` (certs, migrate, rekey, then api,
work and web). It runs `deploy.sh smoke`: the API's health, the
app page's Content-Security-Policy (it requires Trusted Types), the
documentation's Content-Security-Policy and `/docs/THIRD_PARTY_LICENSES`
at `https://PUBLIC_HOST:PUBLIC_PORT`, trusting Caddy's local CA while
`PUBLIC_TLS` is unset or `internal` and the system's CAs otherwise
(`SMOKE_URL` and `SMOKE_CA_FILE` override both). It first waits, up to
`SMOKE_TLS_WAIT` seconds (default 60; 300 for `deploy.sh install`),
while the handshake fails or the address presents a certificate those
CAs do not trust: behind Traefik, Traefik serves its own default
certificate until its Docker provider has seen the new web container
healthy, a few seconds after `up --wait` returns, and a new host has no
certificate until Let's Encrypt issued its first, which with a retry
can take minutes. Any other failure fails at once; no call skips the
certificate check. Once Prometheus has scraped every target after that,
it fails if one is down (`up == 0`, asked with `promtool` in the
Prometheus container, waiting up to `SMOKE_SCRAPE_WAIT` seconds, default
120): an exporter that restarts in a loop counts as started for
`up --wait`. An Alertmanager that is down fails a smoke test run by
hand; a release or rollback names it and goes on, since the app runs
and the mail setting it refuses is the host's. Both waits are whole seconds from 0 to 86400 without a
leading zero; `install`, `release` and `smoke` refuse any other value
before they change anything, and `rollback` warns and uses the default,
so the way back never stops on it. It ends with `deploy.sh audit`:
`audit-verify` against the head the last run kept in
`.state/audit-head`, keeping the new one ("Audit log"), and records the
release. Last it keeps one way back and no more
(`deploy.sh prune <backup>`). Of the backups before a release only the
one it just took stays, the rollback point: removed is every other
directory directly in `BACKUP_ROOT` named exactly
`<YYYY-MM-DD>-before-vX.Y.Z` or `<YYYY-MM-DD>-before-vX.Y.Z-<HHMMSS>`,
never a symlink or anything else there
(the daily backups go by `BACKUP_KEEP_DAYS`). At `BACKUP_COPY_TO` they
stay until they are older than `BACKUP_KEEP_DAYS`. A backup taken with `BACKUP_DIR` elsewhere is kept
as the rollback point, and every such backup in `BACKUP_ROOT` goes. Of
the images of Aiyori's repositories (those of `.env` and the backup's
`images.env.previous`) stay the running ones and every one a backup
before a release left in `BACKUP_ROOT` names in its
`images.env.previous`: a rollback starts those without pulling or
verifying them again. Images go by reference (`docker image rm` without
`-f`), never by `docker image prune`; one a container uses stays, and
an image that another repository also names keeps that name. The
repositories are matched across the whole Docker daemon, so it is one
Aiyori per Docker daemon: a second on the same daemon would lose its
images to the first one's release. A clean-up that fails is named on stderr and
fails nothing; the next release tries again. `make dev-up` runs the
same start (`deploy.sh start`).

**Without the release workflow** (it failed, or Actions cannot run),
nothing is signed and `deploy.sh release` refuses the version. A
maintainer can then run the release from images built for the host's
architecture, unverified, until the workflow runs and the signed
release is deployed over it. The steps are `release`'s, in its order,
by hand; `<root>` is the host's directory that holds `deploy/`:

1. Build the images and load them on the host, which changes nothing
   that runs:
   ```sh
   git checkout vX.Y.Z && make image ARCH=amd64 VERSION=vX.Y.Z   # :vX.Y.Z; :dev only on an amd64 machine
   docker save aiyori:vX.Y.Z aiyori-web:vX.Y.Z aiyori-postgres:vX.Y.Z | gzip | ssh <host> 'gunzip | docker load'
   ```
2. Check the release's `deploy/upgrade.env` (`git show vX.Y.Z:deploy/upgrade.env`):
   the host's `.state/release` is at least its `FROM`. When it is older
   than its `STOP`, or the host has no `.state/release`, stop the api
   and the work role (`deploy/compose/compose stop api work`) before
   the backup; a failure then restores the backup's database, so have
   the age identity at hand and, after the backup, check that it
   restores (`BACKUP_IDENTITY=<file>`, "Backup and restore"). If it
   does not, start the two roles again and stop there.
   On the host, in `<root>`: `deploy/compose/backup.sh <dir>`, then
   keep what "Roll back" reads: the image lines of
   `deploy/compose/.env` in `<dir>/images.env.previous`,
   `tar -czf <dir>/deploy.previous.tar.gz --exclude .state --exclude .env deploy`,
   the running release in `<dir>/release.previous`, and after a stop an
   empty `<dir>/stopped`.
3. Unpack the bundle (`git -c tar.umask=022 archive vX.Y.Z deploy | ssh <host> 'tar -x -C <root>'`),
   point `AIYORI_IMAGE`, `AIYORI_WEB_IMAGE` and `AIYORI_POSTGRES_IMAGE`
   in `deploy/compose/.env` at the `:vX.Y.Z` tags, and run
   `deploy/compose/deploy.sh start`, then `deploy.sh smoke` and
   `deploy.sh audit`; only when all pass, write `vX.Y.Z` into
   `.state/release`. Nothing here rolls back by itself: when one fails,
   run `deploy/compose/deploy.sh rollback <dir>` ("Roll back").

When a step after the backup fails, or a signal stops the script (the
SSH session drops, Ctrl-C, a shutdown), it rolls back by itself
("Roll back") and exits non-zero; the host then runs the release before.
Once nobody can read its output any more, it goes to
`deploy/compose/.state/release.log`. A script that could not even do that
(the host lost power, or the `deploy.sh` of 0.5.0 or older was stopped)
leaves a release unfinished: `.state/release` still names the one
before, `.env` or `deploy/` the new one. Run `deploy.sh release` again: it finds
the unfinished one, takes no second backup and goes on, with the first
one's backup as the way back. When that fails too and the release
stopped the roles, it does not restore the backup by itself, since
people may have worked since; it names the `deploy.sh rollback` that
does.
The script prints no secret: it compares the ACL file by `cksum`.

## Pre-releases

A pre-release tries a version on our own instance before it is
released. It has one of two forms (N from 1, no other pre-release form):

- a beta `vX.Y.Z-beta.N` while the version's features still land;
- a release candidate `vX.Y.Z-rc.N` once the version is complete: a
  candidate promises that nothing is added before the release but
  fixes.

A version takes its betas first and no beta after its first candidate.
Each is cut from merged `main` like the release and built, scanned and
signed by the same workflow, so a host verifies it with the same pins,
the certificate naming `refs/tags/vX.Y.Z-beta.N` or
`refs/tags/vX.Y.Z-rc.N`. What differs from a release:

- `dev/release.sh` checks it as its release `vX.Y.Z` against the last
  release, never against a pre-release: the API (a pre-release of a
  patch may not break, one of a new minor may), `FROM`, `STOP` and
  `CLUSTER`, which name the release `vX.Y.Z`, never a pre-release.
- It writes no section of `CHANGELOG.md`. Its notes, from the same
  commits, go into its annotated tag and become the text of its GitHub
  release, a pre-release that is never "latest": the install tutorial's
  `releases/latest` does not find it.
- It is tagged on `main`'s head as it is, without a release commit, and
  comes before its release and after its pre-releases tagged before;
  `dev/release.sh` refuses a beta once a candidate of the same version
  is tagged. A hotfix is never a pre-release.
- Only a Compose host takes it; Kubernetes takes releases only.
- It gets no fixes: a fix ships in the next pre-release or the release.

Releases order by semver: v0.5.0 < v0.6.0-beta.1 < v0.6.0-beta.2 <
v0.6.0-rc.1 < v0.6.0-rc.2 < v0.6.0. A host records the pre-release it
runs in `.state/release` and counts as older than its release, so a
`STOP=vX.Y.Z` stops the api and the work role again for each later
pre-release and for the release (with `BACKUP_IDENTITY`, as above), and
`FROM=vX.Y.Z` refuses a host still on a pre-release of that release.

Deploy, replace and roll back a pre-release as a release:

```sh
deploy/compose/deploy.sh release v0.6.0-beta.1   # the first beta
deploy/compose/deploy.sh release v0.6.0-beta.2   # the next one replaces it
deploy/compose/deploy.sh release v0.6.0-rc.1     # complete: the first candidate
deploy/compose/deploy.sh release v0.6.0          # the release replaces the last one
```

A failure rolls back to what ran before, as for any release, and
`deploy.sh rollback <backup>` goes back by hand ("Roll back"). Backups
taken before a pre-release (`<date>-before-vX.Y.Z-beta.N`,
`<date>-before-vX.Y.Z-rc.N`) are pruned like those before a release.

A host runs `release` with the `deploy.sh` of the release it runs. One
from before betas (0.4.x, and the candidates of 0.5.0 tagged before it)
refuses `vX.Y.Z-beta.N` with its usage, so betas start with 0.6.0, once
the host runs v0.5.0.

## Roll back

Migrations are expand-only from the baseline on, and `migrate` lets a
release start on a schema a later one migrated. So going back is putting
back the `deploy/` and the images that ran before, which
`deploy.sh release` kept in its backup, and starting again. A release
that stopped the one before (the backup holds `stopped`) contracted the
schema or re-wrapped the stored secrets (`rekey`), which the release
before cannot use: then the rollback restores the backup's database
first, as "Backup and restore" does, with the backup's secrets where the
host's differ (the host's kept in `.state/secrets.replaced-<time>`,
the stack taken down and started on them) and the audit head kept when
the backup was taken (the newer one stays in
`.state/audit-head.replaced-<time>`), and what happened since the
backup is lost. It ends with `deploy.sh audit`; a chain that does not
verify is named and pages (`AuditVerifyFailing`), but the release put
back runs. The rollback does not verify the images again: they were checked
when they were deployed, and the release kept them on the host. A
rollback that passed its smoke test removes no backup: which way back
the release now running keeps, and whether the operator went back
further on purpose, is not its to decide. Of the images it removes
those no backup before a release in `BACKUP_ROOT` names and nothing
runs, which after a failed release are that release's. A failed
`deploy.sh release` runs it by itself; by hand:

```sh
deploy/compose/deploy.sh rollback "$BACKUP_DIR"
```

A release before 0.6 knows no documents, so where a retention period is
set its hourly sweep removes the message of a document created longer
ago than the period, with its thread, as any other message, however new
the text is. The text stays, but the document opens for nobody. So stay
on 0.5.x no longer than you have to: after the next upgrade a channel's
document comes back, under a new message, once someone who may post
there opens it; any other stays closed until retention removes it.

Back on 0.5.0 or older, whose `deploy.sh` takes only one backup of a
release a day, the rollback adds the time to the name of the backup it
used and prints it, so the release can be tried again the same day.

A release before 0.5 knows no anonymous poll (docs/explanation/documents-and-polls.md): it shows one
as a form, which stores each vote as an answer with its voter. So when
the `deploy/` going back names no `close-anonymous-polls`, the rollback
first stops the api and the work role, so nobody makes or votes on a
poll meanwhile, then runs `aiyori close-anonymous-polls` with the failed
release's image, for at most 10 minutes, before the images switch: it
closes every open anonymous poll as its time had come, sealed and its
voters audited, and prints how many. The release before starts the api
and the work role again. A database the rollback restores holds none of
the failed release's. It reads `SECRETS_KEK` as the api does, since
closing derives each poll's voters from the keys of their votes. A
closing that fails is reported, its container
(`aiyori-close-anonymous-polls-<pid>`) removed, and never stops the
rollback; the release before then shows the open polls as forms, which
their sender or a channel owner closes.

From 0.5.0 on, the api copies every incoming and outgoing webhook,
registered slash command, event rule and recurring task into a workflow
by itself (ADR 0037): at
start and every 10 minutes, so nothing waits on the operator. It logs `workflows
copies` with how many it copied, and at error one it could not copy,
which the next round tries again. A source is marked copied in the
transaction that stores its workflow, so the two never both fire, and
the upgrade to 0.5.0 stops the api and the work role of 0.4.9 before the
migrations (`STOP=v0.5.0`): an old replica beside a new one would fire
and change what is copied. A paused event rule is copied paused
(`pausedReason` `sourcePaused`).
The tools that post to Aiyori or receive from it notice nothing: URLs,
tokens, signatures, payloads and answers stay as before. The operations
that managed webhooks, slash commands, event rules and recurring tasks
are gone in 0.5.0; their clients call the workflow operations instead
(`CHANGELOG.md`, 0.5.0, Breaking). An integration's account keeps no key: the keys
an admin issued it are revoked. The audit log names each copy as
`workflow.created` by no one, with its source (`incoming`, `outgoing`,
`command`, `eventRule`, `recurringTask`), and each key the copy revoked
as `api_key.revoked` by no one (reason `adoptedForWorkflow`). A
recurring task copied paused for its person to check (`review`) tells
them and waits in their Waiting for you list. Since the upgrade stopped
the release before, `deploy.sh rollback` restores the backup taken
before the migrations: the webhooks, commands, rules and tasks are as
they were before the upgrade, their keys included, and everything
written since the backup is lost. Upgrading again copies them again.
While a copy and its source share a database, the source follows its
copy (paused, resumed or deleted as its workflow is), so a release
before started on that database without its restore fires nothing that
the workflow no longer would.

A backup taken before signed bundles holds only `images.env.previous`.
A plain `git checkout` refuses over the `deploy/` a bundle changed, so
write that release's `deploy/` from its tag, which leaves the untracked
`.state` and `.env` alone, then put those lines into
`deploy/compose/.env` in place of the newer ones and start:

```sh
git fetch --tags origin
git archive refs/tags/vX.Y.W deploy | tar -x -C "$(git rev-parse --show-toplevel)"
grep -vE '^(AIYORI_IMAGE|AIYORI_WEB_IMAGE|AIYORI_POSTGRES_IMAGE)=' deploy/compose/.env >deploy/compose/.env.new
cat "$BACKUP_DIR/images.env.previous" >>deploy/compose/.env.new
mv deploy/compose/.env.new deploy/compose/.env
deploy/compose/deploy.sh start
deploy/compose/deploy.sh smoke
```

The same steps roll back a host that ran images loaded with
`docker load` or built on it: their lines in `images.env.previous` name
no `@sha256:` digest, so `deploy.sh rollback`, and with it a failed
release's own rollback, refuses them. When the backup holds
`deploy.previous.tar.gz`, unpack that over the host's root
(`tar -xzf "$BACKUP_DIR/deploy.previous.tar.gz" -C <root>`) in place of
`git archive`; when it holds `stopped`, restore its database first
("Backup and restore").

Secrets the newer release added stay unused. A release whose notes name
a step that cannot be undone (a storage format) cannot be rolled back
this way: restore the backup taken before its deploy.

## The first admin

Accounts come only from invitations. The first one comes from the host:

```sh
$COMPOSE run --rm --no-deps -T api invite -email admin@example.org -role admin
```

It prints a one-time link, valid 24 hours, to send to that person. The
link is not logged; the invitation is audited as the operator's. Anyone
who can run this can create an admin. Later invitations come from admins
in the app. With `FIRST_ADMIN_EMAIL` in `deploy/compose/.env`,
`deploy.sh install` runs it as `invite -once`, which invites only while
the workspace has no enabled admin, and prints the link. A Kubernetes
instance does the same with a Job ("Many instances on one platform").

- A person who lost every passkey gets a new invitation for the same
  address with the account's current role (`-role admin` for an admin,
  `-role compliance` for a compliance account, `-role guest` for a guest,
  whose end and channels stay as they are). It adds a passkey and
  changes no role. Admins recover in the app, by a link mailed to the
  account, only a member who joined through a mailed invitation; every
  other account (an admin's, a compliance account, a guest's, an
  import's, one from a handed-over link or a sign-on, one an identity
  provider manages or whose address it changed), and every account on a
  server without `SMTP_HOST`, only this way. Send the link to the person's own
  address.
- An identity provider that provisions over SCIM and sends a new
  `externalId` for a member (a move to another provider or tenant)
  ends that member's sessions and API keys, audited as
  `scim.user_relinked`; for an admin or a compliance account it is
  refused (409) until an admin hands the account over again under the
  new id (Administration → Provisioning (SCIM), "Hand over an existing
  account").
- A disabled account cannot be invited; an admin enables it first.
- When no admin can sign in, invite a new admin with a new address. That
  admin enables the others.
- Under "SSO only" the operator's invitation registers a passkey only for
  an emergency account. Invite its address with `-role admin` when it lost
  its passkeys.

## Import a Mattermost export on the host

An admin uploads a Mattermost bulk export in the browser up to
`IMPORT_MAX_ARCHIVE_MB` (2 GiB by default). The operator hands over a
larger export, up to 8 GiB, on the host. Every other import bound holds as
for an upload.

1. Create the export in the Mattermost container (`mattermost` below).
   `mmctl --local` needs local mode
   (`MM_SERVICESETTINGS_ENABLELOCALMODE=true` or
   `ServiceSettings.EnableLocalMode`). Files come along unless
   `--no-attachments` is given.

   ```sh
   docker exec mattermost mmctl --local export create --include-archived-channels --include-profile-pictures
   docker exec mattermost mmctl --local export job list   # until the job succeeded
   docker exec mattermost mmctl --local export list       # its zip: <job id>_export.zip
   ```

2. Move the zip from `export/` of Mattermost's data volume into a
   directory that the api's user (uid 65532) reads:

   ```sh
   install -d -m 700 -o 65532 -g 65532 /srv/aiyori-import
   mv <mattermost data>/export/<job id>_export.zip /srv/aiyori-import/
   chown 65532:65532 /srv/aiyori-import/<job id>_export.zip
   chmod 400 /srv/aiyori-import/<job id>_export.zip
   ```

3. Check that the attachments volume (with `STORAGE=s3`, the bucket) has
   room. During the import it holds the archive, the inflated JSONL file
   (at most 4 GiB) and the attachments: about 20 GiB for an 8 GiB export.

   ```sh
   df -h "$(docker volume inspect -f '{{ .Mountpoint }}' aiyori_attachments)"
   ```

   Then store it as a new import, with the directory mounted read-only:

   ```sh
   $COMPOSE run --rm --no-deps -T -v /srv/aiyori-import:/import:ro api import-archive /import/<job id>_export.zip
   ```

   It stores the archive encrypted, as an upload does, and prints the
   import's id and page. It refuses while another import holds an
   archive; an admin finishes or deletes that one first. For a file it
   cannot read it names the owner and mode it needs.

4. Once it printed the id, delete the file and the directory
   (`rm -r /srv/aiyori-import`).

5. An admin continues under **Administration → Import from Mattermost**:
   waits for **Ready**, picks the team and the bots, maps the people and
   starts the import.

## Certificates and their rotation

- `certs` issues every missing certificate before the other services
  start. `certs-renew` checks every 12 hours and renews certificates 10
  days before they end (30-day lifetime). There is no revocation list:
  a certificate ends instead.
- The CA rolls over by itself (ADR 0004): 120 days before its end
  `certs-renew` creates the next CA in the `aiyori_ca` volume
  (`next.crt`, `next.key`) and every workload's `ca.crt` trusts both; 60
  days before, the next one signs, every certificate is reissued, and the
  old one stays as `previous.crt` until it ends. The services read the
  new `ca.crt` without a restart. Nothing to do; keep `certs-renew`
  running. `InternalCAExpiring` says when it did not.
- Every service reloads a renewed certificate without a restart: the api
  and the work role at once, PostgreSQL, Redis and Caddy within a minute
  (`reload-on-renewal.sh`), Prometheus when the file changes.
- A new workload: add it to `deploy/compose/certs.json`; `certs` issues
  its certificate on the next start.
- **A workload key may have been copied:** its certificate stays valid
  for up to 30 days. Replace the CA when that is too long.
- **Replace the CA** when a workload key or the CA key may have leaked,
  or when `certs` refuses it (ended, or its key not its certificate's). Every workload gets a certificate of
  the new CA. The service is down for the time of a start.

  ```sh
  $COMPOSE down
  # not aiyori_caddy-*: Caddy's public certificates stay
  docker volume rm aiyori_ca $(docker volume ls -q --filter name=aiyori_certs-)
  $COMPOSE up -d --wait
  ```

  Then run the checks of "Verify the isolation".

## Verify the isolation

These must fail; each line names the expected error. They are the live
counterpart of `deploy/compose/hardening_test.go`.

```sh
# no client certificate: "connection requires a valid client certificate"
$COMPOSE run --rm --no-deps -T --entrypoint psql postgres \
  "host=postgres dbname=aiyori user=aiyori_app sslmode=verify-full sslrootcert=/run/certs/ca.crt" -c 'select 1'

# plaintext: "no pg_hba.conf entry … no encryption"
$COMPOSE run --rm --no-deps -T --entrypoint psql postgres \
  "host=postgres dbname=aiyori user=aiyori_app sslmode=disable" -c 'select 1'

# another workload's certificate for the app login: "certificate authentication failed"
$COMPOSE run --rm --no-deps -T -v aiyori_certs-migrate:/m:ro --user 65532:65532 --entrypoint psql postgres \
  "host=postgres dbname=aiyori user=aiyori_app sslmode=verify-full sslrootcert=/m/ca.crt sslcert=/m/tls.crt sslkey=/m/tls.key" -c 'select 1'

# Redis without client certificate: "Server closed the connection"
$COMPOSE run --rm --no-deps -T --entrypoint redis-cli redis --tls -h redis --cacert /run/certs/ca.crt PING
```

This must succeed, as `aiyori_app` over TLS 1.3 with `/CN=api`:

```sh
$COMPOSE run --rm --no-deps -T -v aiyori_certs-api:/a:ro --user 65532:65532 --entrypoint psql postgres \
  "host=postgres dbname=aiyori user=aiyori_app sslmode=verify-full sslrootcert=/a/ca.crt sslcert=/a/tls.crt sslkey=/a/tls.key" \
  -Atc 'select current_user, s.version, s.client_dn from pg_stat_ssl s where s.pid = pg_backend_pid()'
```

## Backup and restore

**Targets.** The defaults are an RPO of 24 hours (one backup a day) and
an RTO of 4 hours. An operator sets the targets the host needs.

**What.** A restore needs three things from about the same time:

1. the database, with the audit log, accounts and everything but files;
2. the attachments: the `aiyori_attachments` volume (ciphertext), or,
   with `STORAGE=s3`, the bucket, whose versioning or replication is its
   backup;
3. the secrets in `deploy/compose/.state/secrets/`, above all
   `storage_encryption_key`, `secrets_kek`, `ai_keys_private_key`, their
   older keys, `audit_chain_key`, `audit_chain_keys_older` and
   `vapid_private_key`.

`backup.sh` writes all three into each backup, encrypted to the backup
key, so each backup holds exactly the keys its own data was sealed with,
retired ones included, and needs no copy after `secrets.sh` added a
secret or after a rotation. What to keep apart from the backups is the
backup key's identity file alone: whoever holds it reads the whole
database anyway, and whoever controls the host reads the secrets there.
A copy of the secrets in a password manager or secret store remains
optional. Backups taken by 0.3.0 and before hold no secrets: keep the
copy made for them until the last of them expires. The CA and the certificates
need no backup; a restored host issues new ones.

**Backup key.** Backups are encrypted with [age](https://age-encryption.org)
to the operator's public key; the host holds only that key and cannot
read its own backups. Install `age` on the host (`apt install age`),
make the key pair on another machine and keep the identity file there,
in a password manager or with a second copy in escrow, never on the host
or beside the backups; without it no backup restores:

```sh
age-keygen -o aiyori-backup.key        # on the operator's machine; prints the public key
echo age1...   >deploy/compose/.state/backup-recipients.txt   # on the host: the public key it printed
```

Several lines are several keys, any of which decrypts (a second
operator, a key in escrow). `BACKUP_RECIPIENTS` names another file.
Without it `backup.sh`, and so `deploy.sh release`, refuses.
`BACKUP_UNENCRYPTED=yes` takes the backup in plaintext; it is unsafe as
soon as a copy leaves the host, since the dump holds every account and
the audit log, and fits only a test host. Such a backup leaves the
secrets out rather than write them in plaintext; keep them apart.

**Backup.** `deploy/compose/backup.sh` writes a new directory with the
database (`pg_dump`, one consistent snapshot) as `database.dump.age`,
the attachments volume as `attachments.tar.gz.age`, `.state/secrets/` as
`secrets.tar.gz.age` (streamed from `tar` into `age`, never in plaintext
on the disk), the migration versions of the dump (`versions.txt`), the
release the host runs (`release`), the head of the audit chain verified
last (`audit-head`), the schedule's settings (`schedule.env`), which are
no secrets, and `SHA256SUMS` over these files
as they lie on the disk, so a copy is checked without the key. A backup
that fails or is stopped removes its directory.
`deploy.sh release` takes one before every deploy and keeps only the
newest ("Deploy a release").

**The schedule.** `deploy.sh install` and `deploy.sh release` install the
host's schedule (`deploy/compose/schedule.sh`); `deploy.sh schedule`
installs it again after a change to its settings. It runs, from the
`deploy/` it was installed from:

- daily, the backup: `backup.sh` into `BACKUP_ROOT/<date>` (default
  `/var/backups/aiyori`), then `rsync -a` of `BACKUP_ROOT` to
  `BACKUP_COPY_TO` when set (an rsync destination such as
  `backup-host:aiyori/`, a directory for this host's backups alone),
  then the removal of the backups older than
  `BACKUP_KEEP_DAYS` (default 14), in `BACKUP_ROOT`, at `BACKUP_COPY_TO`
  and at `WAL_ARCHIVE_TO` ("A smaller
  RPO"), so erased personal data leaves the backups within that time.
  The copy loses a backup only by its age, never because `BACKUP_ROOT`
  lacks it: a host just restored has one backup, the copy all the
  others. Removing them there needs rsync 3.1 or later on both ends, not
  openrsync.
  An operator who chooses another period
  states it in the privacy information. A copy that fails still prunes
  the rest, fails the run and is recorded (`BackupCopyFailing`), as is
  a prune of the copy that fails. The copy runs as
  the user the schedule runs as, with that user's SSH key and
  `known_hosts`: root with systemd timers, otherwise the operator;
- monthly, on the first, `deploy.sh audit` ("Audit log");
- with `WAL_ARCHIVE_TO` set, the WAL archive every 5 minutes and its
  weekly base backup ("A smaller RPO" below).

Where `deploy.sh` runs as root on a host with systemd, these are the
timers `aiyori-backup`, `aiyori-audit` (and `aiyori-wal`,
`aiyori-base`) in `/etc/systemd/system`, root's, with `Persistent=true`
(a run missed while the host was off follows at boot) and up to 30
minutes of delay per host; their output is in the journal. Otherwise
they are a block between `# BEGIN aiyori schedule` and
`# END aiyori schedule` in the crontab of the operator who runs Compose,
logged to syslog under the tags `aiyori-backup` and so on. Each run
replaces the schedule, never adds a second; a rollback keeps it.

As root, when it installs and before each run, it refuses a `deploy/`
with a symlink or with any directory or file that is not root's or
that group or others may write, or such a directory above it (one with
the sticky bit aside), since root would run or read what another user
changes. An entry its group may write passes only when it is root:root,
as bundles up to 0.4.3 unpacked (0664 and 0775); `deploy.sh` takes that
bit away when it unpacks a release. The schedule never repairs a tree:
any other loose entry is named and refused; check it against the
release (`deploy.sh verify`, or `deploy.sh release` with the running
release) and make it root:root without write for others. It checks
and names the physical path: a host reached through a symlink is
checked, and scheduled, where its files really lie. `BACKUP_ROOT` (and
`BACKUP_ROOT-wal`) is a directory of its own: the daily run removes old
backups there (entries named by a date, and `base-*`), so a symlink, a
system directory, a home directory or the host's own tree is refused,
and as root it and the directories above it are held to the same rule
as `deploy/`.

```sh
systemctl list-timers 'aiyori-*'        # systemd: the next and the last run
journalctl -u aiyori-backup              # systemd: the output of the runs
crontab -l                               # cron: the block
journalctl -t aiyori-backup              # cron: the output (or grep aiyori-backup /var/log/syslog)
```

`BACKUP_TIME` in `deploy/compose/.env` (`HH:MM`, default `03:15`) sets
the daily time; then run `deploy/compose/deploy.sh schedule`. A backup
and a deploy never overlap: `deploy.sh install`, `release`, `rollback`,
`restore`, `start` and `audit`, `backup.sh`, and the scheduled backup, audit and
base backup take the lock `.state/lock` (`flock`), and the later one
waits up to two hours (`AIYORI_LOCK_WAIT` seconds). The WAL run takes
none: it only moves finished segments.

A line in the crontab that the instructions up to 0.4.3 had the operator
add is replaced when it has exactly the documented shape and runs this
host's `deploy/` (by its absolute path, its `cd <dir> &&`, or the home
directory cron starts it in): the daily
`deploy/compose/backup.sh /var/backups/aiyori/$(date +\%F)` with its
documented `rsync -a --delete` and `find … -mtime +N` parts (each
optional, a `BACKUP_UNENCRYPTED=yes` or `BACKUP_RECIPIENTS=<file>`
before it allowed), a `deploy/compose/deploy.sh audit`, and, when the
schedule runs the WAL archive, the two WAL lines; each with its
documented comment. This covers the crontab of the user who runs
`deploy.sh` and, under `sudo`, the one of the user who called it. What
the line named goes into `.env` unless `.env` sets it: `BACKUP_COPY_TO`,
`BACKUP_KEEP_DAYS`, `WAL_ARCHIVE_TO`, `BACKUP_UNENCRYPTED` (an
operator's own explicit choice; `backup.sh` warns on every run) and
`BACKUP_RECIPIENTS`. Any other line that runs `backup.sh` (another
rsync, an `ssh -p` option, wrapped in `nice`, `flock`, `timeout` or
`bash -c`, or relative) stays, unless it clearly runs another
instance's (a directory that holds its own `deploy/compose/backup.sh`):
the schedule then leaves the daily backup to it, installs only the rest, and
`deploy.sh` names the line. Remove it and run `deploy.sh schedule` to
have the schedule take over, with its copy in `BACKUP_COPY_TO`. Lines of
another host's or another instance's `deploy/` stay as they are. A
crontab that cannot be read stops the install before anything is
written.

Each complete backup records its time in `.state/metrics/backup.prom`,
which `node-exporter` reads; a failed one leaves the last good time.
`BackupTooOld` (Monitoring) fires when it is older than
`BACKUP_MAX_AGE_HOURS` (`.env`, default 26: the daily run and two hours
of slack). A host that backs up less often raises it. The schedule
records when it was first installed (`.state/metrics/schedule.prom`):
a host that has recorded no backup by `BACKUP_MAX_AGE_HOURS` after that
fires as well, while a new host stays quiet for that long. A host that
runs a release without a schedule at all fires `BackupNotScheduled`.
`q 'time() - aiyori_backup_last_success_timestamp_seconds'` (Monitoring)
shows the age. `BackupCopyFailing` watches the copy to
`BACKUP_COPY_TO` (`.state/metrics/backup-copy.prom`), `WALArchivePruneFailing`
the prune of `WAL_ARCHIVE_TO` (`.state/metrics/wal-prune.prom`); what the
copy holds on the other side is the operator's to watch.

**Restore test**, monthly and after every change to the backup. It
restores the database into a throwaway PostgreSQL, compares the migration
versions and reads the attachments archive and the secrets to their
end, printing how many secrets it holds, never one of them. The stack
keeps running.

```sh
BACKUP_IDENTITY=/path/to/aiyori-backup.key deploy/compose/restore-test.sh /var/backups/aiyori/2026-11-27
```

Run it where the identity is: on the host only for the test, the file
removed after it, or on another machine with Docker, the bundle and a
copy of the backup.

It ends with `… restores` and status 0. Keep its output with the date in
the operator's notes. A failed test is an incident.

**A smaller RPO: WAL archiving.** The daily dump loses up to a day. A
host that may lose at most minutes archives PostgreSQL's write-ahead log
as well and keeps a weekly base backup; a restore replays the log up to
the last archived segment (point-in-time recovery). The archive lies in
the `postgres` volume; every 5 minutes the schedule (`aiyori-wal`)
reads the segments older than a minute out of it (`cp` may still write
a newer one), encrypts each to the backup key, removes it from the
volume and moves it to `WAL_ARCHIVE_TO` (through
`BACKUP_ROOT-wal`, default `/var/backups/aiyori-wal`); the RPO is
`archive_timeout` plus those 5 minutes. Weekly, on Sunday, it takes a
base backup the segments replay onto (`aiyori-base`) into
`BACKUP_ROOT/base-<date>.tar.gz.age`, which the daily run copies and
prunes with the backups, and beside it `base-<date>.wal`, the segment
that was current when the backup began and that time; the two go
together. The daily run, and the weekly one after its base backup,
prune `WAL_ARCHIVE_TO` as well, so erased personal data leaves the
archive with the backups: every file of a segment shipped there
(`<segment>.age`, also `.partial` and a backup's `.backup` history)
goes once it is older than `BACKUP_KEEP_DAYS`, except the files of the
segments a restore needs: from that segment of the oldest base backup
not older than `BACKUP_KEEP_DAYS` on, shipped since an hour before the
earliest such backup began. These outlive `BACKUP_KEEP_DAYS` by at most
that hour and the backup's duration, and hold nothing that backup does
not. The files of earlier segments go at once, and so do those of later
names shipped before: after a restore into a new data directory, whose
segment numbers start again, the old database's segments go as well.
While a base backup kept has no `base-<date>.wal` (one taken before
0.4.5), or none is kept, age alone decides. A timeline's `.history`
file stays (a restore needs it; it holds no data), and so does any file
that is not a segment's, as the destination may hold others.
`rsync --list-only` lists the destination and
`rsync --files-from --delete-missing-args` from an empty directory
removes exactly the files named (rsync 3.1 or later on both ends, not
openrsync), so a remote destination needs nothing but rsync, as the
copy does. A prune that fails fails the run and is recorded
(`WALArchivePruneFailing`). On a host whose daily backup a hand-made
crontab line keeps, only the weekly run prunes the archive, so it keeps
files up to a week longer, and by `BACKUP_KEEP_DAYS` in `.env`, not by
the days the line keeps: with fewer, segments outlive what the privacy
information states, with more, the older base backups lose theirs.
Remove the line and run `deploy/compose/deploy.sh schedule` to have the
schedule take over, or set `BACKUP_KEEP_DAYS` to the line's days.
Without `WAL_ARCHIVE_TO` nothing prunes the archive any more: who turns
WAL archiving off (`archive_mode = off`, then the setting out of
`.env` and `deploy.sh schedule`) deletes what lies at the destination
and in `BACKUP_ROOT-wal`.
Turn it on once (the restart of `postgres` stops the stack for
seconds), with the destination in `deploy/compose/.env`:

```sh
echo 'WAL_ARCHIVE_TO=backup-host:aiyori-wal/' >>deploy/compose/.env
$COMPOSE exec -T postgres sh -c 'mkdir -p /var/lib/postgresql/wal-archive'
$COMPOSE exec -T postgres psql -U postgres -c "ALTER SYSTEM SET archive_mode = on" \
  -c "ALTER SYSTEM SET archive_timeout = '60s'" \
  -c "ALTER SYSTEM SET archive_command = 'test ! -f /var/lib/postgresql/wal-archive/%f && cp %p /var/lib/postgresql/wal-archive/%f'"
$COMPOSE restart postgres
$COMPOSE exec -T postgres psql -U postgres -Atc "SELECT archived_count, failed_count FROM pg_stat_archiver"
deploy/compose/deploy.sh schedule
```

`pg_basebackup` connects over the container's socket as `postgres`
(`pg_hba.conf`: `local replication postgres peer`). `ALTER SYSTEM`
writes `postgresql.auto.conf` in the data directory, so a deploy keeps
the setting. An archive that stopped fires `WALArchiveFailing`: the run
every 5 minutes counts as done only when every segment was encrypted
and moved and PostgreSQL's last attempt to archive succeeded. PostgreSQL
keeps every segment until it works again. To restore
to a point in time, first restore the last daily backup before it
("Restore" below), which brings the secrets, the attachments and the
schedule. When a key was rotated between that backup and the target, add
the next backup's keys as well: its current key in front, the one before
among the older keys. Then `$COMPOSE down`, empty the `postgres` volume,
decrypt (`age -d -i aiyori-backup.key`) and unpack the base backup into
it (`19/docker`), put the
segments into `wal-archive`, decrypted, create `19/docker/recovery.signal`, add
`restore_command = 'cp /var/lib/postgresql/wal-archive/%f %p'` (and
`recovery_target_time` for a moment before the last segment) to
`19/docker/postgresql.auto.conf`, and run `deploy/compose/deploy.sh start`,
`smoke` and `audit`. A Kubernetes cluster
archives through its database server (below).

**Restore** on a new host or over a broken one, with one command. A new
host first gets the unpacked bundle of a release from 0.5.1 on and
`deploy/compose/.env` as
[Install Aiyori on a server](../docs/tutorials/install-on-a-server.md)
writes it in its steps 1 to 3, and a copy of the backup. Then:

```sh
export BACKUP_IDENTITY=/path/to/aiyori-backup.key   # removed from the host after the restore
deploy/compose/deploy.sh restore /var/backups/aiyori/2026-11-27           # the release the host runs, on a new one the backup's unless older than this bundle
deploy/compose/deploy.sh restore /var/backups/aiyori/2026-11-27 vX.Y.Z    # or this one, verified as a release is
```

What the host held since that backup is lost. When the named release has
another major version of PostgreSQL, the database starts new, so set up the
WAL archive again (below). The `deploy.sh` of 0.6.2 and older cannot change
the major itself: its restore of 0.7.0 or later stops with "PostgreSQL does
not start" and has put the new `deploy/` in place by then, so run the same
command again and keep the volume. The command

1. checks the backup before it changes anything: its checksums, and that
   its database, attachments and secrets decrypt and read to their end. A
   release older than the one the backup was taken from is refused, since
   it cannot read the database, and so is one that could not upgrade it
   (`FROM`). A backup of 0.5.0 or older names no release, except one
   taken before a release: on a new host name the release that ran, or a
   later one;
2. puts the backup's secrets into `.state/secrets/` (below), and the
   named release's `deploy/` and images in place;
3. replaces the database and the attachments (on a disk host; an S3 host
   restores its bucket from its versioning);
4. starts the stack, which migrates the database to the release, and runs
   the smoke test;
5. records the release and installs the schedule, with the backup's
   `BACKUP_TIME`, `BACKUP_KEEP_DAYS`, `BACKUP_COPY_TO` and
   `BACKUP_MAX_AGE_HOURS` where `.env` sets none, and later backups
   encrypted to the key of `BACKUP_IDENTITY` when the host has no
   recipients: the host backs up again from that day on;
6. verifies the audit chain against the head that came with the backup,
   so entries removed from its end still show. A backup of 0.5.0 or older
   or of no named release has none; its chain is verified from the start,
   which the command says and `AuditAnchorWaived` reports. A later backup
   without a head, or with an empty chain's, is refused before anything
   changes, as it was changed or taken before the host had an audit entry;
   `DATABASE_RESTORED=yes` takes it all the same. A chain that does not
   verify fails the command, with the host running: treat it as an
   incident.

What a backup proves: `SHA256SUMS` shows that its files are whole, not
who wrote them. Nothing signs it, and anyone with the public backup key can
encrypt, so who may write the place it lies in can replace the backup,
its head and its sums together. Restore from a place only the operator
writes, and compare `audit-head` with the head in the operator's notes. The
release a backup names is only ever run after the signature checks of a
release, and one older than the unpacked bundle only when you name it.

Stopped halfway, it runs again from its start. When PostgreSQL does not
start because its data is broken, remove the data
(`$COMPOSE down && docker volume rm aiyori_postgres`) and run it again. A
host that archived the WAL turns that on again ("A smaller RPO"), as
its settings lay in the old data directory. Record the restore as an
incident.

- The secrets: on a host that has some, it keeps the host's when
  they hold the backup's unchanged (a newer release may have added
  some), and otherwise replaces them with the backup's, which opened
  the restored data even when a key was rotated and its old key deleted
  since: the host's go to `.state/secrets.replaced-<time>`, never
  deleted. Delete that directory once the restored host runs. It, the
  rollback and `restore-test.sh` refuse a part with anything but
  regular files in `secrets/` (a link, a directory): age does not
  authenticate who encrypted it. A backup
  without secrets (`BACKUP_UNENCRYPTED=yes`, or taken by 0.3.0 and
  before) leaves the host's, or, on a host without any, needs the copy
  kept apart in `.state/secrets/` (directory 0700).
- A backup taken with `BACKUP_UNENCRYPTED=yes` is read as it is, without
  `BACKUP_IDENTITY`.

## Attachments

Attachments are in the `aiyori_attachments` volume (`STORAGE=disk`, the
Compose default) or in an S3 bucket (`STORAGE=s3`), each file encrypted
with `storage_encryption_key`. Their names and permissions are in
PostgreSQL (`chat.attachments`). The work role removes files of deleted
messages and unattached uploads (`UPLOAD_MAX_AGE`,
`UPLOAD_PURGE_INTERVAL`), but keeps an upload a scheduled message holds
until `UPLOAD_MAX_AGE` after its send time; it does not hold the key.

After a restore, a row whose file is missing answers 404. A file whose row
is missing is never served and never purged; delete it by hand if it
matters.

## AI keys

Admins, channel owners and people store the keys assistants use in the
app (`docs/explanation/assistants.md`). The api seals them, and the
remote connectors' tokens, with `ai_keys_public_key`; only the work role
opens them, with `ai_keys_private_key` (Key-encryption keys).
`secrets.sh` creates the pair where it is missing.

### The fallback key of a test host

A test host can answer before an admin enters keys. The key in
`deploy/compose/.state/secrets/ai_organization_key` pays as the
organization's key of the provider `AI_PROVIDER` names
([Configuration](../docs/reference/configuration.md)) while the app stores
no organization key of that provider. People's limits apply. Only the work
role mounts it.

`secrets.sh` creates the file empty and never overwrites it. Write the key
without printing it, then recreate the work role: it reads the key only at
start, and a running container keeps the file it mounted.

```sh
key_file=deploy/compose/.state/secrets/ai_organization_key
# 0644: the work role reads it as another user; the directory stays 0700.
install -m 644 /dev/null "$key_file"
trap 'stty echo' EXIT INT
printf 'Key: '; stty -echo; IFS= read -r key; stty echo; echo
printf '%s' "$key" >"$key_file"; unset key
$COMPOSE up -d --force-recreate work
```

The key is typed without echo and lands neither in the shell history nor
in the process list (`printf` is a builtin). An empty file means no key.

## Agents

Every call of an agent (an assistant, a service account's webhook, a
mention of an agent that is no member) is an invocation of the module
`invocations` (ADR 0040), logged by ids in the schema `invocations`.
Mention without membership is off until an admin turns it on under
Administration → Agents; an outside agent also needs a webhook and its
owner's opt-in.

| Variable | Role | Default | Does |
|---|---|---|---|
| `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` | api, work | `30` | invocations one person asks for per hour, every runtime |
| `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` | api, work | `60` | invocations per conversation per hour |
| `AGENT_INVOCATION_RETENTION` | api | `ASSISTANT_RUN_RETENTION` | how long an invocation keeps who asked; the retention sweep then sets the asker to the nil id, except in a conversation under a legal hold |

Deliveries to a member (`accountReached`) and an integration's firings
are not capped. Set the caps alike on api and work: both count in the
same Redis keys, the api for a message's mention and the work role for a
follow-up or other wake. The work role's Redis login (`redis_users_acl`,
written by `secrets.sh`, and the ExternalSecret on Kubernetes) reaches
exactly `ratelimit:keyed:agent-invocations-per-asker:*` and
`ratelimit:keyed:agent-invocations-per-channel:*` beside its own keys,
and no other limiter's. `deploy.sh release` writes the new ACL and
recreates Redis when it changed; a cluster gets it from its release.

`invocations` has no kill switch ("Kill switches"). To stop agents:

- turn off mention without membership (Administration → Agents, or
  `updateAgentSettings`): every outside agent's open read handle ends at
  once and no new invocation without membership starts;
- switch off `integrations`: every outside agent's open handles end, and
  no new external invocation without membership starts while it is off;
- switch off `assistant`: hosted runs stop as before, and no assistant
  is asked in a channel it is not in.

A refused invocation never refuses the message: it posts, and the reply
closes with `agentUnreachable`. Deliveries to members, mentions of
member assistants and assistants in direct conversations wait in the
paused queue as before.

## Web push and the email digest

The api sends web push and a daily email digest over `egress`
(`internal/modules/delivery/README.md`). The variables are in
[Configuration](../docs/reference/configuration.md).

- **Web push** signs with `deploy/compose/.state/secrets/vapid_private_key`,
  which `secrets.sh` creates once. A new key makes every subscription
  unusable until each person adds their browser again. Back it up.
- **Mail** is off until `SMTP_HOST` is set in `.env`, with `SMTP_FROM`
  and, where needed, `SMTP_PORT`, `SMTP_TLS` and `SMTP_USERNAME`. Write the
  password into `deploy/compose/.state/secrets/smtp_password` as the
  fallback key above (without echo, `install -m 644`), then recreate the
  api. `secrets.sh` creates the file empty and never overwrites it.

**The port.** Many hosters block outgoing ports 25 and 465 (Hetzner
does for new servers, as do most clouds). Use 587 with
`SMTP_TLS=starttls`, or the provider's alternative port for implicit
TLS: Resend, for example, also listens on 2465 (implicit) and 2587
(STARTTLS). Check from the server before you set it:
`nc -vz smtp.example.com 587`. A blocked port fails each attempt after
`SMTP_DIAL_TIMEOUT` (5 s); no request waits for it.

**What is sent and how.** Every mail goes as plain text and HTML in the
workspace's look: its name and logo (the logo inline, no remote image,
no tracking), the design system's colours, light and dark. Mail goes in
the background, never inside a request. Each invitation's or recovery's
mail has its own schedule: it goes at once, and after a failed attempt
again 1, 2, 4 and 8 minutes later at most, 5 attempts in all; an
address the server refuses (5xx) or that expired meanwhile is not tried
again. The digest's confirmation and the account notices go from jobs
that try 5 times, the digests on their round. An invitation whose mail
failed shows "Mail not delivered" under People → Pending invitations,
where an admin sends it again with a new link (the old one stops
working); the audit log has `account_mail.failed` with the reason
(`send_failed`, `refused`, `expired`, `no_mail_server`).

**The sender.** Mail comes from `SMTP_FROM`'s address. Without a name
in it (`noreply@example.com`), the workspace's name is the sender's
name ("Data Insights <noreply@example.com>"), and an admin's rename
shows in the next mail. With one (`Aiyori <noreply@example.com>`), the
operator's name wins: for a provider that checks the sender's name, or
a host that wants one name for all its workspaces. Subjects name the
workspace either way.

A test host with `SMTP_HOST` sets `MAIL_RECIPIENT_ALLOWLIST` in `.env` to
its operators' own addresses, such as `ops@example.com`
(comma-separated). The api then refuses mail to any other address. No
customer or third party ever gets mail from a test host. A production
host leaves it empty.

## Scripts of skills

Skills' scripts run in OpenSandbox sandboxes with gVisor (docs/explanation/agent-tools.md):

| Server | Runs | Its sandboxes reach |
|---|---|---|
| `opensandbox-1`, `-2` | offline skills | nothing |
| `opensandbox-internet-1`, `-2` | internet skills | only `sandbox-proxy`, which connects to public addresses |

Each server runs one sandbox at a time on a network of its own. A skill
whose kind has no server is not offered to the model.

Assistants' commands (`run`, docs/explanation/agent-tools.md#the-workspace) use the same servers: offline
ones always, internet ones only for an assistant with the web switch on.
Without an offline server, no assistant is offered `run`; the file tools
work without one. A command copies its workspace into the sandbox and
back, at most `AI_WORKSPACE_MAX_MB`; set `SANDBOX_COMMAND_*` within what
one server may run. Workspace files live in the blob store under
`assistant-workspaces/` and are deleted by the api `AI_WORKSPACE_TTL`
after their conversation last used them, so a backup of the blob store
holds them for that long.

A script allowed to read its channel (`metadata.api: read`) reaches
`PUBLIC_HOST` through the proxy. `PUBLIC_HOST` must resolve, from the
proxy, to an address of the host (public or RFC 1918) with `PUBLIC_PORT`
published there; `localhost` does not work. If the proxy cannot resolve
it, all internet scripts' egress fails.

1. Install gVisor and register `runsc` with Docker (gvisor.dev, "Docker
   Quick Start") with `"runtimeArgs": ["--overlay2=root:memory"]` in its
   entry of `/etc/docker/daemon.json`, so what a sandbox writes to its
   root file system counts against its memory limit and no sandbox fills
   the host's disk; restart Docker and check it:
   `docker run --rm --runtime=runsc busybox true`. On overlay2 over xfs
   mounted with `pquota`, `DOCKER_PROXY_MAX_STORAGE_MIB` on `docker-proxy`
   bounds the writable layer by size instead (Docker refuses the create
   on other file systems, so leave it unset there).
2. Start with the profile and the servers' addresses, in the environment
   of `docker compose`: `COMPOSE_PROFILES=sandbox`,
   `DOCKER_GID=$(stat -c %g /var/run/docker.sock)`,
   `SANDBOX_URL=http://opensandbox-1:8080,http://opensandbox-2:8080` and
   `SANDBOX_INTERNET_URL=http://opensandbox-internet-1:8080,http://opensandbox-internet-2:8080`
   (leave one out to run only the other kind). `secrets.sh` creates the
   servers' API keys and `sandbox_proxy_secret`.

For more at once, add a copy of `opensandbox-2` (or
`opensandbox-internet-2`, with a `sandbox-proxy` address on its network)
with its own network, address and `SANDBOX_NETWORK`. List it in
`SANDBOX_URL` (or `SANDBOX_INTERNET_URL` and `SANDBOX_INTERNET_PROXY`),
and its address and network in `DOCKER_PROXY_CLIENTS`. Its network goes
into `10.213.0.0/16` ("Layout").

Check the isolation on the host, from the repository root, as a user in
the group `docker` (it builds with Go and needs the internet); it is a
heavy run, one at a time per machine:

```sh
go test -tags integration -count=1 -v \
  -run 'TestASandboxReachesOnlyWhatItsKindAllows|TestTheServerReachesDockerOnlyThroughItsProxy' ./deploy/compose/
```

On a running host:

```sh
docker network inspect aiyori-sandboxes-1 aiyori-sandboxes-2 aiyori-sandboxes-internet-1 aiyori-sandboxes-internet-2 \
  --format '{{.Name}} {{.Internal}} {{index .Options "com.docker.network.bridge.inhibit_ipv4"}} {{range .Containers}}{{.Name}} {{end}}'
# aiyori-sandboxes-1 true true aiyori-opensandbox-1-1 sandbox-… : one sandbox at most, nothing else
docker network inspect aiyori_sandbox-control --format '{{.Internal}} {{range .Containers}}{{.Name}} {{end}}'
# true aiyori-opensandbox-1-1 aiyori-opensandbox-2-1 aiyori-opensandbox-internet-1-1 aiyori-opensandbox-internet-2-1 aiyori-work-1
```

Only `docker-proxy` holds the Docker socket. Its log names each refused
call (`docker proxy refused`); a refused volume delete is harmless. A new
sandbox or browser image (`SANDBOX_IMAGE`, `BROWSER_IMAGE`) needs its
pinned reference in `DOCKER_PROXY_IMAGES`. The browser image is about
1.7 GB, pulled on the first browser run. Update the servers' image only
by a release.

## Key-encryption keys

Two kinds of key wrap the data key of every secret and token the
database stores ([Security, Secrets](../docs/explanation/security.md#secrets)):

- `secrets_kek` (AES-256), held by the api alone: sign-on client
  secrets, the secrets admins configure, and the built-in connectors'
  and meeting feeds' tokens, which the api uses itself.
- the AI keys' X25519 pair: the api holds only `ai_keys_public_key`,
  with which it seals the AI provider keys and the remote connectors'
  tokens and opens none of them; the work role holds
  `ai_keys_private_key`, which opens them for the calls they pay
  (docs/explanation/assistants.md#who-pays). A compromised api reads no AI key.

Each sealed value names the key that wrapped it by a hash of the key
(of the public key for the pair). `secrets_keks_older` holds the keys
`secrets_kek` had before, newest first, one per line;
`ai_keys_private_keys_older` the private keys before, newest first, as
PEM blocks one after another. They only open what they sealed.
`ai_keys_kek` and `ai_keys_keks_older` are the symmetric key the pair
replaced and its older keys: kept where an installation had them, they
too only open. `secrets.sh` creates the pair and the older files empty.

Every start runs the one-shot service `rekey` after `migrate` and before
the api and the work role. It checks that the public key belongs to the
private key, then re-wraps every sealed value that an older key wrapped
under the current key, changing only the wrapping, never a secret, and
logs per column how many values it re-wrapped, how many were current
already, how many a writer changed meanwhile (sealed anew, so left
alone) and how many failed (`$COMPOSE logs rekey`). With nothing to
re-wrap it changes nothing. When a value fails, it exits non-zero and
the api and the work role do not start, as after a failed migration;
the running ones keep running. A run that stopped is finished by the
next start.

**The upgrade to the key pair** (0.3.0) is one run of
`rekey`: it moves the AI keys and remote tokens from `ai_keys_kek` to
the pair, and the built-in connectors' and meeting feeds' tokens to
`secrets_kek`. The release before cannot open either, so the upgrade
stops the api and the work role first (`deploy/upgrade.env`). Once
`rekey` logged no failure, empty `ai_keys_kek` and `ai_keys_keks_older`
(Kubernetes: `none`) and recreate `rekey` and work. Until then the work
role still holds the symmetric key. The dumps taken before the upgrade
hold no secrets: keep a copy of the former `ai_keys_kek` and
`ai_keys_keks_older` until the last of them expires, since only they
open their AI keys and tokens. A Kubernetes cluster keeps them in its
store's history or beside the backup key as long.

A value fails when no configured key opens it: its key was removed from
the older keys. Put the key back. If it is lost, the value is too: the
log names its column; delete the value (Database access for an
operator), start again, and its owner enters it again.

**Rotate** a key yearly, or when it may have leaked: move it to the
older keys, create a new one and start again, which re-wraps everything.
`secrets_kek`:

```sh
dir=deploy/compose/.state/secrets
{ cat "$dir/secrets_kek"; echo; cat "$dir/secrets_keks_older"; } >"$dir/secrets_keks_older.new"
mv "$dir/secrets_keks_older.new" "$dir/secrets_keks_older"
rm "$dir/secrets_kek" && deploy/compose/secrets.sh
$COMPOSE up -d --force-recreate --wait rekey api work
```

The AI keys' pair:

```sh
dir=deploy/compose/.state/secrets
{ cat "$dir/ai_keys_private_key" "$dir/ai_keys_private_keys_older"; } >"$dir/ai_keys_private_keys_older.new"
mv "$dir/ai_keys_private_keys_older.new" "$dir/ai_keys_private_keys_older"
rm "$dir/ai_keys_private_key" "$dir/ai_keys_public_key" && deploy/compose/secrets.sh
$COMPOSE up -d --force-recreate --wait rekey api work
```

Once `rekey` logged no failure, delete the old key from the older keys
and recreate the three as above. The retired key travels with the
backups that need it: each backup taken before the deletion holds it
("Backup and restore"), and expires with them.

**After a leak, a rotation is not enough.** It protects what is sealed
from then on; whoever held the old key (or a database copy and the
key) may already have opened every value it wrapped. Rotate, then
replace what it sealed: the AI provider keys at each provider, the
connectors' and meeting tools' tokens by revoking the grants at the
service and signing in again, the sign-on and other client secrets at
their issuer. A leaked `ai_keys_public_key` reveals nothing.

## Audit log

What the audit log records and how it is protected:
[Security, Audit log](../docs/explanation/security.md#audit-log) and ADR
0011. Without `audit_chain_key` and `audit_chain_keys_older` the entries
cannot be verified ("Backup and restore"). Only the api holds them and
seals entries: the work role hands its entries to the api through an
outbox of their own (schema `audit_handover`), and the api's audit relay
chains them with the detail `handedBy: work`, never with a person as
their actor, who asked only as the assistant's run names it, and only
the actions the work role records. An entry the api or the work role
could not write, one the api refused or corrected from the work role
and one the relay still could not chain after ten tries count on
`aiyori_audit_entries_dropped_total`, which the alert `AuditEntryDropped`
pages on; its log has the line `audit entry lost`, `audit: refused an
entry the work role handed over`, `audit: corrected an entry the work
role handed over` or the audit log's drop at error.

**Upgrading from v0.2.x**, where the work role held `audit_chain_key`
and wrote its own entries: the upgrade stops the api and the work role
first (`deploy/upgrade.env`), takes the work login's rights on the audit
schema and mounts the new `audit_target_key` in both roles instead,
which names the paths a model chose in entries; neither role starts
without it. `secrets.sh` creates it
on a Compose host and `deploy.sh` in a Kubernetes secret store; on a
cluster without a store run
`deploy/kubernetes/secrets.sh <dir> <namespace>` before the deploy. The api keeps `audit_chain_key`; nothing
is removed. Paths named before the upgrade and after it do not match.

**Verify** the chain after every deploy and at least monthly. The first
run takes no anchor. Every later one takes the head the run before
printed, so entries removed from the end show too. `deploy.sh release`
and `deploy.sh audit` do this with the head kept in
`deploy/compose/.state/audit-head` and keep the new one there, and the
host's schedule runs `deploy.sh audit` on the first of each month
("Backup and restore", The schedule). By hand:

```sh
$COMPOSE run --rm --no-deps -T api audit-verify -anchor '<the head the last run printed>'
```

The kept head goes with every backup, and `deploy.sh rollback` and
`deploy.sh restore` put it back with its database. When the head names
entries the database lacks, `deploy.sh audit` fails: entries were
removed. The database is no witness for anything else, as whoever may
remove entries may also create it anew. Only three things let the chain be
verified from its start:

- the operator's word after a restore by hand:
  `DATABASE_RESTORED=yes deploy/compose/deploy.sh audit`, or the same
  before `deploy.sh release vX.Y.Z` when that failed on the chain;
- once, in the upgrade after a rollback by hand with the `deploy.sh` of
  0.5.0 or older, which restored the database and left the head of the one
  it dropped. The backup it restored must still lie in `BACKUP_ROOT` and
  show it: taken from the release that runs again, before the kept head,
  and rolled back to after it. The upgrade then needs nobody. A release
  that failed and went back by itself kept no new head, so the kept one
  still holds. Without that backup (another `BACKUP_DIR`), or once a chain
  that could be read lacked the kept head (`.state/audit-head.refused`), only
  the operator's word counts;
- a release, or `deploy.sh audit` by hand, on a host that has run a release
  and keeps no head: it has lost it, so find out how. The monthly run fails
  there instead.

The kept head stays until the chain passed every check. Entries removed
from the end before such a run do not show. So each prints
`WARNING: THE AUDIT CHAIN IS VERIFIED WITHOUT AN ANCHOR`, keeps
the old head as `.state/audit-head.replaced-<time>` and fires
`AuditAnchorWaived`. Each run records its result in
`.state/metrics/audit.prom`, which `AuditVerifyFailing` and
`AuditVerifyTooOld` watch (Monitoring).

Keep a copy of the head off the host too, in the operator's notes; it is
no secret, and an attacker on the host could replace the kept one. A
failed run prints why and no head: keep the old head and treat it as an
incident.

**Rotate** the chain key yearly, or when it may have leaked. The api
records the rotation as it starts:

```sh
dir=deploy/compose/.state/secrets
{ cat "$dir/audit_chain_key"; echo; cat "$dir/audit_chain_keys_older"; } >"$dir/audit_chain_keys_older.new"
mv "$dir/audit_chain_keys_older.new" "$dir/audit_chain_keys_older"
rm "$dir/audit_chain_key" && deploy/compose/secrets.sh
$COMPOSE up -d --force-recreate --wait api
```

Then verify as above. Delete an older key's line from
`audit_chain_keys_older` (and restart the api) only when `audit-verify`
no longer reaches an entry it sealed.

**Remove old entries** monthly, after a verification (ADR 0016).
`audit-cut` verifies the chain against the anchor and prints the new head
and a signed cut of the entries past `AUDIT_RETENTION_DAYS`, valid for an
hour (`cut none` when nothing is due). `audit-prune`, with a login of its
own, applies only a cut it verifies:

```sh
$COMPOSE run --rm --no-deps -T api audit-cut -anchor '<the head the last run printed>'
$COMPOSE --profile audit-retention run --rm audit-prune '<the cut it printed>'
$COMPOSE run --rm --no-deps -T api audit-verify -anchor '<the head audit-cut printed>'
```

Keep the head the verification printed. `audit-prune` prints how many
entries it removed and keeps the cut it applied in the database. It
refuses a cut older than an hour, signed with another key or no longer
matching the chain.

`audit-verify` also fails when entries were removed that no kept cut
names, or with less than the minimum retention, and on an entry written
by a login other than the api, or by the work role after the last entry
it wrote itself before v0.3.0 (`audit.work_wrote_until`). Treat each as an
incident: the login that deletes, or the database, was used outside
Aiyori. A record from before cuts were kept passes while it names the
watermark the upgrade copied to `audit.audit_log_uncut`.

The pruner's login `aiyori_audit_retention` comes from `init.sql`, which
every deploy runs again.

## Monitoring

**Logs.** Every service logs to Docker's `json-file` driver, five files of
10 MB each per container (`compose.yaml`, `x-hardened`); older lines are
dropped. `$COMPOSE logs --since 1h api work` reads them. To keep them
longer, ship them from the host (journald, Loki, or the provider's
agent). Other containers on the same host log without limit unless
Docker's own default (`/etc/docker/daemon.json`, `log-opts`) sets one.

**Metrics.** The `prometheus` service scrapes every 30 seconds on the
`monitor` network (Redis's exporter on `redis-metrics`), over mutual TLS,
and keeps 35 days:

| Job | What | Measures |
|---|---|---|
| `api`, `work` | the roles' internal port 9090 | requests, service levels, audit drops; the api also the oldest waiting job per queue, the jobs River discarded in the last hour, the oldest outbox entry, the uploads and the stored files waiting for the malware scanner, the workflow runs (started, ended, their steps, the workflows paused, those not ended and the oldest idle one) and the end of its own certificate and the CA's |
| `postgres-exporter` | PostgreSQL, as the login `aiyori_monitor` (`pg_monitor`, no table) | connections, sizes, activity |
| `redis-exporter` | Redis, as the ACL user `redis-exporter` (INFO only), on the network `redis-metrics` | memory, clients, commands |
| `node-exporter` | the host, from inside its container; its only mount of the host is `.state/metrics`, read-only | CPU, memory, load; the file system of Docker's data root, where every volume lies; what the host's scripts record there: the last complete `backup.sh`, the schedule, the copy, the WAL archive and the last audit check |
| `alertmanager` | Alertmanager | that it runs, and the notifications it could not deliver |
| `blackbox-exporter` | web on `edge`, asking for `PUBLIC_HOST` | the public certificate's end date |

Alertmanager and each exporter admit only Prometheus's certificate, but
Redis's, which admits any certificate of the internal CA and so shares
its network `redis-metrics` with Prometheus alone. Prometheus listens
only on its own loopback; query it inside its container:

```sh
q() { $COMPOSE exec -T prometheus promtool query instant http://127.0.0.1:9090 "$1"; }
q 'up'                                   # 1 for every job above
q 'ALERTS{alertstate="firing"}'          # the alerts that fire now
```

**Dashboard.** Prometheus renders the console `golden-signals.html`:
traffic, errors and latency of the api over 5 minutes, an hour and 30
days, what saturates the host, PostgreSQL, Redis, the jobs and the outbox,
the alerts and the targets. It is a page and not Grafana: Prometheus
already runs, and a dashboard service would need a listener of its own, a
login and a volume for the same numbers. Save it and open it in a browser:

```sh
$COMPOSE exec -T prometheus wget -qO- http://127.0.0.1:9090/consoles/golden-signals.html >golden-signals.html
```

**Alert mail.** Alertmanager mails every alert through the SMTP server
the api uses ("Web push and the email digest": `SMTP_*` and
`smtp_password`) to the addresses in `ALERT_MAIL_TO`, set in `.env`
(comma-separated). A `page` alert comes again every hour while it fires,
a `ticket` every 12 hours, and both once more when they end. Without
`ALERT_MAIL_TO` or `SMTP_HOST` nothing is sent; the alerts still show in
Prometheus. On a host with `MAIL_RECIPIENT_ALLOWLIST`, Alertmanager does
not start while `ALERT_MAIL_TO` names an address not on it. After
setting it, recreate Alertmanager and let one alert fire to see the mail
arrive: stop an exporter for a quarter of an hour (`ExporterDown`).

```sh
$COMPOSE up -d alertmanager
$COMPOSE logs --since 5m alertmanager   # "alertmanager.sh: …" names a setting it refuses
$COMPOSE stop node-exporter             # the mail comes after 10 minutes
$COMPOSE up -d node-exporter            # and the resolved one after this
```

**Service levels** of the api, over 30 days. Change them in
`deploy/compose/prometheus/rules.tmpl.yml` (then `make generate`) and in
`internal/app/settings/telemetry.go`; `telemetry_test.go` keeps the two
equal.

| Objective | Measured as | Budget |
|---|---|---|
| Availability: 99.5 % of requests end without a server error | `status=~"5.."` of `http_requests_total{job="api"}` | 0.5 %, 3.6 hours of full outage |
| Latency: 95 % of requests answer within 0.5 s | `http_request_duration_seconds{job="api"}` | 5 % |

Requests the api never received are not counted; `ApiDown` covers them.
The latency leaves out streaming routes (`$x` below,
`internal/app/limits/timeouts.go`). The month so far, and the slowest
operations by `route`:

```sh
q '1 - sum(increase(http_requests_total{job="api",status=~"5.."}[30d])) / sum(increase(http_requests_total{job="api"}[30d]))'
x='route!~"/api/v1/channels/{channelId}/attachments|/api/v1/me/avatar|/api/v1/workspace/logo|/api/v1/attachments/{attachmentId}/content|/api/v1/users/{userId}/avatar|/api/v1/audit-events/export|/api/v1/mcp|/api/v1/ag-ui/agents/{agentId}|/api/v1/a2a/agents/{agentId}|/api/v1/imports"'
q "sum(increase(http_request_duration_seconds_bucket{job=\"api\",le=\"0.5\",$x}[30d])) / sum(increase(http_request_duration_seconds_count{job=\"api\",$x}[30d]))"
q 'topk(5, histogram_quantile(0.95, sum by (route, le) (rate(http_request_duration_seconds_bucket{job="api"}[1d]))))'
```

The api also checks its objectives itself. A breach marks its readiness
degraded and shows on `/slo` of its internal port.

### Alerts

The rules are `deploy/compose/prometheus/rules.yml`. Each alert links its
section below (`runbook_url`). `page` wants someone now, `ticket` within a
working day. Look at the firing alerts after every deploy.

#### A role is down

`ApiDown` (`page`, 2 minutes) and `WorkDown` (`page`, 5 minutes): the role
does not answer the scrape, or on Kubernetes no pod of it is left. `$COMPOSE ps` shows whether it runs and is
healthy; `$COMPOSE logs --since 30m api` (or `work`) why it stopped or
fails its health check. A role that cannot reach PostgreSQL or Redis
fires `PostgresDown` or `RedisDown` too: start there. Then
`$COMPOSE up -d --wait`.

#### Error budget burn

Per objective, a fast burn (2 % of the month's budget in an hour, `page`)
and a slow one (5 % in six hours, `ticket`). Find the routes that fail or
are slow with the queries under "Service levels", then their lines in
`$COMPOSE logs --since 1h api`. A burn after a deploy is a reason to roll
back ("Roll back").

#### Redis

`RedisMemoryHigh` (`ticket`) when Redis uses over 80 % of its `maxmemory`
for 10 minutes, `RedisMemoryFull` (`page`) over 95 % for 2 minutes, and
`RedisMemoryUnbounded` (`ticket`) when it has no `maxmemory`. With
`noeviction` a full Redis refuses every write: the rate limits count per
replica (ADR 0021), realtime and its history stop. See the trend with
`q 'max(redis_memory_used_bytes)'`; then raise `maxmemory` in
`deploy/compose/redis/redis.conf` with the container's `mem_limit`
(`hardening_test.go` keeps it below 90 %), or restart Redis, which holds
only what may be lost (sessions of sign-ins under way, counters of the
minute, realtime history).

`RedisDown` (`page`): the exporter cannot reach Redis. `$COMPOSE ps redis`
and `$COMPOSE logs --since 30m redis`; a Redis that refuses the
certificates shows `SSL` errors there ("Certificate expiry").

#### Audit entry dropped

`AuditEntryDropped` (`page`) when the api or work role could not append
an audit entry, or the api refused one the work role handed over. Find
`audit entry lost` in that role's log for the cause, fix it (database,
chain keys), then run `audit-verify` ("Audit log") to confirm the chain
is intact. A refusal (`audit: refused an entry the work role handed
over` in the api's log) is an incident: the work role handed over an
action it does not record, or what the api cannot read or rho-kit
rejects. So is a correction (`audit: corrected an entry the work role
handed over`, chained as the api's records have it): the entry named
another assistant, asker, conversation or target than its run, or came
after the run could act plus `AUDIT_HANDOVER_GRACE`. The last one also
follows an api or audit relay that stood still longer than that: then
raise the grace before the relay catches up. An entry the relay gave up
on stays 30 days in the handover outbox:

```sh
$COMPOSE exec postgres psql -U postgres -d aiyori -c "SELECT id, created_at, last_error FROM audit_handover.outbox_entries WHERE status = 'failed'"
```

#### Audit chain not verified

`AuditVerifyFailing` (`page`, after an hour): the last `deploy.sh audit`
did not verify the audit chain, or in a cluster the monthly CronJob
`audit-verify` fails and starts again.
Read why, on a host or in a cluster:

```sh
deploy/compose/deploy.sh audit
kubectl -n <namespace> logs -l app.kubernetes.io/name=audit-verify --tail=-1
```

A connection or a missing key is repaired, and the next check ends the
alert. A host that keeps no head (`.state/audit-head`) has lost it: find
out who took it away before a check by hand starts anew. A chain that does not match the kept head, with no restore that
explains it, is an incident: entries were changed or removed outside
Aiyori ("Audit log"). Keep the old head and a backup of the database, and
do not replace the head to end the alert.

`AuditVerifyTooOld` (`ticket`): on a Compose host no check has verified the
chain for 35 days, so the monthly run of the schedule does not come.
Look at `systemctl list-timers 'aiyori-*'` or `crontab -l`, install it with
`deploy/compose/deploy.sh schedule` and run `deploy/compose/deploy.sh audit`.

#### Audit anchor waived

`AuditAnchorWaived` (`ticket`, for a week): the chain was verified from
its start, without the head kept before ("Audit log"). Check that someone
restored the database or rolled the host back then. If nobody did, treat
it as an incident. Compare the head set aside
(`.state/audit-head.replaced-<time>`) with the operator's notes. On a
cluster it is a Warning event of that name in the instance's namespace,
and `anchor-waived` in the ConfigMap that records the release.

#### Alerts not delivered

`AlertmanagerDown` (`page`, 10 minutes) and `AlertsNotDelivered` (`page`):
Alertmanager does not run, or could not hand over a notification in the
last hour. While no mail goes out these two reach nobody by mail either:
`deploy.sh smoke` fails on a dead Alertmanager and every release names it,
`q 'ALERTS{alertstate="firing"}'` shows both. Who needs to hear of
an outage of the whole host, its mail included, watches
`https://PUBLIC_HOST/api/v1/health` from elsewhere.
`$COMPOSE logs --since 1h alertmanager` names the setting it refuses
(`alertmanager.sh: …`) or the SMTP server's answer; correct `SMTP_*`,
`ALERT_MAIL_TO` or the allowlist in `.env`, then
`$COMPOSE up -d alertmanager`.

#### OAuth registrations high

`OAuthRegistrationsHigh` (`ticket`) when over 2000 MCP clients registered
themselves within an hour (`aiyori_oauth_registrations_total`). Anyone
can register a client without a key (Dynamic Client Registration, for
older clients), within 20 a minute per client address and 600 in all,
so a burst is someone filling the table, not people connecting tools. A
client nobody connects is deleted after a day. To stop it at once, an
admin sets **Administration → Workspace → AI tools over MCP** to
registered tools and listed hosts (the clients registered in advance and
the hosts of the tools people use), which refuses every dynamic client,
or off; off also stops the tokens of every connected tool until it is
on again. The discovery documents (`/.well-known/oauth-authorization-server`,
`/.well-known/oauth-protected-resource`) are routed to the api by the
web container's Caddyfile and answer 404 while MCP sign-in is off.

#### Jobs waiting or discarded

`JobsWaiting` (`page`): a job of the queue in the alert has waited over 15
minutes to start, so answers of assistants, imports or scripts stand
still. Check that the work role runs (`WorkDown`) and what it logs:
`$COMPOSE logs --since 30m work`. A queue that only grows while the work
role is healthy needs more workers: another work replica on Kubernetes,
more `WORK_MEMORY` and CPU on a Compose host.

`JobsDiscarded` (`ticket`): River gave up on a job after its last attempt
in the last hour. Its error is in the work role's log around that time; what the job was for (an answer, an import) shows its
failure to the person who asked. Fix the cause; nothing retries it.

#### Outbox behind

`OutboxBehind` (`page`): an outbox entry has waited over 2 minutes. Its
label `relay` names the outbox: `outbox` holds live updates,
notifications and outgoing webhooks, `audit_handover` the work role's
audit entries, which the api chains (an audit entry it cannot chain for
good also pages `AuditEntryDropped`). The api relays both: `$COMPOSE logs
--since 30m api | grep -i -e outbox -e audit` names the entry that fails
or the database's error. A slow PostgreSQL holds it back
too (`PostgresConnectionsHigh`). The entries go out in order once the
cause is gone.

#### Malware scanner failing

`AttachmentScansWaiting` (`page`): an upload has waited over 15 minutes
for the malware scanner an admin set up
(`aiyori_attachment_scan_oldest_seconds`); people cannot open new files,
or, if the admins chose to release them, they go out unchecked.
`AttachmentScannerFailing` (`ticket`): over 5 scans failed in 15 minutes
(`aiyori_attachment_scans_total{result="failed"}`). The api tries each
file again with a growing wait of up to 10 minutes. `$COMPOSE logs
--since 30m api | grep scanning:` names the error: a refused connection
or a host not under **Internal hosts** (plain `icap://`), a TLS error
(`icaps://`), a timeout (`SCANNING_TIMEOUT`, or the scanner is short of
memory) or a status the scanner answered. The line names the file's id
and size, never its name. Once the scanner answers, the waiting files
are checked within a minute, and the stored files after them. To let
people work meanwhile, an admin turns scanning off, which releases them
marked as not checked; they are checked again once it is back on
([Scan attachments for malware](../docs/how-to/administer/scan-attachments.md)).

#### Workflows

`WorkflowRunsStuck` (`page`): a running workflow run has not moved for
over an hour (`aiyori_workflow_run_idle_seconds`), though the api's round
enqueues a run idle for 15 minutes again, so workflows stand still.

1. Check `ApiDown`, `JobsWaiting` and `JobsDiscarded` for the queue
   `workflows`: the api runs the workflows' jobs, and a queue that does
   not move holds every run.
2. Find the runs and their jobs:

   ```sh
   $COMPOSE exec postgres psql -U postgres -d aiyori -c "SELECT r.id, r.position, r.updated_at, j.state, j.attempt, j.errors[array_upper(j.errors, 1)]->>'error' AS last_error FROM workflows.runs r LEFT JOIN jobs.river_job j ON j.kind = 'workflows.advance' AND j.args->>'runId' = r.id::text WHERE r.state = 'running' AND r.updated_at < now() - interval '1 hour' ORDER BY r.updated_at LIMIT 20"
   ```

3. `$COMPOSE logs --since 2h api | grep <run id>` shows what the step
   did last. A job River discarded (`discarded`) or none at all is
   enqueued again by the next round once the cause is gone; a job that
   keeps failing names its error in `last_error`.
4. A run that cannot go on is ended by a manager of its workflow
   (`cancelWorkflowRun`); its workflow's later runs are not held by it
   beyond the runs at once.

`WorkflowRunsFailing` (`ticket`): more than half of the workflow runs of
the last hour failed, at least 10 (`aiyori_workflow_runs_ended_total`,
state `failed` against `succeeded`). Group them by error code:

```sh
$COMPOSE exec postgres psql -U postgres -d aiyori -c "SELECT error, count(*) FROM workflows.runs WHERE state = 'failed' AND ended_at > now() - interval '1 hour' GROUP BY error ORDER BY 2 DESC"
```

`stepFailed` and `stepUnavailable` point to what a step calls (an
assistant, a connector): `$COMPOSE logs --since 1h api | grep -i
workflow` names the error. `timedOut` is a run still open after 30 days.
`ownerLost`, `placeLost` and `accountLost` are the owners' to fix, who
hear of it; many at once point to a change in accounts or channels.

`WorkflowsPausing` (`ticket`): the engine paused 5 or more workflows in
an hour (`aiyori_workflow_pauses_total`, by reason). Their owners are
told. Many at once point to a change around them: accounts disabled,
people leaving channels, or a failing dependency (reason `failures`).
`aiyori_workflow_measure_failures_total` counts rounds that could not
count the runs not ended; the gauges then keep their last values.

#### Disk almost full

`DiskAlmostFull` (`ticket`): the file system of Docker's data root, which
holds the database, the attachments, Prometheus and the logs, is over
85 % full. A full one stops PostgreSQL. See what takes the space with
`docker system df -v` and `du -sh /var/lib/docker/volumes/aiyori_*`.
Each release removes Aiyori's older backups before a release and images
("Deploy a release"); remove what is not Aiyori's, or grow the disk. Backups belong on
another disk ("Backup and restore").

#### Backup too old

`BackupTooOld` (`ticket`, 15 minutes): the last complete `backup.sh`
backup, scheduled or before a deploy, is older than
`BACKUP_MAX_AGE_HOURS` (default 26), or none was recorded in that time
since the schedule was installed. `BackupNotScheduled` (`ticket`, an
hour): the host runs a release, but has no schedule and has recorded no
backup. Look at the schedule
and the output of its last run ("Backup and restore", The schedule):

```sh
systemctl list-timers 'aiyori-*'; journalctl -u aiyori-backup -n 50   # root with systemd
crontab -l; journalctl -t aiyori-backup -n 50                         # cron
```

No timer and no block: the schedule did not install, and `deploy.sh`
said why at the last deploy (a `deploy/` or `BACKUP_ROOT` another user
may write, no `crontab` on the host); fix it and run
`deploy/compose/deploy.sh schedule`. A block or timers without the
backup: a crontab line of another shape backs this host up, and
`deploy.sh` named it; that line's own output tells why it failed.
Otherwise run the backup by hand as the user the schedule runs as:

```sh
deploy/compose/schedule.sh run backup
```

It names what stops it (no recipients, a migration during the backup,
the disk). A backup that ends with "its time could not be recorded" is
complete; make `deploy/compose/.state/metrics` the operator's again
(`chown`, mode 0755; `secrets.sh` names such a directory). The alert
ends at the next scrape after a complete backup.

A release before 0.4.3 records nothing. After a rollback to one the
schedule stays and runs that release's `backup.sh`; the alert fires
once the last recorded backup is too old, and a redeploy of 0.4.3 or
later ends it with its next scheduled backup.

#### Backup copy failing

`BackupCopyFailing` (`ticket`, 15 minutes): the daily run has not
copied `BACKUP_ROOT` to `BACKUP_COPY_TO` for longer than
`BACKUP_MAX_AGE_HOURS`; the backups on the host are complete, the copy
off it is not. The run fails and prints rsync's error in its output
(above). The copy runs as the user the schedule runs as: root on a host
with systemd timers, whose SSH key and `known_hosts` must reach the
destination (`sudo ssh <host>` once to accept its key), otherwise the
operator. Fix it and run `deploy/compose/schedule.sh run backup` again;
the alert ends at the next scrape after a copy that succeeds.

#### WAL archive failing

`WALArchiveFailing` (`ticket`, 5 minutes): for 30 minutes no run shipped
the WAL archive to `WAL_ARCHIVE_TO`, or for 8 days no base backup was
taken ("A smaller RPO"). A restore then loses up to a day, and the
segments that wait fill the disk. Run what fails by hand as the user the
schedule runs as; it names the step:

```sh
deploy/compose/schedule.sh run wal    # or: run base
$COMPOSE exec -T postgres psql -U postgres -xc "SELECT * FROM pg_stat_archiver"
```

"PostgreSQL does not archive its log" is `archive_mode` off (as after a
restore into a new data directory) or an `archive_command` that fails:
its error is in `$COMPOSE logs postgres`, often a full disk or a missing
`wal-archive`. The other steps fail as the copy does (above). The alert
ends at the next run that ships everything.

#### WAL archive prune failing

`WALArchivePruneFailing` (`ticket`, 15 minutes): the schedule has not
pruned the WAL archive at `WAL_ARCHIVE_TO` for longer than
`BACKUP_MAX_AGE_HOURS` and a week ("A smaller RPO"), so it keeps erased
personal data past `BACKUP_KEEP_DAYS`. The daily run (and the weekly
base backup) fails and prints why in its output (above): the
destination could not be listed or its files not deleted. The prune
needs rsync 3.1 or later on both ends, not openrsync
(`--delete-missing-args`), and runs as the user the schedule runs as,
with that user's SSH key, as the copy does. Fix it and run
`deploy/compose/schedule.sh run backup` again; the alert ends at the
next scrape after a prune that succeeds.

#### PostgreSQL

`PostgresDown` (`page`): the exporter cannot reach PostgreSQL, so the
roles cannot either. `$COMPOSE ps postgres` and
`$COMPOSE logs --since 30m postgres`.

`PostgresConnectionsHigh` (`ticket`): client connections use over 80 % of
`max_connections` for 10 minutes. Each api replica opens up to
`DATABASE_MAX_CONNS` (30) and its relays 11, the work role its own pool.
See who holds them:

```sh
$COMPOSE exec postgres psql -U postgres -d aiyori -c "SELECT usename, state, count(*) FROM pg_stat_activity GROUP BY 1, 2 ORDER BY 3 DESC"
```

Many `idle in transaction` point at a stuck request; otherwise raise
`max_connections` in `deploy/compose/postgres/postgresql.conf` with
`POSTGRES_MEMORY` ("Sizing").

#### Certificate expiry

`CertificateExpiring` (`ticket`): a role's workload certificate ends in
under 7 days. `certs-renew` should have renewed it at 10 days:
`$COMPOSE ps certs-renew` and its log. `$COMPOSE up -d certs-renew`
renews what is due; every service reloads it.

`InternalCAExpiring` (`ticket`): the internal CA ends in under 28 days;
it should have rolled over 60 days before its end. `certs-renew`'s log
says why not (it refuses a CA whose key is not its certificate's). With
`certs-renew` running again it rolls over at once; if the CA ended,
"Replace the CA" under "Certificates and their rotation". On Kubernetes,
cert-manager renews the CA 30 days before its end: `kubectl -n aiyori
describe certificate` for the CA's.

`PublicCertificateExpiring` (`ticket`): the certificate web serves for
`PUBLIC_HOST` ends in under 14 days. Caddy renews an ACME certificate a
month before its end; `$COMPOSE logs web | grep -i acme` shows why it
did not (DNS, port 443 not reaching web, the CA's rate limit). A
certificate the operator provides (`PUBLIC_TLS` naming files) is
replaced by the operator. Caddy's internal CA (`PUBLIC_TLS=internal`)
renews every few hours and raises no alert.

`PublicTLSFails` (`page`): web does not complete a TLS handshake for
`PUBLIC_HOST`. `$COMPOSE ps web` and `$COMPOSE logs --since 30m web`.

#### An exporter is down

`ExporterDown` (`ticket`): an exporter does not answer the scrape for 10
minutes, so the alerts on what it measures cannot fire.
`$COMPOSE ps` and `$COMPOSE logs --since 30m <job>` (the job is the
service's name); `$COMPOSE up -d <job>`.

#### Client errors

`ClientErrors` (`ticket`): signed-in browsers reported over 20 failures
of the web app in 15 minutes (`aiyori_client_errors_total`, kinds
`error`, `rejection`, `boundary`, and `refused` for reports over the
limits of 30 a minute per session and 60 for everyone). The api logs each
failure (kind, name and scrubbed message) once every 10 minutes per
replica as a `client error` line, with the stack, the page's path and
release and `failed_request_id`, the request id of the API call that
caused it, if any, which finds that call's own lines; the repeats are
only counted. Find them with
`$COMPOSE logs --since 1h api | grep "client error"`. The api scrubs
quoted text, addresses, identifiers and queries before it logs, and logs
no one's name. A page of an older release than the server's is the usual
cause (the update dialog); otherwise it is a bug of the web app. Many
`refused` and few lines: one failure on every page; the lines name it.

#### Mail failing

`MailFailing` (`ticket`): for 10 minutes on end, more than half of the
mails of the last 30 minutes failed, at least 3 of them
(`aiyori_mail_sends_total`, result `failed` against `sent`). It fires
about 10 minutes after the failures start, and clears once half of the
mails of the last 30 minutes go. A recipient the server refuses (5xx,
result `refused`) is a wrong address, not a failing server, and counts
for neither side: a digest tries it again the next day at the earliest,
the person reads why in their notification settings, and the api logs
`the mail server refused an address` with their id and the answer. While it fires, invitations, recoveries, notices and
digests do not arrive; Alertmanager's own mail may go through the same
server, so look at the alerts after you change the mail settings.

Find the cause with `$COMPOSE logs --since 1h api | grep -i mail`:

- `dial tcp …: i/o timeout`: the port is blocked (see "Web push and the
  email digest": use 587 or the provider's other port).
- `smtp: auth`: `SMTP_USERNAME` or `SMTP_PASSWORD` is wrong.
- `x509`: the server presents a certificate for another name than
  `SMTP_HOST`.

Fix `.env` and recreate the api. Invitations still
within their 5 attempts go by themselves; those whose mail failed show
"Mail not delivered" under People → Pending invitations, where an admin
sends each again.

### Traces

Traces are off by default. To send them, set in `deploy/compose/.env`:

```sh
COMPOSE_PROFILES=tracing                  # starts the collector service
TRACING_ENDPOINT=collector:4317           # where the api and the work role send
TRACING_UPSTREAM=traces.example.org:4317  # your trace backend (OTLP/gRPC)
TRACING_SAMPLE_RATE=0.05                  # share of requests traced, at most 0.1 (default 0.05)
```

Then `deploy/compose/deploy.sh start` starts the collector and recreates
the api and the work role with the endpoint. The collector forwards the
traces over `egress` to `TRACING_UPSTREAM`, verified against the
system's roots. Allow only the host's address at your backend. A role
whose collector is unreachable starts without tracing. Check that the
collector forwards:

```sh
$COMPOSE logs --since 10m collector     # export errors name the upstream
```

To turn traces off, remove the lines and run `deploy.sh start` again. On
Kubernetes the production overlay includes the component `tracing`,
which sets `TRACING_ENDPOINT`; set `TRACING_UPSTREAM` (and
`TRACING_SAMPLE_RATE`) in the overlay's `settings`, or drop the
component to leave traces off.

## Database access for an operator

The superuser is reachable only inside the container:

```sh
$COMPOSE exec postgres psql -U postgres -d aiyori
```

The PostgreSQL cluster belongs to one deployment of Aiyori. Clients that
follow conversations (browsers, API keys, MCP) resume from the oldest
transaction still running in the whole cluster (ADR 0032): a
transaction left open, in this database or in another of the same
cluster, makes them read the same changes again until it ends, and a
long one makes every client of every database repeat a growing part of
its changes. Aiyori's logins end their own transactions (`init.sql`: 5
minutes for the api, 20 for the work role, 30 seconds idle in one). Do
not put another application's databases into the cluster, and keep
long writing transactions out of it: an operator's `psql` session
ends its transaction before it leaves the prompt.

## Kill switches

A module that misbehaves (a webhook flood, a broken connector, a model
provider's outage) is switched off at once on every api and work
process, without a restart:

1. As an admin: Administration → Kill switches, or over the API or MCP
   `listSwitches` and `setSwitch` (`PUT /api/v1/workspace/switches/{name}`
   with `{"on": false}`). A name is a module (`integrations`) or one of
   its parts (`assistant.runs`, `assistant.web-search`,
   `assistant.connectors`, `assistant.sandboxes`). The audit log records
   `switch.changed`. `holds`, `encryption` and `invocations` have no switch:
   stopping them would lose a legal hold, lock members out of end-to-end
   encrypted conversations or leave agent calls without their log and
   grant; "Agents" says how to stop agents instead.
2. Without a working admin account, or to keep a switch off through
   restarts whatever admins set: `SWITCHED_OFF=integrations,assistant.runs`.
   api and work each read their own environment, so set it on both, and
   on every replica, then restart them. A name that is no switch (a typo,
   `holds`, a module a new release renamed) stops the start: take it out
   of the environment before such an upgrade. It refuses the module's
   requests (an incoming webhook flood gets 503) and holds back its
   periodic tasks and loop rounds, but its queues keep running: its
   queued jobs and events (outgoing deliveries among them) still run.
   To stop those, also switch it off as in step 1 as soon as an admin
   can sign in; that pauses its queues.

Every process reads the switches when a change commits (PostgreSQL
`NOTIFY`) and every `SWITCHES_REREAD` (5 minutes) besides; a read that
fails is retried with backoff.

While a module is off:

- its operations and endpoints answer `switched-off` (503) with
  `Retry-After`; calls of the work role to its internal routes go on, so
  runs under way finish;
- its queues are paused (River, in the database) and its events wait in
  their order; its periodic tasks and the rounds of its background loops
  wait; all run once it is on, and what is under way finishes;
- its slash commands, assistant tools and MCP tools are not offered;
  `describe_api` says that its module is switched off;
- `delivery` still mails invitations and account recoveries, which
  create or restore access; `groups` changes no membership by a
  sign-in's group claim until it is on and the person signs in again.

What deletes data at its time to live runs whatever a switch says:
assistant workspaces and run keys that expired, purged custom emoji,
ended demo visits, the webhook and share delivery logs, decided
confirmations, and what imports gave messages that are gone. Personal
data goes at its time.

Queues follow the switches in the database only. `SWITCHED_OFF` is one
process's: it refuses that process's requests and holds back its rounds
and periodic tasks, but pauses no queue, which every process shares. The
switches resume only the queues they paused (`switches.paused_queues`):
a queue you paused by hand stays paused. A queue the switches paused is
resumed when its module goes back on, even if you also paused it by hand
meanwhile.

What others send to it is not kept: an incoming webhook, a SCIM request
or a Google push notification gets the 503 and its sender tries again on
its own schedule, then drops it. Switch it on the same way.

## Outbound connections

The api, the work role, `sandbox-proxy` and, with the profile `tracing`,
the collector are the only services on the `egress` network, which has a
route out. The rules every call follows are in
[Security, Outbound connections](../docs/explanation/security.md#outbound-connections)
and `docs/adr/0013-egress.md`. A firewall in front of the host that
allows only listed hosts needs these:

| Calls | From | Hosts and ports |
|---|---|---|
| Model providers | work | `anthropic`: `https://api.anthropic.com:443`; another provider: the base URL of its rho-llm preset |
| Integrations | api | the hosts owners typed in, https on 443 or the URL's port; an admin's listed internal hosts |
| Single sign-on (docs/explanation/sign-on.md) | api | each provider's issuer and the endpoints its discovery names (token, keys); for Google also its userinfo endpoint `openidconnect.googleapis.com`, https |
| Google profile pictures | api | `lh3.googleusercontent.com` and its siblings `lh<n>.googleusercontent.com`, https |
| Connectors (docs/explanation/agent-tools.md) | api, work | the catalog's MCP servers and A2A agents and their authorization servers, https, public addresses |
| Link previews, shared channels (docs/explanation/shared-channels.md) | api | linked pages; each partner instance, https, public addresses |
| Assistants' web pages (docs/explanation/agent-tools.md#the-workspace) | work | the pages `web_fetch` reads, https, public addresses; `AI_WEB_SEARCH_URL`, which may be private, as its one listed host, without redirects |
| GIF search | api | `api.giphy.com` and `media.giphy.com` on 443, once an admin enabled it |
| Web push | api | the browsers' push services on 443 |
| Mail | api | `SMTP_HOST` on `SMTP_PORT` |
| Meeting tools (Zoom) | api | `zoom.us` and its subdomains, `api.zoom.us`, https |
| Meeting tools (Google Meet) | api, work | `oauth2.googleapis.com` (token, revoke) and `meet.googleapis.com`, https |
| Google Calendar, Drive, Docs, Sheets, Slides and a person's Gmail | api | `www.googleapis.com` (Calendar, Drive and its uploads), `docs.googleapis.com`, `sheets.googleapis.com`, `slides.googleapis.com`, `gmail.googleapis.com` (a person's mail, drafts, sending, labels), https |
| Meeting tools (Google Meet transcripts) | api | `workspaceevents.googleapis.com` (subscriptions) and `www.googleapis.com` (Google's keys for the push tokens), https |
| Traces | collector | `TRACING_UPSTREAM`, which may be private |

**Private addresses.** The dialers refuse private and metadata
addresses (ADR 0013), but `egress` itself is a plain Docker bridge:
at the network level its members reach the host, its LAN and the cloud
metadata service. Docker has no per-network setting against that, so
every Compose host adds these rules (iptables; keep them with
`iptables-persistent` or the distribution's equivalent), allowing first
each internal host the stack must reach (`SMTP_HOST`, a private
`AI_WEB_SEARCH_URL` or `TRACING_UPSTREAM`, an admin's listed internal
hosts), one line each:

```sh
egress=10.213.5.0/24
for net in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 169.254.0.0/16 127.0.0.0/8; do
  sudo iptables -I DOCKER-USER -s "$egress" -d "$net" -m conntrack --ctstate NEW -j DROP
done
sudo iptables -I DOCKER-USER -s "$egress" -d "$egress" -j RETURN                       # the members among themselves
sudo iptables -I DOCKER-USER -s "$egress" -d 192.0.2.25 -p tcp --dport 587 -j RETURN   # e.g. SMTP_HOST:SMTP_PORT
sudo iptables -I INPUT -s "$egress" -m conntrack --ctstate NEW -j DROP                 # the host itself
# PUBLIC_URL: the api and sandbox-proxy (a script allowed to reach Aiyori)
# call the instance's own address, which resolves to this host. Docker
# turns a call to the published port into one to web (10.213.13.0/24,
# port 8443); its userland proxy, where it answers, takes it on the host.
sudo iptables -I DOCKER-USER -s "$egress" -d 10.213.13.0/24 -p tcp --dport 8443 -j RETURN
sudo iptables -I DOCKER-USER -s "$egress" -d 10.213.13.0/24 -p udp --dport 8443 -j RETURN
sudo iptables -I INPUT -s "$egress" -p tcp --dport 443 -j ACCEPT                       # PUBLIC_PORT
```

Behind Traefik the calls to `PUBLIC_URL` reach Traefik instead: in place
of the two `DOCKER-USER` lines for web, allow
`-d <address> -p tcp --dport <port> -j RETURN` with Traefik's address on
the network through which it publishes 443 and the container port 443
maps to, and keep the `INPUT` line:

```sh
docker inspect -f '{{json .NetworkSettings.Networks}}' <traefik>   # its address on each network
docker port <traefik>                                              # its published ports
```

Docker DNATs a published port to the container's address on that
network, not to `TRAEFIK_ADDRESS` on `TRAEFIK_NETWORK`, before
`DOCKER-USER` sees the
call, and that private address (172.16.0.0/12 or 192.168.0.0/16) is one
the rules above drop. A `PUBLIC_HOST` that resolves
elsewhere (a load balancer in front) needs none of the `PUBLIC_URL`
lines.

`-I` puts each rule first, so the allowing lines, added last, come
before the drops. Try them once on a test host before a production one:
`sudo iptables -L DOCKER-USER -n` lists them; mail (an invitation),
every listed internal host and a link preview of the instance's own
address (`PUBLIC_URL`) still work.

**Retries.** A webhook's, a slash command's and a shared channel's
delivery that fails is tried six times within about half an hour, each
after a random wait up to 30 seconds doubling, or after the wait the
receiver's `Retry-After` asks for (at most an hour). A receiver, one
integration or share at its URL, that failed five calls in a row is not
called for about a minute (30 to 90 seconds): its deliveries wait
without using up their tries and without a new entry in the channel's
log at each pause. A delivery that still waits a day
(`egress.MaxPausedAge`) after it was queued fails; the log shows "the
receiver stayed down for a day".

Outside services reach back to `PUBLIC_URL`, so it must be the address
people use:

- **Single sign-on.** A provider on a private address (Keycloak) needs
  its host and port listed under Administration → Internal hosts
  (`allowInternalHost`).
  Register each provider's `redirectUrl` and `backChannelLogoutUrl`
  (`listSignOnProviders`) at the provider. When the provider's keys
  cannot be fetched (its `jwks_uri` fails, redirects where the egress
  guard refuses, or is larger than 1 MiB), its back-channel logouts are
  answered 503 and the api logs the warning "a back-channel logout is
  answered 503, the provider's keys could not be fetched", at most once a
  minute per provider, with the provider and the cause in
  `error_message`; until it is fixed, the provider's logouts end no
  session.
- **Connectors.** Their authorization servers send the browser back to
  `PUBLIC_URL/connectors/callback` and identify Aiyori by
  `PUBLIC_URL/api/v1/connector-client`.
- **Shared channels.** The partner must reach
  `PUBLIC_URL/api/v1/channel-shares/connect` and `.../events`.
- **Zoom.** Create a user-managed general app in the Zoom App Marketplace
  with the user-level granular scopes `user:read:user` and
  `cloud_recording:read:list_recording_files`, not their `:admin`
  variants. Register `PUBLIC_URL/meetings/callback` as its redirect URL.
  Subscribe its event `recording.transcript_completed` at
  `PUBLIC_URL/api/v1/meeting-events/zoom`. Enter its client ID, client
  secret and secret token under Administration → Meeting tools (`setMeetingApp`). Cloud recording with audio transcripts must be
  on for the accounts that sign in.
- **Google Meet.** People connect their own Google accounts under
  Settings → Connectors, and Google sends the browser back to
  `PUBLIC_URL/connectors/callback`;
  register it as the redirect URI of the organization's OAuth client
  (type Web application, scope `meetings.space.created`, the Google
  Meet REST API enabled). Enter its client ID and client secret under
  Administration → Google Workspace (`setConnectorInstallationApp` on
  the built-in connector `google`).
- **Google Meet transcripts.** Google's Pub/Sub pushes each event of a
  call started with `/meet` in a channel to
  `PUBLIC_URL/api/v1/meeting-events/google`, from Google's addresses, with an
  OIDC token for that URL issued to the push subscription's service
  account. Set up the topic (Meet's
  `meet-api-event-push@system.gserviceaccount.com` as publisher), the
  push subscription and its service account as
  [Google Workspace](../docs/how-to/administer/google-workspace.md#setup)
  says, and enter the topic and the account under Administration →
  Google Workspace (`setMeetingCallSettings`). A firewall in front of
  the host lets Google reach that path; no key file is stored.

An internal host is listed by an admin (`allowInternalHost`,
Administration → Internal hosts); sign-on and admins' integrations use
the one list. A refused call
shows in the delivery log as "address refused by the egress rules". Check
the network from the host:

```sh
docker network inspect aiyori_egress --format '{{.Internal}} {{range .Containers}}{{.Name}} {{end}}'
# false aiyori-api-1 aiyori-work-1 (aiyori-collector-1, and aiyori-sandbox-proxy-1 with the profile sandbox): only these, with a route out
```

## Demo mode

A demo instance lets anyone try Aiyori without an invitation. Each visitor
gets an account that is erased with everything it did when the visit
ends. What demo mode guarantees:
[Security, Demo mode](../docs/explanation/security.md#demo-mode). Its
variables:
[Configuration, Demo mode](../docs/reference/configuration.md#demo-mode).
No public demo instance is run.

Demo mode lives only in `deploy/compose/demo.yaml`, added to
`compose.yaml`. It changes the settings of the api and the work role and
web's membership of the network `demo` (`demo_test.go` checks this).

Run a demo on a host of its own, or locally under a Compose project of its
own (`make demo-up` uses `-p aiyori-demo`), never on a workspace's
volumes. Demo mode needs `STORAGE=disk`: the reset empties the
attachments' directory.

```sh
DEMO="deploy/compose/compose -p aiyori-demo -f deploy/compose/demo.yaml"
deploy/compose/secrets.sh deploy/compose/.state
eval "$DEMO up -d --wait"
# The seed trusts Caddy's local CA; with PUBLIC_TLS the file stays empty.
eval "$DEMO exec -T web cat /data/caddy/pki/authorities/local/root.crt" >deploy/compose/.state/caddy-root.crt || : >deploy/compose/.state/caddy-root.crt
eval "$DEMO run --rm demo demo"            # reset and seed once
eval "$DEMO --profile demo up -d demo"     # then every DEMO_RESET_INTERVAL
```

`make demo-up` does the same on a development machine. `make demo-reset`
resets at once, `make demo-down` stops the demo and `make demo-clean`
deletes its data. `DEMO_RESET_INTERVAL` sets how often the demo service
resets (default `24h`, the first after one interval).
`AI_PROVIDER=scripted`, the default in demo mode, answers without a key.
For the real model, set a provider and fill `ai_organization_key` as on a
test host ("The fallback key of a test host").

For the operator:

- The reset runs as the schema owner (`aiyori_migrate`). It empties the
  database and the attachment files, then seeds the workspace through the
  public API (`internal/modules/demo/internal/seed`).
- `demo.yaml` does not turn off mail: leave `SMTP_HOST` empty on a demo
  host.
- With a real AI key, mentions send conversation text to the provider.
  Tell visitors so on the demo's own page. The key stops at
  `DEMO_AI_LIMIT`.

## Kubernetes

The same release runs on a cluster from `deploy/kubernetes/` (ADR 0021).
`kubernetes_test.go` and its siblings keep it equal to `compose.yaml`.
What differs:

- the api, the work role and web run several replicas;
- PostgreSQL and the attachments' bucket are outside the cluster, Redis
  too in the production overlay; an instance on a shared platform and
  the dev overlay run Redis in their namespace ("Many instances on one
  platform");
- scripts and the browser run in sandbox namespaces whose admission
  policies do what `docker-proxy` does on a host ("Sandboxes").

**The cluster needs:**

- Kubernetes 1.36 or later (MutatingAdmissionPolicy) and cert-manager
  1.21;
- a network plugin that enforces NetworkPolicies (kind's, Calico,
  Cilium);
- a load balancer for TCP and UDP 443 (UDP is HTTP/3);
- a storage class for Prometheus's volume;
- 4 GiB of node disk per api replica for its spool, an emptyDir at
  `STORAGE_SPOOL_DIR`. The kubelet evicts a replica that passes it; raise
  the emptyDir's `sizeLimit` when `IMPORT_MAX_ARCHIVE_MB` is above 4096;
- for production, External Secrets with a `ClusterSecretStore` named
  `aiyori`.

The namespace enforces the `restricted` pod security standard.

**Probes** of the api and the work role. `aiyori health` asks the
internal port's `/ready`, which answers 503 while PostgreSQL or Redis
cannot be reached; the startup and readiness probes ask it, so a replica
takes traffic only once it reaches both, and an outage takes every
replica out of the Service until its connections are back, without a
restart. `aiyori health --live` asks `/health`, which answers as long as
the process does; the liveness probe asks it, so the kubelet restarts a
replica that hangs, never one that waits for its database. Compose's
healthcheck asks `/ready` too; Compose restarts no unhealthy container.

`KUSTOMIZE` stands for
`go tool -modfile=tools/go.mod kustomize build --load-restrictor LoadRestrictionsNone`,
run from the repository root. The builds read the alert rules and the
collector's, PostgreSQL's and Redis's configuration from `deploy/compose/`.

### The production overlay

`deploy/kubernetes/overlays/production/` is an example. Copy it to an
overlay of the cluster's own beside it (`overlays/<cluster>`) and replace
every example value:

| Where | What |
|---|---|
| `images` | the release's images by digest ("Install and upgrade") |
| `replicas` | api, work and web; two or more each, so a drained node never takes all of one |
| `settings` | `PUBLIC_HOST` and `PUBLIC_URL` (`https://<host>`, port 443); `PUBLIC_TLS` the files of `public-tls`; `SECURITY_CONTACT` as on a Compose host; `TRUSTED_PROXIES` the cluster's pod network; `STORAGE=s3` and `STORAGE_S3_*`; `AI_PROVIDER`; `SMTP_*`, `MAIL_RECIPIENT_ALLOWLIST` and `ALERT_MAIL_TO` as on a Compose host; `TRACING_UPSTREAM`, or drop the component `tracing` |
| `public-tls.yaml` | the public name and the cluster's ACME `ClusterIssuer` with a DNS-01 solver (web serves only 443) |
| `external.yaml` | `externalName` of PostgreSQL and Redis, and their addresses and ports in the two egress policies |
| `patches`, `sandbox/` | the API server's address in place of the example `10.0.0.10/32`, in both (below); `sandbox/`'s RuntimeClass ("Sandboxes"); `SANDBOX_INTERNET_PROXY` and `sandbox-proxy`'s `clusterIP`, a free address of the service range, the same in both |

The API server's address is what the OpenSandbox servers and their
controller may reach of it. Use the endpoint of the `kubernetes` Service,
not its cluster IP, as `<address>/32`, one `ipBlock` per address:

```sh
kubectl get endpoints kubernetes -o jsonpath='{.subsets[*].addresses[*].ip}:{.subsets[*].ports[*].port}'
```

A port other than 6443 goes into the same policies. `deploy.sh` refuses
an overlay that still has the example address.

PostgreSQL and Redis outside the cluster must be configured as Compose's
(`deploy/compose/postgres/`, `deploy/compose/redis/`):

- PostgreSQL 17 or later (the image runs 19): `init.sql` sets
  `transaction_timeout`, which older servers refuse;
- TLS 1.3 only, with the server certificate cert-manager issues into
  `certs-postgres` and `certs-redis` (names `postgres` and `redis`);
- client certificates of the internal CA (`ca.crt` of any `certs-*`
  Secret) and no password login;
- PostgreSQL maps the common name to the login by `pg_ident.conf` and
  runs `init.sql`, and again after a release that changes it (its
  logins and their timeouts); it serves this deployment alone (Database
  access for an operator); Redis reads `redis_users_acl`.

CloudNativePG does this with `serverTLSSecret`, `serverCASecret` and
`clientCASecret` pointing at those Secrets. A managed service that cannot
authenticate by client certificate cannot be used. Copy the two Secrets
to a server outside the cluster after each renewal (every 60 days).

**Secrets.** One Secret per key, named after it with dashes
(`audit-chain-key` holds `audit_chain_key`), read from the store under
`aiyori/<file name>` by the component `external-secrets`. `deploy.sh`
creates every key `deploy/compose/secrets.sh` makes that the store
lacks and writes it there, never replacing one ("Install and upgrade");
the store's credentials must allow External Secrets to write. Put the
bucket's secret key into the store yourself, as
`aiyori/storage_s3_secret_access_key`. `redis_exporter_passwords` is
derived from `redis_exporter_password` and stays out of the store: the
component renders it. Back the keys up as on a Compose host. The older
keys (`audit_chain_keys_older`, `secrets_keks_older`,
`ai_keys_private_keys_older`) and the former `ai_keys_kek` and
`ai_keys_keks_older` hold `none` until a rotation. Without a
store (a dev cluster), `deploy/kubernetes/secrets.sh <dir> <namespace>`
creates the Secrets from the same files.

### Install and upgrade

Before the first deploy, the overlay names the cluster's API server
address ("The production overlay"). Check the release with the same checks as a Compose host, which write
the three images by digest into `images.checked`, keep the verified
`deploy/` bundle beside it and never run what the release holds. Then set the
images from that file in the cluster's overlay and deploy from a
checkout of the release's tag, whose `deploy/upgrade.env` is the
release's (`deploy.sh` builds with its `tools/go.mod`); keep the
file with the cluster's records for "Roll back on a cluster":

```sh
dir=$(mktemp -d)
deploy/compose/deploy.sh verify vX.Y.Z "$dir"
image() { sed -n "s/^$1=//p" "$dir/images.checked"; }
(cd deploy/kubernetes/overlays/<cluster> && go tool -modfile=../../../../tools/go.mod kustomize edit set image \
  "aiyori=$(image AIYORI_IMAGE)" "aiyori-web=$(image AIYORI_WEB_IMAGE)" "aiyori-postgres=$(image AIYORI_POSTGRES_IMAGE)")
deploy/kubernetes/deploy.sh deploy/kubernetes/overlays/<cluster> vX.Y.Z
```

`deploy.sh <overlay> vX.Y.Z` and `cluster.sh` take a release only, never
a pre-release ("Pre-releases"): `CLUSTER` names a release, which a
cluster's part at its pre-release does not reach.

`deploy.sh <overlay> vX.Y.Z` runs the release's sequence without a
person (ADR 0034):

1. it reads the release's `deploy/upgrade.env` and the version the
   namespace runs (its record, step 6; a namespace deployed before the
   record by the `:vX.Y.Z` tag of its api's image, or for an image pinned
   by digest alone by `RUNNING=vX.Y.Z`, which the operator states; without
   either it counts as older than `STOP`): a namespace older than
   `FROM` is refused before anything changes, one older than `STOP` has
   its api and work role stopped in step 4, which needs the overlay's
   Job `backup` (an instance on a shared platform has one) and
   `BACKUP_IDENTITY` naming the backup key's identity file, which a
   failure decrypts the backup with ("Backup and restore"): before
   anything changes it checks that the identity's key is one of
   `backup-recipients`, that `age` and `age-keygen` are installed, and
   that the credential may get and create `pods/exec` and `pods/attach`
   in the instance's namespace; for another
   overlay, back the database up ("Backup and restore") and run with
   `BACKUP_TAKEN=yes`, and a failure once `migrate` began leaves the api
   and the work role stopped for that backup's restore. An overlay whose
   `sandbox/` leaves the cluster's part to the platform is refused while
   the cluster's record is older than `CLUSTER` in
   `deploy/kubernetes/upgrade.env` ("Many instances on one platform");
2. the overlay's `sandbox/`, and waits for the OpenSandbox controller;
3. everything but the Jobs and the api, work and web Deployments; every
   key the ExternalSecrets read that the store lacks, generated as
   `secrets.sh` does and written only where the store has none
   (`PushSecret`, never replacing a key); Redis again when its ACL
   changed; the overlay's `platform/` Job `provision` in the platform's
   namespace (an instance on a shared platform);
4. the stop, then the Job `backup`;
5. the Jobs `migrate` and `rekey`, then the three Deployments, which
   replace their pods one at a time; the Job `audit-verify` against the
   head kept last, and `first-admin` where the overlay has it;
6. the CronJob `audit-verify`, the same check on the first of each month,
   and the record: the version, the new head and the applied manifests,
   and the same of the release before for "Roll back on a cluster", as
   the ConfigMap `release` of the namespace, or, for an instance on a
   shared platform, as `release-<instance>` in `aiyori-platform`. An
   instance's namespace is its tenant's to write; a record there could
   steer what `deploy.sh` applies with the platform's credential.

`deploy.sh` applies only objects in the instance's namespace and its
sandbox namespaces, and no cluster-scoped kind but those namespaces;
anything else refuses the overlay or the recorded manifests. Each Job is
deleted and created anew, and its log is printed when it fails. A
failure before step 4 changes nothing that runs, one before `migrate`
starts the stopped roles again. Once `migrate` began `deploy.sh` goes
back by itself: when it stopped the release before, the Jobs `reset`
(`aiyori provision -reset` in the platform's namespace) and `restore`
put the backup's database back first, decrypted on the machine that
runs `deploy.sh`; then it applies the recorded
manifests and waits for the rollouts. A
failed restore leaves the api and the work role stopped ("Roll back on a
cluster"). Without a version `deploy.sh` runs the same steps without the
check of step 1 and without a stop, and records the release that ran
while the api's image stays, else the version its image is tagged with;
an image by digest alone names none, which it says: give the version. A step that release notes name
beyond these is a gap of the release.

The first admin: `FIRST_ADMIN_EMAIL` in the overlay's settings and the
Job `first-admin` (components/instance has it) invite once, while the
workspace has no enabled admin, and mail the link to that address
through `SMTP_*`; it is in no log, pod status or event. When the mail
fails the release still runs and the next deploy invites again.
Without that Job (whoever may `exec` in the namespace is an operator):
`kubectl -n aiyori exec deploy/api -- /aiyori invite -email you@example.org -role admin`.

Verify: `deploy.sh` checked the rollouts and the audit chain; then the
health endpoint through the public name, the version every pod reports,
and no alert firing:

```sh
curl --fail https://<host>/api/v1/health
```

### Roll back on a cluster

A failed deploy goes back by itself ("Install and upgrade"), also one
that is stopped: by Ctrl-C, the end of its terminal or of its CI job. Once
nobody reads its output, the way back is written to
`deploy/kubernetes/.state/deploy.log`. To go back from a release that
deployed:

```sh
export BACKUP_IDENTITY=/path/to/aiyori-example-backup.key   # needed after a stop
deploy/kubernetes/deploy.sh rollback <overlay>
```

It reads the record of the last upgrade ("Install and upgrade", step 6),
so it runs from the checkout of either release and applies the manifests
that ran before, not the overlay's; set the overlay's images back in the
same change, or the next deploy brings the newer release again:

1. when the newer release had stopped the one before (its `STOP`), it
   stops the api and the work role and puts the database of the Job
   `backup` back, as the way back of a failed deploy does; what happened
   since the upgrade is lost. Otherwise the older release runs on the
   newer schema, and going back to one before 0.5 closes the open
   anonymous polls first (docs/explanation/documents-and-polls.md);
2. it applies the recorded manifests and waits for the rollouts;
3. it verifies the audit chain, after a restore against the head kept
   before the upgrade, else against the last one, and records the
   release. A chain that does not verify is an incident ("Audit log"); the
   release runs.

It refuses, before anything changes, when the record names no way back:
the upgrade was deployed by the `deploy.sh` of 0.5.0 or older, was
rolled back already, or a later deploy's Job `backup` replaced the
backup it needs. Where no release was stopped, deploying the older
release (`kustomize edit set image` as in "Install and upgrade", with the
images of its `images.checked`, and `deploy.sh <overlay> vX.Y.Z`) goes
back too; `deploy.sh` refuses that for a release the upgrade had
stopped. An overlay without the Job `backup` restores the provider's
backup first, with the api and the work role at zero replicas, then:

```sh
DATABASE_RESTORED=yes deploy/kubernetes/deploy.sh rollback <overlay>
```

**The restore**, of a failed deploy, of `rollback` and of `restore`
("Backup and restore on a cluster"), decrypts the dump on the machine
that runs `deploy.sh`; the identity never enters the cluster. The Job
`restore-check` checks the backup's checksums, decrypts the whole dump and
reads its table of contents, so a wrong identity or a broken backup stops
before the Job `reset` drops the database. The Job `restore` waits ready
before the reset, so a pod that cannot start leaves the database as it
was. Until the reset starts, every failure deletes both Jobs; once it
started, nothing does: a failure, a timeout, an attach that ends (an idle
connection is cut while `pg_restore` builds indexes) or an interrupted
`deploy.sh` leaves them, and `deploy.sh` says that the database was
dropped, the Job's state and the command that goes on:

```sh
kubectl -n <namespace> wait --for=condition=complete job/restore --timeout=12h
kubectl -n <namespace> logs -f job/restore
DATABASE_RESTORED=yes deploy/kubernetes/deploy.sh restore <overlay>   # or rollback, as it names it
```

A Job `restore` that failed is deleted (`kubectl -n <namespace> delete job
restore`) and the command run without `DATABASE_RESTORED`, which restores
from the start. While a Job `restore` is there that has not completed,
`deploy.sh` refuses.

A dump that streams and restores longer than about 12 hours needs a
larger `activeDeadlineSeconds`, patched in the overlay on both Jobs. It
crosses the network to the operator's machine twice. The reset ends the
sessions of the instance's own logins; a session of any other role (an
operator's `psql`) makes it fail and leaves the database open: end that
session and run the command again.

### Backup and restore on a cluster

The targets of "Backup and restore" hold. A backup on a cluster holds:

1. the database, by its server's own backup: continuous archiving with
   point-in-time recovery (CloudNativePG's or the provider's), or a daily
   `pg_dump` of the database `aiyori` as `backup.sh` makes it, encrypted
   with `age -R` to the backup key before it leaves the cluster;
2. the bucket, by its versioning or replication;
3. the keys, in the secret store, apart from both.

Unlike a Compose host's, these backups do not carry the keys: the keys
live in the store, not in the cluster, and the rollback dump in the
volume `backups` (below) is restored with the keys the store holds then,
which `deploy.sh` never replaces. So a retired key stays in the store's
history, or as a copy beside the backup key, until the last backup
taken before its removal expires.
Certificates and Prometheus's data need none. Restore the database into
its server (with `init.sql`'s logins), the bucket's objects and the keys.
Then deploy a release at least as new as the backup and say that the
database was restored, so the audit chain is verified from its start and
the head kept before stays in the record as `replaced-audit-head`:

```sh
DATABASE_RESTORED=yes deploy/kubernetes/deploy.sh deploy/kubernetes/overlays/<cluster> vX.Y.Z
```

Without it a restored database fails the check against the head kept
last, as a truncated chain does.

A restore test runs `pg_restore` of a dump into a throwaway PostgreSQL of
`aiyori-postgres`, as `restore-test.sh` does on a Compose host.

The Job `backup` of an overlay that has it (instance overlays) keeps the
rollback point of the last deploy in the volume `backups`, as `backup.sh`
writes a backup on a Compose host: `last/database.dump.age`, the dump
encrypted with age to the overlay's ConfigMap `backup-recipients`
(`backup-recipients.txt`, one age public key `age1...` per line, as
`.state/backup-recipients.txt`; SSH and plugin keys are not supported), `last/versions.txt` and
`last/SHA256SUMS`. `pg_dump` writes only into age, so no plaintext
reaches the volume, its snapshots or a copy of them. Give each instance
a key pair of its own (`age-keygen` on the operator's machine, an
identity without passphrase, which `age-keygen -y` reads) and keep
the identity with the other backup keys, never in the cluster or its
secret store: `deploy.sh` refuses an overlay without a key (plain
LF lines, no trailing spaces), and an upgrade that stops the release
before without `BACKUP_IDENTITY` whose key is one of them. The
restore after a failed upgrade ("Install and upgrade") and by hand
("Roll back on a cluster") decrypt on the operator's machine. The volume
holds one backup, replaced by the next deploy: it is a rollback point, not
the daily backup above. `deploy/kubernetes/deploy.sh restore <overlay>`
puts it back under the release that runs, which migrates it, and verifies
the audit chain against the head kept when it was taken.

The credential that runs `deploy.sh` applies the overlay, runs its Jobs
and writes the monthly CronJob `audit-verify` and the event
`AuditAnchorWaived`: `get`, `create` and `patch` on `cronjobs` of `batch`
and on `events` in the instance's namespace. Without these rights the
deploy succeeds and names what is missing. For an instance
with the Job `backup` it also needs `get`
and `create` on `pods/exec` and `pods/attach` in the instance's
namespace `aiyori-<instance>` alone, for the Jobs `restore-check` and
`restore` (kubectl 1.30 and later open exec and attach over WebSockets,
which the API server authorizes as `get`, older ones as `create`);
never in `aiyori-platform` or a sandbox namespace, where exec would
reach the administrator's Jobs or the scripts' pods. `deploy.sh` checks
both verbs before it changes anything. On a shared platform it also
reads the cluster's record, `get` on the ConfigMap `cluster-release` in
`aiyori-platform` alone, which the cluster's part grants ("Many instances
on one platform"). With the deployer's account
(here the ServiceAccount `deployer` of `aiyori-platform`):

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata: { name: deployer-restore, namespace: aiyori-<instance> }
rules:
  - { apiGroups: [""], resources: [pods/exec, pods/attach], verbs: [get, create] }
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: { name: deployer-restore, namespace: aiyori-<instance> }
roleRef: { apiGroup: rbac.authorization.k8s.io, kind: Role, name: deployer-restore }
subjects:
  - { kind: ServiceAccount, name: deployer, namespace: aiyori-platform }
```

### Certificates and their rotation

- cert-manager issues every certificate of `certs.json` from the Issuer
  `internal-ca` and renews each 30 days before its end. A renewal reaches
  a pod's files within the kubelet's sync.
  `kubectl -n aiyori get certificates` shows each one's state.
- The CA renews 30 days before its five years end, with its key kept.
- A new workload: add it to `deploy/compose/certs.json` and a
  `Certificate` to `deploy/kubernetes/base/certificates.yaml`.
  `kubernetes_test.go` fails until both match.
- **Replace the CA** when a key may have leaked. Every workload gets a
  new certificate. The service is down for a restart. The external
  servers get their new `certs-postgres` and `certs-redis` and the new CA.

  ```sh
  kubectl -n aiyori delete secret ca
  kubectl -n aiyori wait --for=condition=Ready certificate/ca --timeout=5m
  kubectl -n aiyori get certificates -o jsonpath='{range .items[*]}{.spec.secretName}{"\n"}{end}' | grep '^certs-' | xargs kubectl -n aiyori delete secret
  kubectl -n aiyori wait --for=condition=Ready certificate --all --timeout=5m
  kubectl -n aiyori rollout restart deployment
  ```

### Key-encryption keys

`deploy.sh` runs the Job `rekey` after `migrate` and before the
Deployments, as on a Compose host ("Key-encryption keys"). A failed Job
stops the deploy with its log; the running release keeps running.

**Rotate** in the store. `secrets_kek`: put the old key as the first
line of `aiyori/secrets_keks_older` and a new one
(`openssl rand -hex 32`) into `aiyori/secrets_kek`. The AI keys' pair:
put the old private key first into `aiyori/ai_keys_private_keys_older`
(replacing `none`), and a new pair
(`openssl genpkey -algorithm x25519`, its public key with
`openssl pkey -pubout`) into `aiyori/ai_keys_private_key` and
`aiyori/ai_keys_public_key`. Without a store, change the files in
`<dir>/secrets` as on a Compose host and run
`deploy/kubernetes/secrets.sh` again. Then sync the Secrets, restart the
api and work, whose new pods open values under both keys, and deploy,
which re-wraps:

```sh
for k in secrets-kek secrets-keks-older ai-keys-public-key ai-keys-private-key ai-keys-private-keys-older; do
  kubectl -n aiyori annotate externalsecret "$k" force-sync="$(date +%s)" --overwrite
done
kubectl -n aiyori rollout restart deploy/api deploy/work
kubectl -n aiyori rollout status deploy/api && kubectl -n aiyori rollout status deploy/work
deploy/kubernetes/deploy.sh deploy/kubernetes/overlays/<cluster>
```

Once `kubectl -n aiyori logs job/rekey` shows no failure, remove the old
key from the store's older keys, sync and restart again; keep it in the
store's history or beside the backup key until the last backup taken
before expires ("Backup and restore"). After the
upgrade to the key pair, set `aiyori/ai_keys_kek` and
`aiyori/ai_keys_keks_older` to `none` the same way. A leak needs more
than a rotation (Key-encryption keys).

### Audit log and monitoring

`audit-cut` and `audit-verify` run in an api pod
(`kubectl -n aiyori exec deploy/api -- /aiyori audit-cut -anchor '<head>'`).
`audit-prune` is a Job with the cut from a ConfigMap; set its image as the
overlay's first:

```sh
kubectl -n aiyori create configmap audit-prune-cut --from-literal=cut='<the cut audit-cut printed>'
(cd deploy/kubernetes/audit-prune && go tool -modfile=../../../tools/go.mod kustomize edit set image "aiyori=$AIYORI_IMAGE")
kubectl -n aiyori apply -k deploy/kubernetes/audit-prune
kubectl -n aiyori wait --for=condition=complete job/audit-prune --timeout=10m && kubectl -n aiyori logs job/audit-prune
kubectl -n aiyori delete job/audit-prune configmap/audit-prune-cut
```

The CronJob `audit-verify` checks the chain on the first of each month
against the head the last deploy kept. `deploy.sh` makes it of the Job of
that name, so an overlay's changes hold for both. A check that fails starts
again until it verifies, and `AuditVerifyFailing` fires after an hour. The
head kept before stays in the record until a deploy's check passed; a
deploy that fails puts it back for the monthly one.

Monitoring is the Compose host's ("Monitoring"), with these differences:

- Prometheus scrapes every api and work pod (the headless Services
  `api-pods` and `work`, which name pods that are not ready too, and
  `audit-verify` while the check runs) and every node through `node-exporter`, a
  DaemonSet whose pods see their node as the container on a Compose host
  does: CPU, memory, load and the file system of the container runtime.
  The `restricted` standard lets no pod read more of a node; the
  cluster's own monitoring watches the rest.
- `postgres-exporter` and `redis-exporter` reach the servers outside the
  cluster as the roles do; the login `aiyori_monitor` comes from
  `init.sql` and `pg_ident.conf`, the user `redis-exporter` from
  `redis_users_acl`. Its password is `aiyori/redis_exporter_password` in
  the store, as the others; the ExternalSecret renders the Secret
  `redis-exporter-passwords` from it, the JSON map of Redis address to
  password that the exporter reads.
- An instance on a shared platform has none of this: the platform's
  monitoring scrapes it ("Many instances on one platform").
- `DiskAlmostFull` watches the nodes' file systems; the volumes of
  Prometheus and Alertmanager and the external servers' disks are the
  storage provider's to watch.
- `BackupTooOld` stays silent: no `backup.sh` runs on a cluster, and the
  Job `backup` before a deploy is a rollback point. The database
  server's or the provider's backups have their own monitoring.

```sh
q() { kubectl -n aiyori exec deploy/prometheus -- promtool query instant http://127.0.0.1:9090 "$1"; }
kubectl -n aiyori port-forward deploy/prometheus 9090   # then http://127.0.0.1:9090/consoles/golden-signals.html
```

### Sandboxes

Scripts and the browser run as on a Compose host: four OpenSandbox servers
(`opensandbox-1`, `-2`, `opensandbox-internet-1`, `-2`), one sandbox each
at a time, and `sandbox-proxy` (ADR 0021). A server creates a sandbox as a
`BatchSandbox` in `aiyori-sandbox` (offline) or `aiyori-sandbox-internet`.
OpenSandbox's controller in `aiyori-sandbox-system` makes its pod. In
those namespaces:
- Pod Security enforces `restricted`. The admission policy
  `aiyori-sandbox-pods` (`sandbox/cluster`) refuses every pod
  `docker-proxy` would refuse (ADR 0021) in each namespace labeled
  `aiyori.io/sandboxes`, with the values of the ConfigMap
  `sandbox-policy` in that namespace, and once more with the cluster's
  floor, the ConfigMap `sandbox-floor` in `aiyori-platform`
  (`sandbox/cluster/floor.yaml`): its RuntimeClass and capacity hold
  whatever a namespace's `sandbox-policy` says, which can only narrow
  them. A new image goes into both sandbox namespaces' `sandbox-policy`
  (`sandbox/namespaces/policy.yaml`), in the same release as the work
  role's. No Role of an instance's people or workloads covers its
  sandbox namespaces' ConfigMaps (`aiyori-<instance>-sandbox*`): only the
  deployer writes them.
- A ResourceQuota allows two sandbox pods per namespace, at most 4 cores
  and 8 GiB each. Set the kubelet's `podPidsLimit` to 256 on the nodes
  that run them.
- **Isolation.** Install gVisor (`runsc`) or Kata on those nodes, a
  RuntimeClass for it, and name it as `runtimeClassName` in
  `sandbox-floor` and `sandbox-policy`. The production overlay's
  `sandbox/` does both for gVisor. Without one, a sandbox shares the
  node's kernel: run only
  skills you trust there.
- A refusal shows in the controller's log and the BatchSandbox's events
  (`kubectl -n aiyori-sandbox get events`); the run fails.

### Many instances on one platform

A platform runs one instance per organization on shared infrastructure
(ADR 0034). `deploy/kubernetes/overlays/instance/` is the example of one
instance; the platform's own repository copies it per instance, and
`instance_test.go` keeps it inside its namespaces. Each instance has its
namespace `aiyori-<instance>`, its sandbox namespaces
`aiyori-<instance>-sandbox*`, its CA, keys, Redis and bucket, and its
database on the shared PostgreSQL cluster.

**Per cluster**, as its administrators (step 2 again with each release):

1. the namespace `aiyori-platform` with the Secret `admin-database-url`
   (`admin_database_url`: the administrator's libpq connection string
   to the maintenance database, `sslrootcert=/run/db-ca/ca.crt`), the
   ConfigMap `db-ca`, a NetworkPolicy that lets its Jobs reach the
   cluster alone, and one that denies every ingress to the namespace. Only
   the platform's operators read it; no instance's namespace holds the
   credential. The fences around what a tenant may create in its own
   namespace, which are the cluster's:
   - the API server's admission plugin `DenyServiceExternalIPs`, so no
     Service claims an external IP of another;
   - no `ClusterSecretStore` that an instance's namespace can name: an
     instance reads its keys through its own `SecretStore` (the overlay
     renders no other, `instance_test.go`), scoped in the store to its
     own path; a `ClusterSecretStore` the platform needs elsewhere
     carries `conditions.namespaces` that leave out every
     `aiyori-<instance>*`;
   - a StorageClass with the reclaim policy `Delete` for the instances'
     volumes, so a removed instance's data does not outlive it;
   - the instance's `ResourceQuota` (`components/instance-small`, sized
     to the small profile: its pods, the largest Job and the surge pods
     of every Deployment a deploy rolls, one load balancer, no node port,
     one volume). A larger instance sets its own with its replicas;
   - no Role of the tenant's writes `resourcequotas` or `limitranges` in
     its namespaces, which would lift the quota;
2. the cluster's part of the sandboxes, with each release before its
   instances (below): OpenSandbox's CRDs, the admission policies, which
   apply to every namespace labeled `aiyori.io/sandboxes`, each reading
   the `sandbox-policy` ConfigMap of its namespace and the cluster's
   floor `sandbox-floor` in `aiyori-platform`, whose `runtimeClassName`
   names the cluster's gVisor or Kata, and the Role and RoleBinding
   `deployer-cluster-release`, with which the instances' deployers `get`
   the ConfigMap `cluster-release` in `aiyori-platform` and nothing else
   there. The platform's repository keeps a copy of
   `deploy/kubernetes/overlays/cluster` with that name and its deployers'
   accounts as the RoleBinding's subjects (the example's second patch,
   one subject per account). No instance's RBAC covers `aiyori-platform`
   or an instance's sandbox namespaces beyond that read;
3. on the PostgreSQL cluster (17 or later, pgvector installed, TLS 1.3),
   which serves the platform alone, never a single-instance install
   ("The platform's own cluster", below): an administrator login with
   `CREATEDB` and `CREATEROLE`, no superuser, named unlike an instance
   or an instance's login (`provisioner_main`, not `admin` or
   `admin_app`; `-platform` refuses such a name, which it could not
   rotate away from later), and once as the superuser
   `ADMIN_DATABASE_URL='host=… user=postgres …' aiyori provision -platform -admin <administrator>`,
   which creates the groups, lets the administrator grant them, creates
   the platform exporter's login `aiyori_monitor` with `pg_monitor`, and
   makes the template `aiyori_template` with pgvector (a managed service
   whose administrator may create pgvector needs only the groups, which
   provisioning makes);
4. `pg_hba.conf`: certificate logins only, each to the databases of its
   instance, and the platform's exporter to the maintenance database,
   the whole subject mapped:

   ```
   hostssl samerole all 0.0.0.0/0 cert clientname=DN map=aiyori
   hostssl postgres aiyori_monitor 0.0.0.0/0 cert clientname=DN map=aiyori
   ```

   and `pg_ident.conf`, one line per workload for every instance. The
   regular expression is quoted: unquoted, PostgreSQL reads its comma as
   a second value and ignores the line. PostgreSQL sees the subject as
   RFC 2253 writes it, common name first (`CN=api,O=example`), which
   `instance_test.go` checks against the instance's certificates:

   ```
   aiyori "/^CN=api,O=([a-z][a-z0-9]*)$" \1_app
   aiyori "/^CN=work,O=([a-z][a-z0-9]*)$" \1_work
   aiyori "/^CN=migrate,O=([a-z][a-z0-9]*)$" \1_migrate
   aiyori "/^CN=audit-retention,O=([a-z][a-z0-9]*)$" \1_audit_retention
   aiyori "/^CN=postgres-exporter,O=platform$" aiyori_monitor
   ```

   The last line is the platform's exporter (step 7), whose certificate
   only the namespace `aiyori-platform` gets; no instance is named
   `platform`;

   `ssl_ca_file` is the CA of the ClusterIssuer `aiyori-db` (step 5)
   alone, never an instance's own CA: PostgreSQL checks every client
   against that one file, so a trusted instance CA could sign another
   instance's logins (ADR 0034). The server's own certificate comes from
   the platform's CA, which each instance trusts as `db-ca`;
5. certificates: cert-manager with its own approver off
   (`disableAutoApproval: true` in its chart; nothing is signed without
   a policy) and
   [approver-policy](https://cert-manager.io/docs/policy/approval/approver-policy/)
   as the only approver, bound with the verb `use` to cert-manager's
   controller, the only requester. A tenant may create any Certificate in
   its namespace, so every issuer gets a `CertificateRequestPolicy` that
   allows only what that namespace may hold:
   - the database's client CA, a `ClusterIssuer` named `aiyori-db` whose
     CA key stays in cert-manager's namespace: a namespace
     `aiyori-<instance>` gets only its own organization signed, for
     client authentication alone:

   ```yaml
   apiVersion: policy.cert-manager.io/v1alpha1
   kind: CertificateRequestPolicy
   metadata:
     name: aiyori-db
   spec:
     selector:
       issuerRef: { group: cert-manager.io, kind: ClusterIssuer, name: aiyori-db }
     allowed:
       commonName:
         required: true
         validations: [{ rule: "self in ['api', 'work', 'migrate', 'audit-retention'] || self == 'postgres-exporter' && cr.namespace == 'aiyori-platform'" }]
       subject:
         organizations:
           required: true
           validations: [{ rule: "cr.namespace == 'aiyori-' + self" }]
       usages: [digital signature, client auth]
     constraints:
       maxDuration: 720h
   ```

   - the public certificate's ACME `ClusterIssuer` (`letsencrypt`): only
     the instance's own name, `<instance>.<platform domain>` from its
     namespace, no other name. The rule uses only string concatenation:
     `aiyori-` + the name equals the namespace + `.<platform domain>`
     exactly for that name, and no wildcard matches, as no namespace
     holds a `*`. A customer's own domain is a policy of that instance's
     alone, selected by its namespace, or any tenant could have that
     domain signed:

     ```yaml
     apiVersion: policy.cert-manager.io/v1alpha1
     kind: CertificateRequestPolicy
     metadata:
       name: letsencrypt-<instance>
     spec:
       selector:
         issuerRef: { group: cert-manager.io, kind: ClusterIssuer, name: letsencrypt }
         namespace: { matchNames: [aiyori-<instance>] }
       allowed:
         dnsNames: { required: true, values: [chat.customer.example] }
         usages: [digital signature, key encipherment, server auth]
       constraints:
         maxDuration: 720h
     ```

     The platform's own names:

     ```yaml
     apiVersion: policy.cert-manager.io/v1alpha1
     kind: CertificateRequestPolicy
     metadata:
       name: letsencrypt
     spec:
       selector:
         issuerRef: { group: cert-manager.io, kind: ClusterIssuer, name: letsencrypt }
       allowed:
         dnsNames:
           required: true
           values: ["*"]
           validations:
             - rule: "('aiyori-' + self) == (cr.namespace + '.<platform domain>')"
         usages: [digital signature, key encipherment, server auth]
       constraints:
         maxDuration: 720h
     ```

   - the monitoring's CA (step 7), a `ClusterIssuer` `aiyori-monitoring`:
     only from the namespace `aiyori-monitoring`, only the URI
     `spiffe://aiyori-platform/monitor`, for client authentication:

     ```yaml
     apiVersion: policy.cert-manager.io/v1alpha1
     kind: CertificateRequestPolicy
     metadata:
       name: aiyori-monitoring
     spec:
       selector:
         issuerRef: { group: cert-manager.io, kind: ClusterIssuer, name: aiyori-monitoring }
       allowed:
         uris:
           required: true
           values: ["spiffe://aiyori-platform/monitor"]
           validations: [{ rule: "cr.namespace == 'aiyori-monitoring'" }]
         usages: [digital signature, client auth]
       constraints:
         maxDuration: 720h
     ```

   - each instance's own `Issuer`s, `selfsigned` and `internal-ca` (base),
     which sign only in their namespace: a policy whose selector names
     those two `Issuer`s and allows what `base/certificates.yaml` asks
     (its CA, and workload certificates with DNS names and a SPIFFE ID
     of the trust domain `aiyori`).

   No other `ClusterIssuer` exists on the cluster, and no account but
   approver-policy may approve a request;
6. the shared mail relay, which accepts each instance's sender and
   binds each SMTP login to its own `SMTP_FROM` (Postfix:
   `smtpd_sender_login_maps` with `reject_sender_login_mismatch`), so no
   instance sends as another;
7. the platform's monitoring in the namespace `aiyori-monitoring`, the
   only one of every instance (ADR 0034): one Prometheus and Alertmanager
   that mail datAInsights' on-call, the rules of
   `deploy/compose/prometheus/rules.yml`, and in `aiyori-platform` one
   `postgres-exporter` for the cluster as `aiyori_monitor` (certificate
   `CN=postgres-exporter,O=platform` of `aiyori-db`), with its default
   collectors: `pg_stat_statements` stays off, so no statement's text
   leaves the server. A CA of the monitoring alone (the cert-manager
   `ClusterIssuer` `aiyori-monitoring` of step 5, whose key stays in
   cert-manager's namespace) issues
   Prometheus a client certificate with the SPIFFE ID
   `spiffe://aiyori-platform/monitor`; every instance's ConfigMap
   `monitoring-ca` holds that CA. Prometheus finds the instances by
   Kubernetes service discovery and names each series after its
   namespace, so every alert carries the instance:

   ```yaml
   scrape_configs:
     - job_name: api # likewise work (9090) and redis-exporter (9121)
       scheme: https
       tls_config:
         ca_file: /etc/aiyori/instance-cas.pem # each instance's ca.crt alone
         server_name: api
         cert_file: /run/monitor/tls.crt
         key_file: /run/monitor/tls.key
       # An instance's endpoints are its tenant's to change: what they
       # return is bounded, so no instance can fill the platform's
       # Prometheus.
       sample_limit: 5000
       label_limit: 30
       label_name_length_limit: 128
       label_value_length_limit: 512
       body_size_limit: 10MB
       target_limit: 1000
       kubernetes_sd_configs: [{ role: pod }]
       relabel_configs:
         - source_labels: [__meta_kubernetes_namespace, __meta_kubernetes_pod_label_app_kubernetes_io_name, __meta_kubernetes_pod_container_port_number]
           regex: aiyori-[a-z][a-z0-9]*;api;9090
           action: keep
         - &instance
           source_labels: [__meta_kubernetes_namespace]
           regex: aiyori-(.*)
           target_label: instance_name
     # The monthly check of an instance's audit chain. Its pod declares no
     # port and listens on nothing: a check that fails and starts again is a
     # target that stays down (AuditVerifyFailing), one that ended is none.
     - job_name: audit-verify
       scheme: https
       sample_limit: 1
       kubernetes_sd_configs: [{ role: pod }]
       relabel_configs:
         - source_labels: [__meta_kubernetes_namespace, __meta_kubernetes_pod_label_app_kubernetes_io_name, __meta_kubernetes_pod_phase]
           regex: aiyori-[a-z][a-z0-9]*;audit-verify;Running
           action: keep
         - { source_labels: [__meta_kubernetes_pod_ip], target_label: __address__, replacement: "$1:9090" }
         - *instance
   ```

   Scrape the platform's `postgres-exporter` as the job of that name. The
   rules ask for no `node-exporter` where series carry `instance_name`: the
   nodes, their disks and the platform's own certificates are watched by
   the cluster's monitoring.

   `instance-cas.pem` holds each instance's CA certificate, the key
   `ca.crt` of the Secret `ca` in its namespace, copied alone: never the
   Secret, whose `tls.key` signs the instance's certificates. A target
   past a limit fails its scrape (`up` 0, its instance's alerts fire);
   the platform also alerts before:

   ```yaml
   - alert: ScrapeNearItsLimit
     expr: scrape_samples_post_metric_relabeling > 0.8 * 5000
     for: 30m
     labels: { severity: ticket }
   ```

   `aiyori-monitoring` denies every ingress but what its own operators
   need (Alertmanager's and Prometheus' web for them), as
   `aiyori-platform` does: no instance reaches either.
   The runbook links of the alerts stay this document's sections; the
   label `instance_name` says whose. An instance's NetworkPolicies admit
   that Prometheus to the metrics ports of api, work and its Redis
   exporter alone, and the instance reaches nothing in the namespace.
   The metrics carry no message content or personal data: the app's
   labels are routes, queues, kinds and certificate names; the Redis
   exporter reads no keys, slow log or client list; PostgreSQL's carry
   database and login names, which are the instances'.

**The platform's own cluster.** A single-instance install's `init.sql`
made `aiyori_migrate`, `aiyori_app`, `aiyori_work` and
`aiyori_audit_retention` logins; granting them to the administrator and
the instances' logins would hand every instance that install's
database. Before it grants anything, provisioning refuses a cluster
where one of these groups:

- can log in;
- holds a privilege (`CREATEDB`, `CREATEROLE`, superuser, replication,
  `BYPASSRLS`) or is a member of another role;
- has a member other than the administrator, the instance logins of
  its group (`<instance>_app` of `aiyori_app`) and an earlier
  administrator that holds it `WITH ADMIN OPTION` from a superuser;
- owns or holds a right on anything outside `aiyori_template` and the
  instances' databases (a database named as an instance and owned by
  its `<instance>_migrate`);
- has a password. Only `-platform` checks this: it runs as the
  superuser, and `-instance` cannot read passwords.

**Rotating the administrator.** Create the new login (`CREATEDB`,
`CREATEROLE`, no superuser), then as the superuser
`ADMIN_DATABASE_URL='host=… user=postgres …' aiyori provision -platform -admin <new> -rotate-admin <old>`,
then put the new login into the Secret `admin-database-url`. PostgreSQL
lets only the administrator who created an instance's role and logins
grant them, and dropping the old administrator revokes every membership
it granted, which would cut each instance's logins off their database
(`samerole`) and their group. So the command, for every instance after
the checks above:

1. grants the new administrator the instance's role and logins
   `WITH ADMIN OPTION`, and `CONNECT` and `CREATE` on its database;
2. grants each login its instance's role and its group again, with the
   new administrator as the grantor;
3. moves what the old administrator owns to the new one
   (`REASSIGN OWNED`, `DROP OWNED`) in the maintenance database and every
   instance's, and drops the old login.

The instances stay online throughout, and the command runs again
without change once the old login is gone. Before it changes anything,
it refuses an `<old>` that is not the platform's administrator: a role
that cannot log in, a superuser, a group, `aiyori_monitor`, a name of
an instance or an instance's login, or a login that does not hold every
group `WITH ADMIN OPTION` from a superuser.

Rotating changes no instance login's password and removes no instance
the old administrator created. When you evict a compromised
administrator, rotate those passwords and audit those instances.

**Per instance**, in its copy of the overlay:

| Where | What |
|---|---|
| `instance.yaml` | the instance's name (its database, a lower-case identifier), its namespace, and the logins named after it |
| `namespace`, `namespace.yaml` | `aiyori-<instance>` |
| `platform.yaml` | the cluster's name and address (`postgres`), its CA (`db-ca`), the monitoring's CA (`monitoring-ca`) |
| `settings` | as "The production overlay", the relay as `SMTP_HOST`, and `FIRST_ADMIN_EMAIL` |
| `backup-recipients.txt` | the age public key of this instance's own backup key pair ("Backup and restore") |
| `patches`, `sandbox/` | the API server's address, as "The production overlay" |
| the store | a `SecretStore` named `aiyori` in the namespace that reads and writes only this instance's keys; `aiyori/storage_s3_secret_access_key`. Never the administrator's credential |
| `platform/` | this instance's Jobs `provision` and `reset` in `aiyori-platform`, named after it; their images as the instance's |
| its deployer | a subject of the RoleBinding `deployer-cluster-release` in the platform's `overlays/cluster` (step 2 above) |

**A release on the platform** is two scripted steps from a checkout of
its tag, which the platform's GitOps pipeline runs without a person:
first the cluster's part, with the cluster administrator's credential,
then each instance with its own:

```sh
deploy/kubernetes/cluster.sh <cluster overlay> vX.Y.Z
deploy/kubernetes/deploy.sh <instance overlay> vX.Y.Z   # per instance
```

`cluster.sh` applies the overlay server-side, waits until its CRDs are
Established and records the release as the ConfigMap `cluster-release`
in `aiyori-platform`. Run again with the same release, it changes
nothing; a release older than the recorded one is refused, since newer
instances may use what the older CRDs lack. The cluster's part only
grows, so instances of an older release run on a newer one. A release
whose cluster's part changed names itself as `CLUSTER` in
`deploy/kubernetes/upgrade.env`, and `deploy.sh` refuses an instance,
before it changes anything, while `cluster-release` is missing or older.
An install of one instance whose overlay's `sandbox/` holds the
cluster's part (as `overlays/production` does) applies it in its own
step 2 and needs neither `cluster.sh` nor the record.

`deploy.sh <overlay> vX.Y.Z` creates the keys the store lacks,
provisions the database, migrates, starts, verifies and invites the
first admin; the same command upgrades. The Job `backup`
keeps the dump of the last deploy, encrypted to the instance's backup
key, in the volume `backups` for the way back; the cluster's own backup
(point-in-time recovery) stays the platform's.
An instance's `audit-prune` ("Audit log and monitoring") is its overlay's
`audit-prune/`, which logs in as the instance's `audit_retention` login
with the platform's certificate; build it with `KUSTOMIZE` (it reads the
instance's names from `../instance.yaml`) and apply its output in place
of `kubectl apply -k deploy/kubernetes/audit-prune`.

Removing an instance: delete its namespaces, its Jobs and its record
`release-<instance>` in `aiyori-platform`, then, as the administrator,
`DROP DATABASE <instance> WITH (FORCE)` and its roles (`<instance>` and
`<instance>_*`), and its keys from the store. Its name is never given to
another instance: certificates the platform issued for it stay valid
until they expire (at most 30 days, the approver policy's
`maxDuration`), and they would sign in as the new instance's logins.

**Footprint.** `overlays/instance` uses the small profile
(`components/instance-small`): one replica of api, work, web and the
sandbox proxy, one OpenSandbox server per kind (one script and one
browser at a time), requests of what each used at rest plus headroom,
and base's limits, so a spike is throttled or reclaimed up to them, not
killed at the request. Its PodDisruptionBudgets allow one pod down, so a
single replica never blocks a node's drain; a drain is a short outage of
that instance. Beside the shared parts (the PostgreSQL cluster, the
relay, cert-manager, External Secrets, the platform's monitoring), one
instance requests, as `kustomize build` renders it:

| | CPU requested | Memory requested | Memory idle | Memory limit |
|---|---|---|---|---|
| api | 50m | 128 MiB | 94 MiB | 1 GiB |
| work | 25m | 96 MiB | 50 MiB | 1 GiB |
| web | 25m | 64 MiB | 22 MiB | 512 MiB |
| Redis | 25m | 32 MiB | 12 MiB | 512 MiB |
| Redis exporter | 10m | 24 MiB | 18 MiB | 64 MiB |
| OpenSandbox servers (2), controller, proxy | 175m | 368 MiB | not measured | |
| **total** | **310m** | **712 MiB** | **196 MiB without sandboxes** | |

Idle is a Compose host's at rest without users (`docker stats`); the
dev stack runs no OpenSandbox, so the sandboxes' requests are the
earlier ones. Monitoring adds nothing per instance: no Prometheus,
Alertmanager or exporter but Redis's. web is Caddy serving files and
proxying; its former 1 GiB request was the room to hold 1,000 people's
realtime connections while a second replica restarts ("Layout",
`WEB_MEMORY`), not what it holds. The small profile limits it to 512 MiB
(`GOMEMLIMIT` 435 MiB), enough for a few hundred people online. The
instance's database takes the connections of "Sizing" and its size in
data.

**A larger instance** leaves `../../components/instance-small` out of its
overlay's `components` and gets base's profile: two replicas of api,
work, web and the proxy, two OpenSandbox servers per kind, the requests
of "Layout" (about 1.6 CPUs and 3.8 GiB) and PodDisruptionBudgets that
keep one replica up through a drain, and adds a `ResourceQuota` of its
own for those replicas (the small one would refuse them).

### A development cluster

`make k8s-smoke` builds the images and starts a kind cluster
(`overlays/dev/kind-config.yaml`). It installs cert-manager from its
release manifest, checked against a pinned checksum, creates the Secrets
with `secrets.sh` (in `deploy/kubernetes/.state`) and deploys
`overlays/dev` with `deploy.sh`: PostgreSQL and Redis as Compose runs
them, attachments on one volume, web on `localhost:18443`. It runs
`make dev-smoke`'s calls and target check against it and a script in an offline sandbox
(`deploy/kubernetes/sandbox-smoke.sh`). It checks that the API server
refuses a privileged pod, another image and a hostPath in a sandbox
namespace, then deletes the cluster. It is a heavy run: one at a time per
machine.
