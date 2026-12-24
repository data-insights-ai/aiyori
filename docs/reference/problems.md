# Problem types

Every API error is an RFC 9457 problem (`application/problem+json`). A
client decides by `type`, which never changes; `detail` is text for a
person. `instance` is the request id (`X-Request-Id`), which finds the
request in the server's log.

A type's URI is this page with the type as anchor, such as
`https://github.com/data-insights-ai/aiyori/blob/main/docs/reference/problems.md#not-found`.
`about:blank` says no more than its status. A client treats an unknown
type by its status. Some operations add members, documented with the
operation.

## Types

### invalid-request

400. The request breaks the contract. `detail` names the field and the
rule, never the value. Sending it again fails again.

### unauthenticated

401. No valid session or API key, or a signature that does not verify.

### forbidden

403. The caller may not do this.

### sign-in-again

403. The change needs a sign-in within the last 10 minutes. Confirm who you are (a passkey with `beginLogin` and `confirm`, or a fresh single sign-on), then repeat it.

### not-found

404. The resource does not exist, or the caller may not know that it does.

### timeout

408 or 504. The request or a service it waited for took too long. It may
be repeated.

### conflict

409. The request contradicts the resource's state.

### gone

410. The resource is gone for good.

### too-large

413. The body is larger than the operation takes.

### unprocessable

422. Well formed, but the content is refused in this state. `detail` says
which.

### rate-limited

429. Over a rate limit. `Retry-After` gives the seconds to wait;
`RateLimit-Policy` and `RateLimit` name the request limit when that
refused it.

### internal

500. The server failed.

### upstream

502. A service the server depends on failed.

### unavailable

503. The server cannot answer now. `Retry-After` says when to try again.

### storage-full

507. The storage the request writes to is full.

### switched-off

503. An admin or the operator switched off the module that owns the
operation or endpoint (listSwitches). It answers again once its switch
is on; `Retry-After` says when to ask again.

### wrong-runtime

409. The operation belongs to the other runtime than the agent's (ADR
0040): a hosted agent's versions, evaluations or notes asked of an
external agent, or an external agent's API keys, webhook or envelope
asked of a hosted one. The runtime is chosen when an agent is made and
never changes; use the operations of its runtime (getAgent says which).
Only whoever manages the agent gets it; anyone else gets not-found.

### name-taken

409. Another resource of the same place has the name (a workflow of the
channel). Send the request again with another name.

### version-stale

409. The resource changed since the `version` the request names. Read it
again and decide whether the change still applies.

### document-behind

409. A commit was made too far back (more than 1,000 commits or 2 MiB of
steps came since, or moving over them takes too long), or the commits
after the version asked for are no longer kept. Fetch the commits since with
listDocumentCommits, move your own steps over them and send again; where
that answers the same, read the document anew with getDocument.

### document-outdated

409. The commit names an older schema than the server's. Reload the app or
update the program; reading as Markdown still works.

### document-blocks-changed

409. An edit by blocks, a suggested edit someone accepts or an undo names
blocks that read otherwise by now; the detail names them, and nothing
changed. Read the document again (getDocument with format blocks,
listDocumentEdits) and decide whether the edit still applies.

### document-unsettled

409. Members' devices hold different texts of a document of an end-to-end
encrypted conversation. It takes no change until somebody chose one of
them (a settling, sendSealedDocumentEntry).

### stale-epoch

409. The entry was sealed in an epoch the conversation's encryption group
left, or while a removed member or device is still in the group. Process
the group's commits, commit the removal and seal it again.

### document-newer

409. A later release wrote the document, or the commit names a later
schema than the server's. Nothing changed; it works again once the server
is updated.

### data-set-agreement

409. The data set calls a connector's tool with each reader's own
connection, and you have not agreed to this tool with these arguments.
Read both with getDataSet and agree with agreeToDataSetSource; nothing is
called before.

### data-set-connection

409. The data set's tool reads an account you have not connected. Connect
it under Settings, Connections, and ask again.

### idempotency-key-in-flight

409. A request with the same `Idempotency-Key` is still being answered.
A retry later gets its answer.

### idempotency-key-reused

422. The `Idempotency-Key` was used on this route with a different body.
Use a new key for a new request.

### message-deleted

410. A retry of a post whose message was posted and has since been
deleted. `messageId` names it. Do not send it again, not even with a new
key.

### message-edited

410. A retry of a post whose message was posted and has since been
edited. `messageId` names it; read it with getMessage. Do not send it
again, not even with a new key.

### created-gone

410. A retry of a create whose first request created something that has
since been deleted, or that the caller may no longer reach. `id` names
it. Do not create it again, not even with a new key.

### created-unreadable

403. A retry of a create by a caller whose rights (an API key's scopes)
do not take in reading what it created. `id` names it, as the first
answer did. Do not create it again, not even with a new key.
