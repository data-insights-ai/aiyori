# meetings

Meetings, a module (`docs/adr/0018-feature-modules.md`): an admin sets up
a meeting tool; a channel's owner connects the channel to an account
there (a feed), and each meeting's transcript comes into the channel; a
person starts a video call from a conversation with `/meet`. It owns the
schema `meetings`. A person's own calendars, Drive, documents and mail
are the `google` module's.

| Path | Holds |
|---|---|
| `*.go` | the facade `Service`, the domain, ports (`Store`, `Client`, `Provider`, `Follower`), errors and events; call settings (`callsettings.go`); the tools' event checks (`events.go`) |
| `internal/grants/` | a feed's OAuth grant: sealed tokens, refreshed under the row's lock |
| `internal/connections/` | a person's Google accounts as calls use them |
| `internal/calls/` | calls made in a person's name, `/meet`, following a call in a channel |
| `internal/feeds/` | a channel's connection to an account at a tool |
| `internal/transcripts/` | importing a transcript and posting it |
| `meetingstest/` | in-memory fakes of the ports |
| `internal/zoom/` | `Client` for Zoom |
| `internal/google/` | `Provider` and `Follower` for Google Meet, its requests sent through the `google` module |
| `internal/google/push/` | Google's Pub/Sub pushes and their OIDC check |
| `internal/postgres/` | `Store` on the schema `meetings`; migrations, queries, `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/meetings.yaml`, the tools' event endpoint, a person's data |
| `wire/` | the composition root, built on the connectors and `google` modules |

## Ports

- Google accounts and Google's app are the connectors module's; calls
  read them only through `meetings.Connections` and `meetings.CallApps`,
  never the connectors schema.
- Meet's requests go through `google.Service.Send`; the calls' scopes
  are added to every Google sign-in with `google.Service.AskAlso`.
- A change of Google's app arrives as `connectors.InstallationAppChanged`.

## Rules

- Zoom's app secrets and a feed's tokens are sealed under `SECRETS_KEK`;
  only the api uses them.
- Each tool's events arrive at `/meeting-events/{tool}` and are verified
  by that tool's own receiver before the handler reads them.
- Without Google's app set up, no call is created or followed.
- A transcript is posted as a root message with the `.txt` file and the
  text in literal thread replies, so nothing in it mentions or links. It
  is material, never instructions.
- Deleting an account removes its feeds, revoking their tokens, and its
  followed calls; transcripts stay in their channels.
