# Anonymous ballots: review brief

What an outside reviewer needs to judge anonymous polls in end-to-end
encrypted channels: the goal, who is defended against whom, the protocol
with its exact parameters, what the server learns, where the code is,
what is known not to hold, and what we ask. The feature is built on the
branch `feat/anonymous-sealed-polls` and is neither merged nor released
before this review.

Encrypted channels themselves (MLS, RFC 9420, by ts-mls; keys, devices,
trust) are described in
[ADR 0006](../adr/0006-end-to-end-encryption.md) and
[End-to-end encryption](../explanation/encryption.md); polls in general
in [Record, documents and polls](../explanation/documents-and-polls.md).

## Goal

In a poll of an encrypted channel whose ballot is anonymous:

1. **Secrecy.** The server reads no question, option, choice or count.
2. **Anonymity.** Neither the server nor a member links a ballot to the
   member who cast it, beyond what the result itself tells.
3. **One vote each.** A member has at most one counted ballot.
4. **Eligibility.** Only members whose device was in the group vote.
5. **Same result.** Members' devices count the same box the same way,
   and members can compare that they did.

Not goals: hiding who took part (the server learns it as they vote, the
members once the poll closed); receipt-freeness and resistance to
coercion (a voter can show their device); availability against a server
that refuses service.

## Who might attack

| Party                               | Has                                                                                                                                      |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| the server's operator               | the database at any moment, `SECRETS_KEK`, the api's memory, every request with its address and time; may answer each device differently |
| a reader of the database afterwards | a dump, a base backup, WAL files                                                                                                         |
| a member                            | the poll's secret, both lists once the poll closed, their own device                                                                     |
| the poll's author                   | as a member, and what is sealed in the poll                                                                                              |
| a thief of a device                 | what that device stores                                                                                                                  |

