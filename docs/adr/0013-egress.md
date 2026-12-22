# 0013 Egress

## Context

`edge`, `db` and `cache` are internal networks (ADR 0004) with no route
out. The model provider ([How assistants are built](../explanation/assistants.md#who-pays)), integrations, sign-on, link
previews, shared channels, web push and the assistants' web pages need
one. A URL people type in is the classic server-side request forgery:
it can name the cloud metadata service, the database or a private
network, directly, through a redirect, or through DNS that answers
differently at check and connect.

## Decision

- **Network.** The Compose network `egress` is the only one besides
  `public` that is not internal. Only services that call out join it,
  and it reaches nothing of Aiyori (`hardening_test.go`).
  It is a plain bridge, so the host's LAN and metadata addresses are
  reachable at the network level; `deploy/OPERATIONS.md` ("Outbound
  connections") has the firewall rules every host adds against them and
  the hosts for a firewall in front.
- **Checked at connect time.** The dialer checks each address after DNS,
  just before the socket connects, and again for every redirect, so DNS
  rebinding and redirects gain nothing. No proxy is taken from the
  environment.
- Provider calls use rho-llm with `BlockPrivateBaseURL`; all other calls
  use rho-kit's egress client (`internal/egress`): public addresses over
  https only, signature headers and an integration's bearer token never
  sent to another host. Each caller
  has its own answer limit and timeout (`internal/egress`).
- **Internal hosts.** An admin may list a host and port for an internal
  receiver, audited. The list counts only for sign-on providers, the
  dictation service, the malware scanner and integrations an admin set
  up (http allowed there, plain icap only to a listed host; the
  dictation and scanner clients follow no redirect); metadata addresses
  stay refused even then, and a redirect from an unlisted host never
  leads to a listed one.
- URLs are also checked when saved, to show a mistake at once; that
  check decides nothing about security.

## Consequences

- A compromised api or work process can reach the internet and
  exfiltrate what it reads; only the segregation of the other services
  and a firewall limit that. The work role takes no request from outside
  and holds no storage key, so it cannot send files out.
- On Kubernetes the same rule is an egress NetworkPolicy allowing public
  addresses only (ADR 0021).

## Alternatives

- **An egress proxy container**: it sees only CONNECT targets, and one
  more service needs certificates, hardening and updates.
- **Validating the URL only when saved or before sending**: defeated by
  DNS rebinding and redirects.
- **Every outside call in the work role**: integrations and sign-on
  answer a request at once; the guards would stay the same.
