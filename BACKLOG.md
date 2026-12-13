# Backlog

Decisions deliberately postponed, with the reason. Open work is in
`tasks/`. Remove an entry when it is decided.

- **Virus scanning of attachments.** Attachments have a `scanning` state;
  which scanner (ClamAV as a service, or a cloud API) is decided when a
  customer needs it.
- **Calls, huddles and polls** come as plugins in v2 or v3, outside the core
  product: calls through an SFU such as LiveKit or Jitsi with its own TURN
  service, polls as a small plugin. Import from Slack is not planned;
  import from Mattermost is built (the `imports` module).
- **Federation with other chat systems** (Matrix, Slack Connect). Not
  planned: every bridge doubles the permission and retention model.
- **Apps in the App Store and on Google Play.** Not planned: distribution
  needs a paid Apple developer account. The web app stays ready to be
  wrapped unchanged (Capacitor around `web/dist`, no second code base): no
  feature depends on a browser-only API without going through one place
  that a wrapper could replace. Meanwhile iOS shows web push only to the
  PWA added to the home screen, so the app asks for that on iOS.
- **Personal mail as conversations in the chat.** A person's own mail
  shown like direct messages, grouped by its people. Not planned now: it
  rebuilds a mail client (HTML mail rendered safely, quotes, signatures,
  split threads, drafts, spam), puts the noise of a mailbox into the chat,
  and needs Google's restricted-scope assessment for External use with
  little gain over Gmail. The assistant's search over all mail and sharing
  a mail into a channel cover the need. Comes back when customers ask for it.
- **Team mailboxes through a shared connection of their own.** A shared
  address (`support@`) as a private channel: its mail threads as threads,
  notes, who takes one, replies sent as the team. Removed with the
  domain-wide delegation it read the mail through (ADR 0029). Coming back
  takes a shared connector connection bound to the channel, which someone
  who signs in as the mailbox grants for its Gmail read and send alone, a
  sync of Gmail's history every minute instead of the Pub/Sub watch, and
  a new `mailboxes` module, schema and web feature.
- **Groups that follow Google Groups through an admin's own
  connection.** Removed with the domain-wide delegation that read the
  directory (ADR 0029). Coming back takes a shared directory connection a
  Workspace admin grants (group and member read, the Reports watch), a
  warning to the other admins when that admin leaves or the grant fails,
  matching people by an address Google confirms again, and the link and
  sync in the groups module.
- **A settings change told once on the conversation's head** (ADR 0032)
  instead of `channels.changed` to each member of a private one. Cost:
  one publish per member, 100,000 for a company-wide channel.
- **`<@here>` in a large conversation as one broadcast** on the head's
  `last_broadcast_seq` instead of a personal mention per member online.
  Cost: a mention row and a push per online member of the conversation.
- **More countermeasures for trust rules** (ADR 0031): an injection
  probe on tool results that taints harder; an undo window for sent
  mail; a per-domain egress proxy for sandboxes, so a command or script
  can be allowed for a host instead of by tool; origin sets for reading
  and writing in the browser, and a watch mode for sensitive sites.
- **Upgrade test from the previous release.** Starting the last tag with
  data, migrating to HEAD and running the old web build against the new
  API in the release gate. Not yet: the semver rule, `oasdiff` and the
  forced reload cover the client side; comes back with the first outside
  installations.
- **Firefox and desktop WebKit in the browser tests.** Chromium and the
  phone project cover the app; comes back when a browser-specific bug
  shows up.
- **Hardened backups** (a timer with an off-host copy, a backup-age
  alert, a restore test that boots the app). Not yet: the encrypted
  `backup.sh` before each deploy and the documented cron line cover one
  server; comes back with the first outside installations.
