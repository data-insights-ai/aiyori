# Anonymous ballots

How anonymous polls in end-to-end encrypted channels work: the goal, who
is defended against whom, the protocol with its exact parameters, what
the server learns, what was decided and why, what is known not to hold,
and where the code and its tests are. No cryptographer outside the
project has reviewed this protocol yet.

Encrypted channels themselves (MLS, RFC 9420, by ts-mls; keys, devices,
trust) are described in
[ADR 0006](../adr/0006-end-to-end-encryption.md) and
[End-to-end encryption](../explanation/encryption.md); polls in general
in [Record, documents and polls](../explanation/documents-and-polls.md).

## Goal

In a poll of an encrypted channel whose ballot is anonymous:

1. **Secrecy.** The server reads no question, option, choice or count.
2. **Anonymity.** Neither a member nor a server that keeps to the protocol
   and records nothing beyond it links a ballot to the member who cast
   it, beyond what the result itself tells. A server that steers or
   records the requests can link ballots by their time
   ([The server alone](#what-each-party-can-do)), and so can whoever has a
   copy of the database made while the poll was open
   ([Copies](#copies)).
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

| Use                          | Primitive                                                                                                       | Server                                                                                                | Browser                                                                                                                            |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| blind signature              | RFC 9474, RSABSSA-SHA384-PSS-Randomized: 3072-bit modulus, e = 65537, salt 48 bytes, 32-byte message randomizer | `github.com/cloudflare/circl` v1.6.5, `blindsign/blindrsa` (BSD-3-Clause), Go's `crypto/rsa` for keys | `@cloudflare/blindrsa-ts` 0.4.6 (Apache-2.0), which computes on `sjcl` 1.0.9 (BSD-2-Clause or GPL-2.0) and verifies with WebCrypto |
| signatures                   | Ed25519                                                                                                         | Go's `crypto/ed25519`                                                                                 | ts-mls's ciphersuite (`@noble/curves` or WebCrypto)                                                                                |
| sealing                      | AES-256-GCM, random 12-byte nonce                                                                               | none                                                                                                  | WebCrypto                                                                                                                          |
| the poll's secret and digest | HMAC-SHA256 under MLS-Exporter("aiyori anonymous ballot", "", 32), RFC 9420, 8.5                                | none                                                                                                  | WebCrypto; ts-mls 2.0.0                                                                                                            |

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
   for its owner, and for one poll; the server's poll round deletes it
   then.
2. The author's device puts the public key, the votes' mode
   (`changeable` or `final`) and `closesAt` **into the poll's MLS
   message**, beside the question and the options, and posts it. In clear
   the server gets the same mode, `closesAt`, the key's id and the
   poll's digest (below).
3. `closesAt` is required, 15 minutes to 30 days ahead. Nobody closes
   the poll earlier, and its message is not edited.
4. Every device derives the poll's two values from the exporter secret
   `E` of the epoch the message was sealed in:
   - the **secret** its ballots are sealed under,
     `HMAC(E, "aiyori anonymous poll secret\n{channelId}\n{pollId}")`;
   - the **digest** of all a member votes by, `HMAC(D, content)` with
     `D = HMAC(E, "aiyori anonymous poll digest\n{channelId}\n{pollId}")`
     and `content` the JSON array of question, options, whether several
     may be chosen, public key, mode and `closesAt`.

   It keeps these two, not `E`, until 7 days after `closesAt`, and
   erases them and the result as it leaves the group. They are in no
   backup.

The digest is what makes a member who was shown another poll visible to
the others. It is keyed because the server sees it: a plain hash would
let the server try likely questions. To the server it is a random value,
the same for every voter of the poll, and of no use in another poll. A
member of the group knows the key and still cannot make two polls with
one digest: that would be a collision of HMAC-SHA256.

While the poll is open its page shows the **poll code**: SHA-256 of the
poll's id and digest, as twelve groups of five digits. Members who
compare it before they vote find out that they were shown different
polls before a vote can be linked.

Devices use only the key, the mode and the time sealed in the message.
They refuse a key that is not 3072 bits with e = 65537. They take no vote
where the server's description of the poll differs from the sealed one,
or where the poll is not from a verified device of the member the server
names as its author.

### 2. The token

As the member presses **Vote**, their device

1. makes a new Ed25519 key pair for this poll, the _voter key_;
2. prepares the message
   `aiyori ballot token\n{pollId}\n{voterKey}` (RFC 9474 Prepare: a
   random 32-byte prefix) and blinds it with the poll's public key;
3. stores voter key, prefix, blinded message and the blinding's inverse,
   then sends the blinded message (`issueBallotToken`) as the member,
   with its session, signed by the **device's MLS signature key** over
   `aiyori ballot token request\n{channelId}\n{pollId}\n{digest}\n{generation}:{epoch}\n{blinded}`.

The server checks membership, that the device sits in the group, the
signature, that the digest is the one the author posted, that generation
and epoch are the group's current ones, and that the member has no token
of this poll. It stores the request and
answers the blind signature. The same blinded message from the same
member gets the same signature again, so a lost answer costs no vote;
another one is refused (409).

The device unblinds, verifies the token with the sealed public key and
erases the blinded message and the inverse.

**This verification is a security requirement.** A token that fails it is
never used, and the device asks for no other: it does not vote in this
poll. [Decision 8](#what-was-decided) says why.

### 3. The ballot

1. The plaintext is `{"v":1,"kind":"anonymousBallot","choice":[…]}`,
   the choice sorted, padded with spaces to 256 bytes.
2. It is sealed under the poll's secret with AES-256-GCM. The associated
   data is
   `aiyori anonymous ballot\n{channelId}\n{pollId}\n{digest}\n{voterKey}\n{revision}`.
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
and sends no other request because of it; a changed vote asks the server
for nothing as the member presses the button either. A ballot whose time
passed while the app was closed, or by more than two minutes while the
machine slept, gets a new random time instead of being sent at once: sent
together as the member comes back, two polls' ballots would point to one
person. One still unsent at `closesAt` does not count, and the page says
so; of a changed vote the earlier one counts then.

The wait mixes the ballots of members who vote within about the same
hour. It does not hide a member who votes hours apart from the others
from whoever records times or holds a copy of the open poll, and it does
not stop a server that steers the requests
([The server alone](#what-each-party-can-do)).

### 5. Sending

`POST /api/v1/anonymous-ballots` with the poll's id and the ballot, by
`fetch` with `credentials: "omit"`, `referrerPolicy: "no-referrer"` and
`cache: "no-store"` and no header of ours. The server refuses a request
with a cookie or an `Authorization` header (422), and answers one of an
unknown poll as one whose token does not verify. It verifies token and
signature before it locks the poll or opens a transaction, refuses a voter
key of small order, whose signatures anyone can make, then stores
the ballot, or replaces the one of this voter key where the revision is
higher and votes are changeable.

The route stands outside everything that records requests: no access
log, no request id, an unsampled trace, no audit entry, no count per
address in Redis, no realtime event, no kept answer. A fault of the
server's own is logged as one fixed sentence. In place of the limit per
address, one process first reads a ballot whole, up to 8 KiB and within
5 seconds, and only then takes one of 8 turns to check and store it (up
to 10 seconds): few enough to leave database connections to everyone
else. A ballot waits up to 3 seconds for its turn, then the answer is 503
and the device tries again after a new random wait. A sender that is slow
holds a connection and no turn, and is answered 408.

Only an answer about the ballot itself ends the device's attempts: 409
(the poll closed, or its box holds another ballot of the voter key) and
422 (the ballot does not verify), as a problem of Aiyori's own type.
After any other answer, a proxy's among them, or none, the ballot waits
anew as under Timing, until `closesAt`. If no answer came by then, the
page says that the vote is unconfirmed, and the count tells whether it
arrived.

### 6. Storage

`chat.ballot_tokens` holds poll, member, generation, epoch, digest,
blinded message and the device's signature; `chat.anonymous_ballots`
holds poll and ballot. Neither has a time, a sequence or a request id, and
the two share no value but the poll's id. Until the poll closes, though,
the rows stand on disk in about the order they came
([Copies made while a poll is open](#copies)). While the poll is open the
API lists neither and reports no count, only to each member whether they
voted.

All four tables are vacuumed for a single dead row.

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

1. takes the requests whose signature is by a device that was the
   member's and trusted in the group at the generation and epoch it names.
   If one of them names another digest than this device's own poll, the
   members were shown **different polls**: no result shows, and the page
   says how many others saw another one. An honest server refuses such a
   request, so no member can bring this about alone. Otherwise the
   members are counted: `asked`;
2. keeps the ballots whose token verifies for this poll and their voter
   key and whose signature holds, the highest revision of each voter
   key: `box`;
3. takes the ballots beyond `asked` as **unproven**. The server says how
   many requests it erased with their accounts; that is its word alone. No
   result shows if more are unproven than that;
4. shows no result of fewer than 3 ballots or fewer than 3 in `asked`. It
   shows the poll code then and says that a low count can also mean that
   members were shown different polls;
5. opens the ballots; one that does not open or holds no valid choice is
   named as spoiled;
6. shows no result if any are unproven and the leading option is not
   ahead of the next by more than their number, as leaving them out could
   then change the outcome; otherwise it shows the result with a warning
   that names their number;
7. says so if its own ballot is missing or in an earlier revision than
   the server confirmed;
8. shows a check code, SHA-256 of the poll's id, its digest and the box,
   as twelve groups of five digits, which members can compare.

A result once counted is kept on the device, and so is the finding that
members were shown different polls, whatever the server lists later.

## What the server learns

| When                  | What                                                                                        |
| --------------------- | ------------------------------------------------------------------------------------------- |
| as the poll is posted | that it is an anonymous poll, its mode, `closesAt` and digest                               |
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

  It can **undo the random wait** if it departs from the protocol. It can
  hold back the answers to token requests, so that only one member has a
  token in some window: the ballot that comes in it, or first after it, is
  theirs. Or it can refuse a ballot as busy (503) again and again: the
  same voter key comes back each time, and who was online every time is
  soon one member. Devices cannot tell either from a slow or busy server.
  The server then knows whose a ballot is. What the ballot says it learns
  only with the poll's secret, so with the help of a member, or from a
  result that tells it.

  It can also **end a member's vote with one wrong answer**: a device that
  gets a token that does not verify asks for no other, so the member has
  no vote in this poll. Their page says that the server's answer did not
  fit and asks them to tell the others.

- **The server and one member** can add ballots with valid choices, up to
  the number of members who asked for a token and cast nothing, and can
  **replace** ballots: take out honest ones and put in as many of their
  own. The number still fits, so the count shows no doubt. Only the
  device whose ballot is gone notices: it says that the vote is missing,
  and asks its owner to tell the others, as no other device can know.
  Ballots beyond the number of requests are unproven: they change no
  outcome, and the counts shown carry a warning.
- **The server and any member who helps it** can send members different
  polls under one id, each with another key or other options, to learn who
  voted for what. The helper need not be the author: the server can name
  the member who sealed the second poll as its author to those it shows it
  to. The requests then name different digests, each signed by its
  member's device. A server that lists them gives itself away on every
  device. One that hides from each member the requests of the others
  leaves too few proven votes for a result, unless it forms groups of at
  least three, in which it and those who help it may count. Members who
  get no result see the poll code and that the reason may be different
  polls; a group of three or more sees a result with a check code of its
  own. Either way only comparing the codes, or people who voted missing
  from the list of voters, shows it. Comparing the poll code while the
  poll is open shows it before a vote is linked.
- **A member** gets one token, cannot use another's (it is bound to the
  voter key) and cannot use one in another poll (it is bound to its id).
  A member can hand their voter key to someone else.
- **Everyone** learns a choice where the result gives it away: a
  unanimous poll, or all voters but one comparing notes.
- **The tables afterwards** link nothing: no time, no order, no shared
  value. This is tested (below). For copies made before the closing see
  [Copies made while a poll is open](#copies).
- **Whoever watches the database or its WAL while the poll is open**, or
  keeps the WAL, sees when each row was written.
- **A device's thief** finds the vote the device cast, until 7 days after
  `closesAt`, and the poll's secret, which opens every ballot of that
  poll but names nobody. While the group is in the poll's epoch, and 7
  days after, the device also holds that epoch's exporter secret, from
  which the secrets of all polls posted in it follow.

## Why it is built this way

- **Tokens in the list are no bearer tokens.** Devices must see tokens to
  verify them, so any reader could cast another's again. A token signs a
  voter key, which signs the ballot.
- **Key, mode and time are sealed in the poll's message**, as a server
  could mark members by giving each another public key, or call the poll
  open and collect votes with names. The digest covers them against a
  member who helps the server.
- **All ballots use the secret of the poll's epoch.** Sealed in the epoch
  it is cast in, a ballot would tell its voter apart. The price: a device
  that joined later, or was restored from the backup, neither votes nor
  counts, and a member removed since keeps the secret.
- **Nothing is listed or counted before the poll closed**, as a growing
  list would tell when each member voted. That holds for a legal hold's
  export too.
- **Nobody closes a poll by hand**, which could be timed right after one
  ballot.
- **A ballot is padded**, as its length told how many options it held.
  The open ballots of sealed polls are not.

## What was decided

Independent reviews inside the project, made by AI agents, went through
these questions before the first release. No cryptographer outside the
project has.

1. **Is the protocol sound for its goals?** Yes against a member, against
   whoever reads the database after the poll closed, and against a server
   that keeps to the protocol and records nothing beyond it. Not against a
   server that steers or records the requests, or a reader of a copy made
   while the poll was open: they can link a ballot to its voter, though
   not read it without the poll's secret. Until
   the digest was added, a member and the server together could give each
   member a poll of their own unnoticed; now comparing codes shows it.
   Binding the token to a fresh Ed25519 key is enough against reuse. The
   signed texts begin with fixed words of their own, which no signature
   of MLS begins with.
2. **Room for a server with one member**: accepted and documented. A
   second signed statement after closing would show who abstained, and
   needs every voter to come back.
3. **The address of the ballot's request**: stated, not hidden. A relay
   (Oblivious HTTP, RFC 9458) helps only where another party runs it,
   which a self-hosted installation does not have. The handbook tells
   members to vote from a shared network if it matters.
4. **The wait**: kept, up to an hour, and extended to machines that
   slept. It mixes only votes cast within about the same hour, and does not
   help against a server that holds back tokens or refuses ballots. Fixed
   rounds would hide the time better but lose the votes of whoever is
   offline in the round, and would not stop such a server either, as it
   still chooses who gets a token.
5. **One secret for all ballots of a poll, for 7 days after closing**:
   kept, as every device has to open the box to count. It is derived per
   poll, so what a device keeps for one poll opens no other.
6. **`sjcl` in the browser**: accepted. Its timing depends on the blinding
   factor and the message, both fresh for each poll, and the computation
   runs once on the voter's own device. We know of no maintained
   alternative that implements RFC 9474.
7. **circl's `BlindSign` on chosen input**: accepted. It blinds the
   private operation and signs one message per member and poll, again if
   the same request comes again, with a key used for nothing else and
   deleted at closing.
8. **No proof that the key was made honestly**: accepted, because the
   device verifies the token. The blinding does not hide everything under
   every key: where a prime `p` of the modulus has `p - 1` divisible by
   65537, the request tells the residue class of its message, by which a
   server could know the ballot again. But a valid signature of a message
   exists only if that class is the trivial one, so all tokens that verify
   are of one class and none stands out. That holds only while a device
   never uses a token that fails and never makes a second request after
   one. The check of size and exponent stays.
9. **Comparing a code by hand**: kept, as the last means against a server
   that lists members different boxes or shows them different polls. The
   check code covers poll and box. The poll code covers the poll alone and
   shows while the poll is open, and where there is no result.
10. **Three ballots as the minimum, fewer deleted at closing**: kept. With
    two, each voter knows the other's. As members who were each shown a poll
    of their own see too few votes as well, the page says so and shows the
    poll code. A unanimous result shows, and the
    handbook says what that tells: hiding it would tell the same.
11. **Unproven ballots under a warning**: kept where the lead is larger
    than their number. Without it, one deleted account would take the
    result from everyone.
12. **A bound per process instead of a limit per address**: kept, with
    ballots checked before they touch the poll's row. A limit that ties
    no address to a ballot would need another token, with the same
    questions as this one.

## Copies made while a poll is open {#copies}

Closing rewrites the tables. It does not reach what was copied out of
them before:

- **Dead rows.** The rows it replaces stay in the tables' files until
  autovacuum comes, normally within about a minute, and later while a
  long transaction runs. Their bytes can stay in a page until something
  else is written there. Reading them takes access to the files.
- **Nightly dumps** made while a poll is open (`BACKUP_KEEP_DAYS`, 14 by
  default) hold who had asked for a token and which ballots had come by
  then. They hold no times, but a dump copies a table in the order its
  rows stand on disk, so **a single dump holds about the order in which
  the tokens and the ballots came**. A ballot comes within the hour after
  its token, so members who voted hours apart have the same place in both
  lists, and their ballots are linked to them. Members who voted within
  the same hour are mixed.
- **Base backups** made while a poll is open are copies of the files and
  hold the same order. **The WAL archive**, where an operator keeps one,
  holds the order and time of every write.

A ballot in a copy is ciphertext. A linked one names a choice to whoever
also has the poll's secret, such as any member, or where the result
tells it.

An operator for whom this matters keeps backups encrypted, and away from
people who are members of such channels.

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
- The digest does not cover files attached to the poll's message.
- That members were shown different polls the page finds out by itself
  only after the poll closed, when the votes were cast, and not if the
  server hides the others' requests. Before that, and then, only members
  who compare the code find out.
- A server that holds back tokens or keeps refusing ballots can find out
  whose a ballot is, whatever the device waits.
- Many senders at once can still fill the 8 turns of a process with
  whole ballots, valid or not, and delay others'. Nothing in Aiyori counts
  them per address; a limit on connections in front of it is the
  operator's.
- The request that brings a ballot shows its address, and often the same
  browser holds a session from that address at the time. In a small
  office behind one address this tells little; at home it can tell whose
  the ballot is. No proxy separates the two.
- The random wait spreads ballots over an hour at most. In a poll with
  few voters who vote hours apart, the time of the ballot tells whose it
  is to whoever records times outside Aiyori, watches the database or has
  a copy of it made before the poll closed. A vote cast shortly before
  `closesAt` waits only for a part of what is left and is barely hidden.
- An operator's own proxy, load balancer or packet capture in front of
  Aiyori may record the request. Aiyori's own Caddy configuration writes
  no access log, but Caddy logs a request it could not pass on, such as
  one that comes while the api restarts, with its address and time.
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
  epoch secrets (7 days). Deleting the poll does not erase it, or the
  result, from devices before, as it does not erase an opened message.
- Rolled back to an earlier release, the server ignores these polls and
  shows none. That release does not know the tables either: a person
  erased under it keeps their row in `chat.ballot_tokens`, and a poll
  deleted under it keeps its rows until its message is removed for good.

## Where the code is

| Part                                   | Path                                                                                                                                           |
| -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| keys, blind signing, checks            | `internal/chat/polls/blind/`                                                                                                                   |
| rules: token, ballot, lists, closing   | `internal/chat/polls/ballots.go`                                                                                                               |
| the route that records nothing         | `internal/app/unrecorded/`, mounted in `internal/app/routes.go` and `serve.go`                                                                 |
| storage, closing's rewrite             | `internal/chat/postgres/ballots.go`, `internal/chat/postgres/queries/sealed_anonymous_polls.sql`, migration `00062_anonymous_sealed_polls.sql` |
| API contract                           | `api/core.yaml`: `createBallotKey`, `issueBallotToken`, `castAnonymousBallot`, `listBallotTokens`, `listAnonymousBallots`                      |
| the device: token, ballot, wait, count | `web/src/features/encryption/crypto/anonymous/`                                                                                                |
| the poll's secret and digest           | `web/src/features/encryption/crypto/groups/pollKeys.ts`                                                                                        |
| the request without a session          | `web/src/features/encryption/apiServer.ts` (`castAnonymousBallot`)                                                                             |
| what the page shows and when it sends  | `web/src/features/encryption/polls/` (`AnonymousSealedPoll.tsx`, `BallotSender.tsx`)                                                           |

| Attack or property                                                                                                                                                                                          | Test                                                                                                                          |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| a second token, a token for another poll or key, a ballot replayed, late or changed, a voter key of small order                                                                                             | `internal/chat/polls/ballots_test.go`, `internal/chat/polls/blind/blind_test.go`                                              |
| a ballot with a session or another field; nothing logged, no id, no sampled trace                                                                                                                           | `internal/app/unrecorded/unrecorded_test.go`, `internal/app/ballots_test.go`, `web/src/features/encryption/apiServer.test.ts` |
| row order, `xmin`, times and shared columns after closing                                                                                                                                                   | `internal/chat/postgres/ballots_integration_test.go`                                                                          |
| an erasure that runs into the closing                                                                                                                                                                       | `internal/chat/postgres/ballots_integration_test.go`                                                                          |
| a poll of their own for each member, found by the poll code while open and by the count after; options swapped for one, groups with hidden requests, an unverified sender                                   | `web/src/features/encryption/crypto/anonymous/splitPoll.test.ts`                                                              |
| slow senders, turns, size                                                                                                                                                                                   | `internal/app/unrecorded/unrecorded_test.go`                                                                                  |
| fewer than three ballots                                                                                                                                                                                    | `internal/chat/polls/ballots_test.go`, `internal/chat/postgres/ballots_integration_test.go`, `anonymousBallots.test.ts`       |
| tokens signed for nobody, a false number of erased requests, invented requests, a token that does not verify, dropped and replaced ballots, lists that differ, late changes, the wait, a machine that slept | `web/src/features/encryption/crypto/anonymous/anonymousBallots.test.ts`, `delay.test.ts`                                      |
| browser and server compute the same                                                                                                                                                                         | `internal/chat/polls/blind/testdata/vectors.json`, checked by `blind_test.go` and `vectors.test.ts`                           |
