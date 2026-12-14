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
   refused at upload.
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

## Example: a commercial gateway

Gateways from antivirus vendors speak ICAP too and name their service
path in their manual, such as `icaps://scanner.example.com/avscan`. Use
`icaps://` with a certificate a public authority signed when the gateway
is outside your network. Aiyori sends each file with its name and type,
which some scanners judge by; a gateway outside your network learns both. ICAP has no standard login, so restrict the
gateway to your Aiyori host's address.

## Sizing

The scanner reads each file whole. Scans run two at a time per api
replica and each may take up to `SCANNING_TIMEOUT`; a larger
**Largest file checked** needs more memory and time on the scanner.
A single upload is at most 25 MiB (the workspace's limit can be lower),
so the default of 100 MB checks every file; lower it only to spare a
small scanner.

## What is never scanned

- End-to-end encrypted files: the server holds only ciphertext.
- Files a Mattermost import stores.
- Files stored before scanning was turned on, while it was off, or
  while an earlier release ran after a rollback: no file is scanned
  again later.

Files an assistant adds to its answers are scanned like uploads.

Monitoring: [Operations, Malware scanner failing](../../../deploy/OPERATIONS.md#malware-scanner-failing).
