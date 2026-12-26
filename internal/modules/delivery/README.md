# delivery

What reaches a person outside an open tab: web push, the daily email
digest of their inbox and the mail about their account. A feature module
(ADR 0018) out of notify; it owns the schema `delivery`.

| Path | Holds |
|---|---|
| `*.go` | the facade `Service`, its types, errors and ports (`Store`, `Notifications`, `Messages`, `Pusher`, `Presence`, `Mailer`, `Directory`, `Limiter`), personal data |
| `internal/push/` | push settings, subscriptions, pushes, the texts of notify's own sources |
| `internal/jobs/` | delayed pushes and digest confirmations as River jobs |
| `internal/accountmail/` | identity's `identity.AccountMail` and the sending of identity's notices |
| `internal/digest/` | the digest and missed mail |
| `internal/reading/` | `Messages`: what is unread in a conversation, from chat |
| `internal/webpush/` | `Pusher`: web push (RFC 8291, VAPID) through the egress client |
| `internal/letter/` | how every mail looks: one letter as plain text and HTML, the workspace's name and logo (inline, `cid:`), the design system's colours; golden files under each sender's `testdata/` |
| `internal/smtp/` | `Mailer` through the operator's SMTP server: multipart/alternative with the HTML and its images in multipart/related, the sender's name, `aiyori_mail_sends_total` |
| `internal/directory/` | `Directory`: address and language from identity, conversation names from chat |
| `internal/postgres/` | the schema `delivery` and `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/delivery.yaml` and `Personal` |
| `deliverytest/` | in-memory fakes and `Harness`, notify with this module behind its port |
| `wire/` | `Module()`: the settings (`VAPID_*`, `SMTP_*`, `MAIL_RECIPIENT_ALLOWLIST`, `DELIVERY_DIGEST_INTERVAL`) and the build |

## Ports

- In: it implements `notify.Delivery` and, with a mail server,
  `identity.AccountMail`. notify never imports it.
- It hears `notification.created`, `message.alerted`, `message.posted`
  `account_notice.created` and `invite_mail.queued` through the outbox relay.

## Rules

- An alert read on one device closes on the others (`Read`, `Withdraw`):
  the next push names it, and browsers whose worker said so
  (`withdraws`) get a push that shows nothing, never Safari's and at most
  `WithdrawalsPerWindow`; past its quota Firefox ends the subscription.
- Push is off without `VAPID_PRIVATE_KEY`, mail without `SMTP_HOST`.
- notify decides whether and whom to push; a push goes to a person's
  browsers once per message (`ClaimPush`, given back when no push service
  took it) and carries no message text.
- New reactions to a person's message push at the end of a fold window
  of `ReactionFold`, once per message and window, while the entry is
  still unread; the digest and the missed mail leave reactions out.
- A producer's source brings its own line, so this module names no
  producer's source.
- Identity claims each account notice for the sending transaction, so
  two workers never send one; a crash after the send and before the
  commit repeats it.
- The digest is counts and links, never message text; one replica sends
  each (`ClaimDigest`, `ClaimMissed`).
- An address the mail server refuses for good is tried once a day of the
  person's zone; their settings (`digest.refusedAt`) and the log say why.
- A dropped push is logged with its reason, never its text.
- No request waits for the SMTP server: an invitation's link goes when
  the module hears `invite_mail.queued` and, after a failed attempt,
  from the api's loop `invite-mails` every minute (identity's
  `SendMails`, each invitation leased on its own schedule); a digest's
  confirmation from a job. Each link's token is made when it is sent,
  never stored in a job, and no transaction is open while a mail goes.
- A mail shows the workspace's name and logo (`Directory.Brand`,
  `pictures.MailLogo`), never a remote image.