A server that serves the web app can serve changed code. That holds for
all of Aiyori's encryption in the browser (ADR 0006) and is not examined
here. Two parties together are treated under
[What each party can do](#what-each-party-can-do).

## Primitives and libraries

| Use               | Primitive                                                                                                       | Server                                                                                                | Browser                                                                                                                            |
| ----------------- | --------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| blind signature   | RFC 9474, RSABSSA-SHA384-PSS-Randomized: 3072-bit modulus, e = 65537, salt 48 bytes, 32-byte message randomizer | `github.com/cloudflare/circl` v1.6.5, `blindsign/blindrsa` (BSD-3-Clause), Go's `crypto/rsa` for keys | `@cloudflare/blindrsa-ts` 0.4.6 (Apache-2.0), which computes on `sjcl` 1.0.9 (BSD-2-Clause or GPL-2.0) and verifies with WebCrypto |
| signatures        | Ed25519                                                                                                         | Go's `crypto/ed25519`                                                                                 | ts-mls's ciphersuite (`@noble/curves` or WebCrypto)                                                                                |
| sealing           | AES-256-GCM, random 12-byte nonce                                                                               | none                                                                                                  | WebCrypto                                                                                                                          |
| the poll's secret | MLS-Exporter("aiyori anonymous ballot", "", 32), RFC 9420, 8.5                                                  | none                                                                                                  | ts-mls 2.0.0                                                                                                                       |

No primitive is written by us. We know of no published audit of circl's
`blindrsa`, of `blindrsa-ts` or of ts-mls. `sjcl`'s big numbers are not
constant time, and `sjcl` is in maintenance only.

## Protocol

All binary values are standard base64 with padding, in JSON and inside
the signed texts. `\n` is one line feed; no text ends with one. Ids are
lower-case UUIDs.

### 1. The poll

1. The author's browser asks the server for a key
   (`createBallotKey`): a new RSA key pair per poll. The private half is
   stored sealed under `SECRETS_KEK`. An unused key is good for an hour,
   for its owner, and for one poll.
2. The author's device puts the public key, the votes' mode
   (`changeable` or `final`) and `closesAt` **into the poll's MLS
   message**, beside the question and the options, and posts it. In clear
   the server gets the same mode, `closesAt` and the key's id.
3. `closesAt` is required, 15 minutes to 30 days ahead. Nobody closes
   the poll earlier, and its message is not edited.
4. Every device that opens the message keeps the exporter secret of the
   epoch the message was sealed in, for this poll, until 7 days after
   `closesAt`, and erases it when it leaves the group. It is in no
   backup.

Devices use only the key, the mode and the time sealed in the message.
They refuse a key that is not 3072 bits with e = 65537, and take no vote
where the server's description of the poll differs from the sealed one.

### 2. The token

As the member presses **Vote**, their device

1. makes a new Ed25519 key pair for this poll, the _voter key_;
2. prepares the message
   `aiyori ballot token\n{pollId}\n{voterKey}` (RFC 9474 Prepare: a
   random 32-byte prefix) and blinds it with the poll's public key;
3. stores voter key, prefix, blinded message and the blinding's inverse,
   then sends the blinded message (`issueBallotToken`) as the member,
   with its session, signed by the **device's MLS signature key** over
   `aiyori ballot token request\n{channelId}\n{pollId}\n{generation}:{epoch}\n{blinded}`.

The server checks membership, that the device sits in the group, the
signature, that generation and epoch are the group's current ones, and
that the member has no token of this poll. It stores the request and
answers the blind signature. The same blinded message from the same
member gets the same signature again, so a lost answer costs no vote;
another one is refused (409).

The device unblinds, verifies the token with the sealed public key and
erases the blinded message and the inverse.

### 3. The ballot

1. The plaintext is `{"v":1,"kind":"anonymousBallot","choice":[…]}`,
   the choice sorted, padded with spaces to 256 bytes.
2. It is sealed under the poll's secret with AES-256-GCM. The associated
   data is
   `aiyori anonymous ballot\n{channelId}\n{pollId}\n{voterKey}\n{revision}`.
3. The voter key signs the associated data, `\n{nonce}\n{ciphertext}`.
4. The ballot is: voter key, prefix, token, revision, nonce, ciphertext
   (272 bytes), signature. It names no person, device, leaf, epoch or
   time.

A changed vote is a new ballot of the same voter key with the revision
one higher; a change made before the first ballot went keeps revision 1.
On a `final` poll the first ballot of a voter key stands.

### 4. Timing {#timing}

The device does not send the ballot as the member votes. It draws a
time, uniformly between `min(60 s, r/8)` and `min(60 min, r/2)` from now,
`r` being what is left until `closesAt`, with
`crypto.getRandomValues`. The app sends it then, on whatever page it is,
and sends no other request because of it. A ballot whose time passed
while the app was closed gets a new random time when the app starts,
instead of being sent at once. One still unsent at `closesAt` does not
count, and the page says so.

### 5. Sending

`POST /api/v1/anonymous-ballots` with the poll's id and the ballot, by
`fetch` with `credentials: "omit"`, `referrerPolicy: "no-referrer"` and
`cache: "no-store"` and no header of ours. The server refuses a request
with a cookie or an `Authorization` header (422), and answers one of an
unknown poll as one whose token does not verify. It verifies token and
signature, then stores the ballot, or replaces the one of this voter key
where the revision is higher and votes are changeable.

The route stands outside everything that records requests: no access
log, no request id, an unsampled trace, no audit entry, no count per
address in Redis, no realtime event, no kept answer. A fault of the
server's own is logged as one fixed sentence. In place of the limit per
address, one process first reads a ballot whole, up to 8 KiB and within
5 seconds, and only then takes one of 16 turns to check and store it (up
to 10 seconds). A ballot waits up to 3 seconds for its turn, then the
answer is 503 and the device tries again after a new random wait. A
sender that is slow holds a connection and no turn, and is answered 408.

Only an answer about the ballot itself ends the device's attempts: 409
(the poll closed, or its box holds another ballot of the voter key) and
422 (the ballot does not verify), as a problem of Aiyori's own type.
After any other answer, a proxy's among them, or none, the
ballot waits anew as under Timing, until `closesAt`.

### 6. Storage

`chat.ballot_tokens` holds poll, member, generation, epoch, blinded
message and the device's signature; `chat.anonymous_ballots` holds poll
and ballot. Neither has a time, a sequence or a request id, and the two
share no value but the poll's id. While the poll is open the API lists
neither and reports no count, only to each member whether they voted.

Within a minute after `closesAt` the server closes the poll in one
transaction: it deletes the private key, and deletes and writes both
tables' rows anew, sorted by member and by voter key, so neither their
place nor their `xmin` keeps an order. A box of fewer than 3 ballots is
deleted instead of written again, a legal hold or not: each voter would
know the others'. The API then lists none and says `tooFew`. Afterwards
one audit entry per member says that they voted.

### 7. Counting

Each device lists both tables (`listBallotTokens`,
`listAnonymousBallots`) and

1. counts the members with a request whose signature is by a device that
   was theirs and trusted in the group at the generation and epoch it
   names: `asked`;
2. keeps the ballots whose token verifies for this poll and their voter
   key and whose signature holds, the highest revision of each voter
   key: `box`;
3. takes the ballots beyond `asked` as **unproven**. The server says how
   many requests it erased with their accounts; that is its word alone. No
   result shows if more are unproven than that;
4. shows no result of fewer than 3 ballots or fewer than 3 in `asked`;
5. opens the ballots; one that does not open or holds no valid choice is
   named as spoiled;
6. shows no result if any are unproven and the leading option is not
   ahead of the next by more than their number, as leaving them out could
   then change the outcome; otherwise it shows the result with a warning
   that names their number;
7. says so if its own ballot is missing or in an earlier revision;
8. shows a check code, SHA-256 of the box as twelve groups of five
   digits, which members can compare.

A result once counted is kept on the device, whatever the server lists
later.

## What the server learns

| When                  | What                                                                                        |
| --------------------- | ------------------------------------------------------------------------------------------- |
| as the poll is posted | that it is an anonymous poll, its mode and `closesAt`                                       |
| as a member votes     | who, from which device, when; that a member changed their mind only from revisions, not who |
| as a ballot comes     | the address, time, TLS and HTTP fingerprint of its request; voter key and revision          |
| never                 | question, options, choices, result                                                          |

## What each party can do

- **The server alone** cannot open a ballot. It can sign tokens for voter
  keys of its own, but it lacks the poll's secret: such a ballot is
  spoiled, and more of them than members asked make devices refuse the
  result. It can drop ballots: the voter's device sees it if its own is
  gone, and members see it if their codes differ. It can answer devices
  differently, which only comparing codes shows.
- **The server and one member** can add ballots with valid choices, up to
  the number of members who asked for a token and cast nothing. Beyond
  that the ballots are unproven: they change no outcome, and the counts
  shown carry a warning. This is the gap between the two lists that
  blind signatures leave open.
- **The server and the author** can seal another public key than others
  see only by sending different poll messages; MLS delivers one message
  to all, but a server can withhold it from some and have the author
  send them another. The polls are then two messages with two ids.
- **A member** gets one token, cannot use another's (it is bound to the
  voter key) and cannot use one in another poll (it is bound to its id).
  A member can hand their voter key to someone else.
