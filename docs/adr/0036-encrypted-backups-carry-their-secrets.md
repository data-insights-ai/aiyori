# 0036 Encrypted backups carry their secrets

## Context

A Compose host's backup (`deploy/compose/backup.sh`) holds the database
and the attachments. Restoring them needs the host's secrets as well:
the key of the attachments, the key-encryption keys and their retired
keys, the audit chain key. While backups lay in plaintext, the secrets
were kept apart, so a copy of a backup alone opened nothing sealed. That
left the operator two things to keep in step: a copy of the secrets
renewed after every rotation and every release that added one, and the
retired keys until the last backup sealed under them expired. Since
0.3.0 every backup is encrypted with age to the operator's public key,
and the host cannot read its own backups.

## Decision

`backup.sh` writes `.state/secrets/` into each backup as
`secrets.tar.gz.age`, encrypted to the same recipients as the dump,
streamed from `tar` into `age` so no plaintext copy lands on the disk,
and listed in `SHA256SUMS`. It is taken after the dump, so a key
rotated meanwhile is in it with its predecessor among the older keys.
The age identity, `backup-recipients.txt`, the CA and certificates,
`release` and `audit-head` are not part of it. A plaintext backup
(`BACKUP_UNENCRYPTED=yes`) leaves the secrets out.

A restore (`restore_secrets` in `compose.sh`) writes the backup's
secrets on a host that has none. On the same host it keeps the host's
when they hold the backup's unchanged, and otherwise replaces them with
the backup's, which opened the restored data, and moves the host's to
`.state/secrets.replaced-<time>`, never deleting them. Since age does
not authenticate the sender, it refuses a part with anything but regular
files in `secrets/`, unpacks without owners or modes, and `backup.sh`
refuses such secrets on the host. `deploy.sh
rollback` does this when it restores the database after a release that
stopped the one before. A Kubernetes cluster keeps its keys in its
secret store, not in the backups.

## Consequences

- The operator keeps one thing apart from the backups: the age
  identity. Losing it loses every backup.
- Each backup holds exactly the keys of its own state; a retired key
  expires with the last backup that needs it, and nobody copies secrets
  after a release or a rotation.
- A holder of the identity reads the secrets as well as the database,
  which already holds every account, message and the audit log; whoever
  controls the host already reads the secrets there.
- Backups taken by 0.3.0 and before hold no secrets; their separate copy
  is kept until they expire.

## Alternatives

- **Secrets apart, as before**: a second thing to renew after every
  rotation, and retired keys kept by hand; needed only while backups
  were plaintext.
- **A second age key for the secrets**: two identities to keep for one
  restore, without protecting anything the first does not already open.
