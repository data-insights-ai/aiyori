# Legal holds

A legal hold keeps what a matter covers, such as an expected claim or an
investigation. While a hold is active, retention, account deletion and
the deletion of a message or file leave held content in place. You can
export a hold for counsel as one file that the server signs.

Only a **Compliance** account works with legal holds. An admin gives the
role under **Administration → People**, but cannot create or see holds.
A compliance account finds them under **Administration → Legal holds**
and sees no other part of the administration.

Every step asks for a reason. The hold keeps it under **Steps**, which
only compliance accounts see; the audit log names the step without it.

## Put people and channels on hold

1. Choose **New hold**.
2. Enter the **Matter**, such as the case's name.
3. Choose the **Custodians**. The hold keeps their messages in every
   conversation, their direct conversations, and the documents they
   created or wrote in.
4. Choose the **Channels** the hold keeps in full, public or private. You
   do not need to be a member.
5. If the matter covers only some days, set the **First day kept** and
   the **Last day kept**. An empty field keeps everything before or after.
6. Enter the **Reason** and choose **Put on hold**.

A hold takes no search query. It keeps what it names, whatever the
messages say.

While the hold is active:

- **Retention** does not remove held content.
- **A deleted message** disappears from the chat for everyone, with its
  files, and stays in the hold.
- **A channel's record** keeps the decisions, action items and questions
  the hold covers. When someone changes or removes one, the record shows
  the change as usual and the hold keeps what it was before.
- **A deleted account** leaves the person's held messages and the name
  and address the hold recorded. The deletion names what it kept and why
  (GDPR Art. 17(3)(e)).
- **An anonymous poll** that is still open keeps a deleted person's vote,
  so closing names them among those who voted, never with their choice.
  For that the server keeps a note that they left a conversation in
  which a held anonymous poll is open. The note names no poll and no
  vote. It goes when no anonymous poll in that conversation is open any
  more.
- **Encrypted channels** are kept and exported as ciphertext only. To
  stop new encrypted channels while a hold is active, turn on **Forbid
  new encrypted channels while a hold is active** and enter a reason.

To change what a hold names, open it and choose **Change**. If someone
else changed it in the meantime, open it again.

## Export a hold

1. Open the hold, choose **Export** and enter the reason.
2. The server writes the export in the background, in steps, and saves
   each. An export of any size finishes, and a restart or an update of
   the server only interrupts it: it goes on from the last saved step,
   after a crash within a few hours. When it shows **Ready**, choose
   **Download** and enter the reason.

An export shows **Failed** when its steps failed ten times in a row, or
when none began for 7 days. Ask for a new one then.

An export can be downloaded once. The server deletes it after the
download, or after 7 days without one. Ask for a new export when you
need another copy.

The export is a zip file with:

- every held message as JSON Lines, with its edits, deletion, priority,
  acknowledgements (who and when), reactions, answers to its buttons
  and forms, and files, and each conversation's members over time; an
  acknowledgement or reaction taken back while the hold kept the message
  is there with `withdrawnAt`, and an answer that left the chat with its
  deleted message or its erased author is marked `kept`; a vote on a
  poll that the voter replaced while the hold kept the poll is there
  with `replacedAt`, beside the vote that replaced it; an anonymous
  poll has no answers, only `anonymousPoll`: the counts its closing
  showed (none while open or where fewer than three voted) and who
  voted, without times, never who chose what (a hold keeps no
  anonymous choice, and closing or deleting the poll removes them); a
  poll of an end-to-end encrypted conversation has `ballots`: who voted
  and when, each choice only as the ciphertext the voter's device
  sealed, with `replacedAt` and `kept` as for votes; its anonymous poll
  has `anonymousPoll` with who voted, without times, and once closed
  `ballots`, the sealed ballots without names, none if fewer than three
  came;
- for a conversation with a record, `record.jsonl`: every decision,
  action item and question the hold covers, with who proposed it, the
  message it comes from, all its versions while on hold (`versions`,
  oldest first) and who changed (`replaced`) or removed (`removed`) it
  and when; a change from before the hold is not there;
- for a conversation with documents, `documents-00000.jsonl` and on: a line for each
  document the hold covers with its current text (`type` `document`), then
  one for each earlier version kept (`version`) and each change (`commit`),
  with who wrote it and when. `markdown` holds the text to read, `content`
  and `steps` the editor's own form; `comments` says which words of the
  text a message of the thread is about. What retention removed before the
  hold is not there;
- for a conversation with data sets, `data-sets-00000.jsonl` and on: a line
  for each row the hold covers, with its data set, its `cells`, whose rights
  and which workflow wrote it and when, and `removedAt` once it was replaced
  or removed. A workflow's first write that waits for a person to accept it
  is one line with all its rows (`waiting`). Accepted and written, its rows
  are there twice: as they are, and as a copy with `removedAt`, the time
  of the decision;
- the files as they were uploaded, each with its malware check (`state`,
  `scan` and `threat`) in its message;
- under `quarantine/`, the files the malware scanner blocked, kept as
  evidence with the suffix `.quarantined` so that no system opens or
  runs them; `manifest.json` marks them `quarantined`. Open them only
  in an isolated environment;
- the same conversations in RSMF 2.0, the chat format that review
  platforms such as Relativity import; a file's malware check is in its
  message's custom fields (`<file>.state`, `.scan`, `.threat`);
- `manifest.json`, which lists every other file with its size and SHA-256;
- `manifest.sig`, the server's Ed25519 signature over `manifest.json`.

### Verify an export

1. Copy the public key under **Export signing key** on the Legal holds
   page.
2. Check `manifest.sig` over `manifest.json` with that key.
3. Check that the archive holds exactly the files the manifest lists.
4. Check each file's size and SHA-256 against the manifest.

The key changes only when the operator changes `INTEGRATION_KEY`. Keep a
copy of it with the exports.

## Release a hold

Open the hold, choose **Release** and enter the reason. The next
retention run removes what only this hold kept. Content that another
active hold covers stays. A released hold stays in the list with the
history of its exports.

Everything on this page also works through the API and MCP, with a
compliance account's key and the scopes `holds:read` and `holds:write`.