- **Everyone** learns a choice where the result gives it away: a
  unanimous poll, or all voters but one comparing notes.
- **The database afterwards** links nothing: no time, no order, no shared
  value. This is tested (below).
- **Whoever watches the database or its WAL while the poll is open**, or
  keeps the WAL, sees when each row was written.
- **A device's thief** finds the vote the device cast, until 7 days after
  `closesAt`, and the poll's secret, which opens every ballot of that
  poll but names nobody.

## Where the design was open, and what we chose

The design ([Record, documents and
polls](../explanation/documents-and-polls.md), "Polls, sealed") left
these open. Each time we took the more careful choice; each is for the
reviewer to confirm.

1. **Tokens in the list were bearer tokens.** Devices must see tokens to
   verify them, so any reader could have cast another's token again. A
   token now signs a voter key, which signs the ballot.
2. **A server could mark members by giving each another public key**, or
   call the poll open and collect votes with names. Key, mode and time
   are therefore sealed in the poll's message.
3. **"The server cannot add ballots without a signed request" holds only
   in number.** Nothing ties a ballot to a request, so requests without a
   ballot leave room (above).
4. **The epoch would tell voters apart** if each ballot were sealed in
   the epoch it is cast in. All use the secret of the poll's epoch. The
   price: a device that joined later, or was restored from the backup,
   neither votes nor counts, and a member removed since keeps the secret.
