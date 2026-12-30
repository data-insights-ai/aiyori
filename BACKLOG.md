# Backlog

Decisions deliberately postponed, with the reason. Open work is in
`tasks/`. Remove an entry when it is decided.

- **Calls and huddles** come as plugins in v2 or v3, outside the core
  product: calls through an SFU such as LiveKit or Jitsi with its own TURN
  service. Import from Slack is not planned;
  import from Mattermost is built (the `imports` module).
- **Apps in the App Store and on Google Play.** Not planned: distribution
  needs a paid Apple developer account. The web app stays ready to be
  wrapped unchanged (Capacitor around `web/dist`, no second code base): no
  feature depends on a browser-only API without going through one place
  that a wrapper could replace. Meanwhile iOS shows web push only to the
  PWA added to the home screen, so the app asks for that on iOS.
- **Team mailboxes through a shared connection of their own.** A shared
  address (`support@`) as a private channel: its mail threads as threads,
  notes, who takes one, replies sent as the team. Removed with the
  domain-wide delegation it read the mail through (docs/explanation/connectors.md). Coming back
  takes a shared connector connection bound to the channel, which someone
  who signs in as the mailbox grants for its Gmail read and send alone, a
  sync of Gmail's history every minute instead of the Pub/Sub watch, and
  a new `mailboxes` module, schema and web feature.
- **Groups that follow Google Groups through an admin's own
  connection.** Removed with the domain-wide delegation that read the
  directory (docs/explanation/connectors.md). Coming back takes a shared directory connection a
  Workspace admin grants (group and member read, the Reports watch), a
  warning to the other admins when that admin leaves or the grant fails,
  matching people by an address Google confirms again, and the link and
  sync in the groups module.
- **More countermeasures for trust rules** (docs/explanation/trust-rules.md): an injection
  probe on tool results that taints harder; an undo window for sent
  mail; a per-domain egress proxy for sandboxes, so a command or script
  can be allowed for a host instead of by tool; origin sets for reading
  and writing in the browser, and a watch mode for sensitive sites.
