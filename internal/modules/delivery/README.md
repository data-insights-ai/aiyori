# delivery

What reaches a person outside an open tab: web push, the daily email
digest of their inbox and the mail about their account. A feature module
(ADR 0018) out of notify; it owns the schema `delivery`.

| Path | Holds |
|---|---|
| `*.go` | the facade `Service`, its types, errors and ports (`Store`, `Notifications`, `Messages`, `Pusher`, `Presence`, `Mailer`, `Directory`, `Limiter`), personal data |
| `internal/push/` | push settings, subscriptions, pushes, the texts of notify's own sources |
| `internal/jobs/` | delayed pushes as River jobs |
| `internal/accountmail/` | identity's `identity.AccountMail` and the sending of identity's notices |
| `internal/digest/` | the digest and missed mail |
| `internal/webpush/` | `Pusher`: web push (RFC 8291, VAPID) through the egress client |
| `internal/smtp/` | `Mailer` through the operator's SMTP server |
| `internal/directory/` | `Directory`: address and language from identity, conversation names from chat |
| `internal/postgres/` | the schema `delivery` and `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/delivery.yaml` and `Personal` |
| `deliverytest/` | in-memory fakes and `Harness`, notify with this module behind its port |
| `wire/` | `Module()`: the settings (`VAPID_*`, `SMTP_*`, `MAIL_RECIPIENT_ALLOWLIST`, `DELIVERY_DIGEST_INTERVAL`) and the build |

## Ports

- In: it implements `notify.Delivery` and, with a mail server,
  `identity.AccountMail`. notify never imports it.
- It hears `notification.created`, `message.alerted`, `message.posted`
  and `account_notice.created` through the outbox relay.

## Rules

- Push is off without `VAPID_PRIVATE_KEY`, mail without `SMTP_HOST`.
- notify decides whether and whom to push; a push goes to a person's
  browsers once per message (`ClaimPush`) and carries no message text.
- A producer's source brings its own line, so this module names no
  producer's source.
- Identity claims each account notice for the sending transaction, so
  two workers never send one; a crash after the send and before the
  commit repeats it.
- The digest is counts and links, never message text; one replica sends
  each (`ClaimDigest`, `ClaimMissed`).
- A dropped push is logged with its reason, never its text.