5. **A list or count that grows while the poll is open** would tell when
   each member voted. Nothing is listed before the poll closed.
6. **Closing by hand** could be timed right after one ballot. It is not
   offered.
7. **The length of a ballot** told how many options it held. It is
   padded. The open ballots of sealed polls are not.
8. **The limit per address** would have stored the address of each
   ballot. It is replaced by the bound per process, which protects less
   against a flood.

## Known limits

- Requests erased with their account cannot be proven. A device that has
  not counted yet then shows a warning, or no result where the vote was
  close. A lying server can bring about the same. A signed trace of the
  erased request would prove it, but the signature is a device's of the
  erased person, so none is kept.
- With unproven ballots shown under a warning, fewer than 3 of the
  ballots may be members'. The minimum counts proven requests, and a
  member who asked may have cast nothing.
- The server can claim `tooFew`, or lose the ballots: members see no
  result, and those who voted know only that they did.
- Many senders at once can still fill the 16 turns of a process with
  whole ballots, valid or not, and delay others'. Nothing in Aiyori counts
  them per address; a limit on connections in front of it is the
  operator's.
- The request that brings a ballot shows its address, and often the same
  browser holds a session from that address at the time. In a small
  office behind one address this tells little; at home it can tell whose
  the ballot is. No proxy separates the two.
- The random wait spreads ballots over an hour at most. In a poll with
  few voters who vote hours apart, the time of the ballot tells whose it
  is to whoever records times outside Aiyori or watches the database.
- An operator's own proxy, load balancer or packet capture in front of
  Aiyori may record the request. Aiyori's own Caddy configuration writes
  no access log.
- A revision above 1 is linkable to the same voter key's earlier ballot
  by a server that watches as it comes; not to the member.
- A ballot stays on the device that made it. Lost with its token taken,
  the vote is lost, and the person's other device cannot vote.
- A ballot already due is accepted after the channel was archived or its
  voter left: its token is the permission.
- A legal hold keeps the requests, without times, and once closed the
  ballots as ciphertext, without names; it does not keep a replaced
  ballot. An erased member's request goes; their ballot stays.
- The poll's secret stays on devices up to 37 days, longer than other
  epoch secrets (7 days).
- Rolled back to an earlier release, the server ignores these polls;
  nothing is lost and nothing is shown.

## Where the code is

