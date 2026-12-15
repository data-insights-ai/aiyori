# Scan attachments for malware

Aiyori can send every uploaded file to a malware scanner before anyone
can open it. Aiyori brings no scanner of its own: you point it at one you
run or buy that speaks ICAP (RFC 3507), the protocol of most antivirus
gateways and of ClamAV behind c-icap. Without one, files are not checked.

## What people see

- A file being checked shows **Being checked for malware**. It can go
  with a message at once, but nobody can open or download it yet.
- A file the scanner found malware in is **blocked**: it can never be
  opened, downloaded or attached. Its uploader gets a notification, and
  the audit log records `attachment.blocked` with the scanner's name for
  what it found.
- A file the scanner did not check says why: too large, end-to-end
  encrypted, or the scanner could not be reached.

Each change reaches the browsers at once; nobody needs to reload.

## Set up the scanner

1. If the scanner runs on your own network without TLS, go to
   **Administration → Internal hosts** and allow its host and port first,
   such as `clamav.internal:1344`. An `icaps://` address (TLS) on a public
   address needs no entry.
2. Go to **Administration → Malware scanning** and choose **Edit**.
3. Choose **ICAP scanner** and enter the **Scanner address** with the
   service, such as `icap://clamav.internal:1344/srv_clamav`. Without a
   port, `icap://` uses 1344 and `icaps://` 11344.
4. Set the **Largest file checked** (1 to 1024 MB, default 100 MB) and
   what happens to **Larger files**: stored marked as not checked, or
   refused at upload. The scanner's own size limits must be at least
   this large (see [Sizing](#sizing)).
5. Choose what happens **While the scanner cannot be reached**: hold
   files until they are checked (the default), or release them unchecked
   after a number of minutes, marked as such and recorded in the audit
   log (`attachment.released_unscanned`).
6. Choose **Save malware scanning**.

API: `updateScanningSettings` (`PATCH /scanning-settings`, scope
`scanning:admin-write`). How long Aiyori waits for one file is
`SCANNING_TIMEOUT` ([Configuration](../../reference/configuration.md)).

## Check that it works

Upload the [EICAR test file](https://www.eicar.org/download-anti-malware-testfile/),
a harmless string every scanner reports. It should show as blocked within
a minute, and you should get the notification. Turning scanning off
releases files still waiting, marked as not checked.

## Example: ClamAV behind c-icap

Run [c-icap](https://c-icap.sourceforge.net/) with its ClamAV module
(`srv_clamav` or `virus_scan`) on a host Aiyori's api reaches, for
example next to it in a container on an internal network. Allow the host
(step 1) and use `icap://<host>:1344/srv_clamav`. ClamAV loads its
signatures into memory: give it about 2 GB of RAM, and let `freshclam`
update them.

Both skip larger files and answer clean for them, so raise their limits
to at least the **Largest file checked** (here the default 100 MB):

```text
# c-icap.conf: keep only the line of the module you load
srv_clamav.MaxObjectSize 100M
virus_scan.MaxObjectSize 100M

# clamd.conf
StreamMaxLength 100M
MaxScanSize 100M
MaxFileSize 100M
AlertExceedsMax yes
```

## Example: a commercial gateway

Gateways from antivirus vendors speak ICAP too and name their service
path in their manual, such as `icaps://scanner.example.com/avscan`. Use
`icaps://` with a certificate a public authority signed when the gateway
is outside your network. Aiyori sends each file with its name and type,
which some scanners judge by; a gateway outside your network learns both. ICAP has no standard login, so restrict the
gateway to your Aiyori host's address. Gateways have a size limit too,
above which they pass files unchecked: look it up in the manual and
apply [Sizing](#sizing).

## Sizing

Aiyori trusts a 204 (no change) as clean. A scanner answers so too for
a file above its own size limit, which it did not scan: c-icap's ClamAV
module by default above 5 MB (`MaxObjectSize`), clamd above 25 MB
(`StreamMaxLength`) or its `MaxScanSize` and `MaxFileSize`. Set the
scanner's limits to at least the **Largest file checked**. If the
scanner cannot go that high, set the **Largest file checked** to the
scanner's limit instead: larger files are then not checked and marked
as such, or refused, as **Larger files** says. With `AlertExceedsMax yes`
clamd reports a file above its own limits as found
(`Heuristics.Limits.Exceeded`), so a file it skips is blocked instead of
passed if its limits ever fall below Aiyori's; c-icap's `MaxObjectSize`
has no such switch.

The scanner reads each file whole. Scans run two at a time per api
replica and each may take up to `SCANNING_TIMEOUT`; a larger
**Largest file checked** needs more memory and time on the scanner.
A single upload is at most 25 MiB (the workspace's limit can be lower),
so the default of 100 MB checks every file; lower it only to spare a
small scanner.

## Files stored before

Files stored before scanning was on, while it was off, by a Mattermost
import or while an earlier release ran after a rollback are checked
after the new uploads, newest first, at most **Stored files checked per
minute** (default 60) for the whole workspace, however many api replicas
run. They stay available while they wait. One with
malware is blocked as a new upload is, and the admins get a notification
with how many were blocked. **Stored files still to check** on the
settings page, `backfillWaiting` in `getScanningSettings` and the metric
`aiyori_attachment_scans_backfill_waiting` show how far it is. After a
restart, a scanner outage or a rollback the check resumes where it left
off.

Files an assistant adds to its answers are scanned like uploads.
End-to-end encrypted files are never scanned: the server holds only
ciphertext.

Monitoring: [Operations, Malware scanner failing](../../../deploy/OPERATIONS.md#malware-scanner-failing).
