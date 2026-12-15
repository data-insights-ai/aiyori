# Install Aiyori on a server

This takes a fresh Linux server to a running Aiyori at your own address
and its first admin, from a signed release, without a git checkout. It
takes about half an hour. Everything after the first start (upgrades,
backups, monitoring) is in
[Operating a Compose host](../how-to/operate-a-compose-host.md).
Aiyori may be self-hosted by an organization for its own use; running
it for others needs a commercial license (`LICENSE`).

## What you need

- **A server** running Linux on x86-64 or ARM64 (the images are `linux/amd64` and `linux/arm64`),
  with at least **8 CPUs and 8 GiB of memory** for up to 1,000 people
  online. That is the load test's host: 1,000 people online on 8 CPUs,
  and the services' memory limits add up to about 5.5 GiB
  ([Sizing](../how-to/operate-a-compose-host.md#sizing)). Smaller servers
  were not measured. An SSD with room for the database, the attachments
  and Docker's images; backups go to another disk.
- **A DNS name** for it, such as `chat.example.org`, whose A (and AAAA)
  record points at the server, and **port 443 open** for TCP and UDP.
  Caddy gets the certificate from Let's Encrypt on port 443; nothing
  listens on port 80. A server whose port 443 belongs to Traefik follows
  [Behind a reverse proxy](../how-to/operate-a-compose-host.md#behind-a-reverse-proxy-traefik)
  in step 4.
- **An e-mail address** for the certificate authority.
- **Docker Engine with the Compose plugin**, installed from Docker's
  instructions for your distribution, and the account you work as in
  the group `docker`.
- **cosign**, **jq** and **age**: they check the release's signatures and read
  GitHub's answers. The repository and its releases are public, so the
  host needs no GitHub account; never sign in on it with `gh auth login`
  or anyone's token. Only if GitHub's limit of 60 requests an hour for
  an address bites, set `GH_TOKEN` to a fine-grained token with
  read-only access to public repositories. age encrypts the backups.
  cosign must be v3 or later: cosign 2, such as Debian's package, finds
  no signature on the release's images. Install the binary of the
  pinned sigstore release (below).
- `curl`, `tar` and `openssl`, which most distributions have.

Install cosign v3, checked against the checksums pinned here; they
come with this repository's signed `deploy/` bundle and its handbook:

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

## 1. Choose the release

Take the latest release; only the latest gets fixes
([Deploy a release](../how-to/operate-a-compose-host.md#deploy-a-release)):

```sh
version=$(curl -fsS https://api.github.com/repos/data-insights-ai/aiyori/releases/latest | jq -r .tag_name)
echo "$version"
```

## 2. Download and check the bundle

The bundle `deploy-vX.Y.Z.tar.gz` holds the release's `deploy/`
directory: the Compose files, the scripts and the configuration. Check
that the release workflow built it from this tag before you unpack it:

```sh
sudo install -d -o "$USER" -g "$USER" /opt/aiyori
cd /opt/aiyori
release=https://github.com/data-insights-ai/aiyori/releases/download/$version
curl -fsSLO "$release/deploy-$version.tar.gz" -O "$release/deploy-$version.tar.gz.sigstore.json"
cosign verify-blob --bundle "deploy-$version.tar.gz.sigstore.json" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity "https://github.com/data-insights-ai/aiyori/.github/workflows/release.yml@refs/tags/$version" \
  "deploy-$version.tar.gz"
rm "deploy-$version.tar.gz.sigstore.json"
tar -xzf "deploy-$version.tar.gz" --no-same-owner && rm "deploy-$version.tar.gz"
```

Every command from here on runs in `/opt/aiyori`.

## 3. Name the host

Write the host's settings into `deploy/compose/.env`. It holds no
secret:

```sh
cat >deploy/compose/.env <<'EOF'
PUBLIC_HOST=chat.example.org
PUBLIC_TLS=ops@example.org
PUBLIC_PORT=443
EOF
```

`PUBLIC_TLS` is the e-mail address for the certificate authority.
Mail (invitations, the daily digest, alerts) stays off until you set
`SMTP_HOST`; [Web push and the email
digest](../how-to/operate-a-compose-host.md#web-push-and-the-email-digest)
says how, and [Configuration](../reference/configuration.md#compose-host)
lists the other settings.

## 4. Install

```sh
deploy/compose/deploy.sh install "$version"
```

It checks the release again, completely: the tag's commit is on `main`,
and the bundle, `images.env` and the three images carry the release
workflow's signature for that commit. Then it puts the checked bundle in
place, writes the images by digest into `deploy/compose/.env`, creates
the secrets under `deploy/compose/.state/secrets/`, pulls the images and
starts every service. The first start creates the internal CA and the
certificates, runs the migrations and gets the public certificate. It
ends with a smoke test through your address, which waits up to five
minutes for that certificate:

```text
{"status":"ok","version":"vX.Y.Z"}
docs: served with their own Content-Security-Policy and THIRD_PARTY_LICENSES
installed: vX.Y.Z. Invite the first admin (deploy/OPERATIONS.md, The first admin).
```

If it fails, it names the step. A certificate that does not arrive (the
smoke test says "presents no trusted certificate after 300s") shows
in `deploy/compose/compose logs web`; the usual causes are a DNS record
that points elsewhere and a closed port 443.

## 5. Keep the backup key

Backups are encrypted to a key the server does not hold, and each holds
the server's secrets, which encrypt the attachments and the stored keys
and seal the audit log. Make the key on your own machine, keep
`aiyori-backup.key` in a password manager, never on the server or next
to the backups: without it no backup can be restored. Give the server
the public key it prints:

```sh
age-keygen -o aiyori-backup.key                                # on your machine
echo age1... >deploy/compose/.state/backup-recipients.txt      # on the server
```

Without it the server takes no backup and refuses upgrades. `deploy.sh
install` scheduled the daily backup; to copy each one off the server, set
`BACKUP_COPY_TO` in `deploy/compose/.env`
([Backup and restore](../how-to/operate-a-compose-host.md#backup-and-restore)).

## 6. Invite the first admin

Accounts come only from invitations; the first comes from the server:

```sh
deploy/compose/compose run --rm --no-deps -T api invite -email you@example.org -role admin
```

It prints a one-time link, valid for 24 hours. Open it in your browser
and create a passkey: you are the workspace's first admin. Invite
everyone else from the app ([Set up a
workspace](../how-to/administer/set-up.md)).

## What next

- **Upgrade** with `deploy/compose/deploy.sh release vX.Y.Z`. It backs
  up first and names the command that rolls back. Go through every minor
  release in turn: from 0.2.x to the latest 0.3.x, then to 0.4.x
  ([Deploy a release](../how-to/operate-a-compose-host.md#deploy-a-release)).
- **Alerts** go to the operator by mail once mail is set up
  ([Monitoring](../how-to/operate-a-compose-host.md#monitoring)).
- The licenses of the third-party software Aiyori ships are at
  `https://chat.example.org/docs/THIRD_PARTY_LICENSES`.