| Part                                   | Path                                                                                                                                           |
| -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| keys, blind signing, checks            | `internal/chat/polls/blind/`                                                                                                                   |
| rules: token, ballot, lists, closing   | `internal/chat/polls/ballots.go`                                                                                                               |
| the route that records nothing         | `internal/app/unrecorded/`, mounted in `internal/app/routes.go` and `serve.go`                                                                 |
| storage, closing's rewrite             | `internal/chat/postgres/ballots.go`, `internal/chat/postgres/queries/sealed_anonymous_polls.sql`, migration `00062_anonymous_sealed_polls.sql` |
| API contract                           | `api/core.yaml`: `createBallotKey`, `issueBallotToken`, `castAnonymousBallot`, `listBallotTokens`, `listAnonymousBallots`                      |
| the device: token, ballot, wait, count | `web/src/features/encryption/crypto/anonymous/`                                                                                                |
| the poll's secret                      | `web/src/features/encryption/crypto/groups/pollSecrets.ts`                                                                                     |
| the request without a session          | `web/src/features/encryption/apiServer.ts` (`castAnonymousBallot`)                                                                             |
| what the page shows and when it sends  | `web/src/features/encryption/polls/` (`AnonymousSealedPoll.tsx`, `BallotSender.tsx`)                                                           |

| Attack or property                                                                                                                                | Test                                                                                                                          |
| ------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| a second token, a token for another poll or key, a ballot replayed, late or changed                                                               | `internal/chat/polls/ballots_test.go`, `internal/chat/polls/blind/blind_test.go`                                              |
| a ballot with a session or another field; nothing logged, no id, no sampled trace                                                                 | `internal/app/unrecorded/unrecorded_test.go`, `internal/app/ballots_test.go`, `web/src/features/encryption/apiServer.test.ts` |
| row order, `xmin`, times and shared columns after closing                                                                                         | `internal/chat/postgres/ballots_integration_test.go`                                                                          |
| slow senders, turns, size                                                                                                                         | `internal/app/unrecorded/unrecorded_test.go`                                                                                  |
| fewer than three ballots                                                                                                                          | `internal/chat/polls/ballots_test.go`, `internal/chat/postgres/ballots_integration_test.go`, `anonymousBallots.test.ts`       |
| tokens signed for nobody, a false number of erased requests, invented requests, another signing key, dropped ballots, lists that differ, the wait | `web/src/features/encryption/crypto/anonymous/anonymousBallots.test.ts`, `delay.test.ts`                                      |
| browser and server compute the same                                                                                                               | `internal/chat/polls/blind/testdata/vectors.json`, checked by `blind_test.go` and `vectors.test.ts`                           |

## Questions

1. Is the protocol sound for the goals above? In particular: is binding
   the token to a fresh Ed25519 key, instead of using the token as a
   bearer credential, sufficient against reuse, and are the texts that
   are signed unambiguous next to MLS's own signatures by the same device
   key?
2. Is the remaining room for a server with one member (requests without a
   ballot) acceptable if it is documented, or should abstaining be made
   visible, for instance by a second signed statement after closing?
3. Does the address of the ballot's request need an answer before
   release, such as Oblivious HTTP (RFC 9458) through a relay another
   party runs, or is it enough to say what is not hidden?
4. Is the wait enough: its spread, its shape near `closesAt`, the
   15-minute minimum? Should ballots instead go in fixed rounds?
5. Is one exporter secret for all ballots of a poll, kept until 7 days
   after it closes, acceptable, given what a stolen device then opens?
6. Is the use of `sjcl` in the browser acceptable? Its timing depends on
   the blinding factor and the message; both are fresh for each poll and
   the computation runs once, on the voter's own device.
7. Does circl's `BlindSign` on attacker-chosen input, once per member and
   poll with a key used for nothing else, leak anything through timing?
8. Is trusting the author's device to seal the key the server gave it,
   with no proof that the key was made honestly, acceptable? A device
   checks its size and exponent only.
9. Is comparing a code by hand enough against a server that lists
   different ballots to different members?
10. Are three ballots the right minimum, is deleting fewer at closing
    right, and should a unanimous result be shown?
11. Is it right to show a result with unproven ballots under a warning
    where the lead is larger than their number, or should any unproven
    ballot leave the poll without a result?
12. Is a bound per process, without a limit per address, enough against a
    flood, or is there a limit that does not tie an address to a ballot?
