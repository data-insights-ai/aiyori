# Run a load test

`make load` drives a running Aiyori with many virtual people, as the web
app would, and reports how the server holds up. Use it before a release
to find errors, slow queries, lock waits and memory or goroutines that
keep growing. It runs against the local stack; on one machine the load
test and the server share the CPU, so compare numbers between runs on
the same machine, not with a production host.

## What a virtual person does

The tool signs each person up through the API: an admin from an
invitation link, the others invited by it, each with a software passkey
of its own. It puts every 20 people in a team channel and everyone in
one company-wide channel (`load-company`), which is a large channel from
100 members on. Then each person:

- loads its conversation list and followed threads, opens a realtime
  connection and subscribes to the conversation it reads (its team's, or
  the company-wide one for every tenth person);
- watches the presence of its team (`watchPresence`);
- posts at its share of the overall rate: 5 % in the company-wide
  channel, 15 % as replies in a thread, half a reaction per message;
- refetches what the web app refetches for an event in the open
  conversation: for a new message the newest page, at once and then at
  most every 500 ms, marking read what it showed; for a reply the loaded
  pages; for a reaction the loaded pages and the followed threads (a
  single message and a thread's replies are read only while a link
  targets it or the thread is open, which the tool never does);
- follows positions as the web app does: an event that a conversation
  or a followed thread moved opens a window of one second, after which
  one `syncChanges` runs (the followed threads list, made stale by a
  reaction, reloads in the same window). A head older than the entry's
  is skipped. A channel whose head moved only by messages or a read is
  patched from it, unread only while it already was and is not read to
  its newest message. An entry refetches with `listMyChannels?id=` when
  it is a direct conversation, its name, settings, members or a mention
  of everyone moved, the head would turn it from read to unread, the
  list lacks it, or a personal change names it. The threads that moved
  refetch with one `listMyThreads?root=`; any reset, the first sync's
  included, reloads the followed threads, and a reset of a cursor or a
  change of the list itself the conversation list;
- connects again when its connection drops and, as the page does, asks
  the server to recover each topic from the offset it heard last (its
  own, the heads' and the open conversation's). Only a topic the server
  could not recover reloads the conversation list, the followed threads
  and the loaded pages once the window closes. The tool closes one
  connection every 10 seconds to test this.

Before the run, the people write a history (`-history`, 200,000 messages
by default) in the same channels: thread starts and replies, a reaction
on every fifth message, and each person's read position somewhere in it,
so the planner sees tables of a real size. The history goes through the
API, eight posts at a time, which writes about 1,000 messages a second on
a laptop: about four minutes for 200,000. The API fills every table a
post touches as the server does, where an SQL fixture would have to
follow each migration. The state file counts what was written; a later
run adds only what is missing. The run then waits until the relay has
delivered the history's events.

It runs only against this machine (`localhost`, `127.0.0.1` or `::1`):
it signs up people and writes messages where it runs. To load a test
host, name its host twice, in `-url` and in `-allow-remote`, for
example `-url https://test.example -allow-remote test.example`. Never
point it at a production host.

It changes no rate limit. Setup is paced by the limit for requests
without a session (600 a minute per address): each sign-up takes two
such requests, so 1,000 people take about four minutes the first time.
The state file keeps them for later runs.

## Run it

1. Start the stack from the commit you test: `make dev-up`. Before a
   release, start it from the last release's tag and keep it: the
   release gate (`dev/release.sh notes`) runs the new migrations once
   against the database this test filled.
2. Optionally, turn on `pg_stat_statements` so the report lists the
   queries by total time. Without it, the report lists the queries it
   saw running for longer than 100 ms. It stays on until `make
   dev-clean`:

   ```sh
   export AIYORI_STATE=$PWD/deploy/compose/.state
   C=deploy/compose/compose
   $C exec -T postgres psql -U postgres -c "alter system set shared_preload_libraries = 'pg_stat_statements'"
   $C restart postgres
   $C exec -T postgres psql -U postgres -d aiyori -c "create extension if not exists pg_stat_statements"
   ```

3. Run a ramp to find where latency or errors degrade, then a soak at a
   load below that:

   ```sh
   make load ARGS="-mode ramp -people 1000 -step 100 -step-for 2m"
   make load ARGS="-mode soak -people 1000 -rate 20 -duration 1h"
   ```

   The first run invites an admin (`load-admin@example.org`) and signs
   everyone up. The state, with every person's session and passkey, is
   in `deploy/compose/.state/load.json`; a run with more people adds
   them. Stop a run with Ctrl-C: it still prints the report of the whole
   run.

4. Remove the stack and its data, the load test's people included, with
   `make dev-clean`.

`go run ./internal/loadtest/cmd/aiyori-load -h` lists every flag. The
main ones:

| Flag | Default | Meaning |
|---|---|---|
| `-mode` | `soak` | `ramp` adds `-step` people every `-step-for` until p95 is above `-max-p95` (500ms), the push lag p95 above `-max-push-p95` (2s) or more than `-max-errors` (1 %) of requests fail; `soak` keeps every person connected for `-duration` |
| `-people` | 1000 | virtual people |
| `-team` | 20 | people per team channel; a state file keeps its teams, so a new size needs a new stack |
| `-rate` | 20 | messages a second with every person connected; a ramp step posts its share of it |
| `-large`, `-replies`, `-reactions` | 0.05, 0.15, 0.5 | share in the company-wide channel, share of thread replies, reactions per message |
| `-allow-remote` | none | the host of `-url` when it is not this machine |
| `-history` | 200000 | messages written before the run, once per state |
| `-drop-every` | 10s | close one realtime connection this often; 0 never |
| `-report` | 1m | how often a soak prints its report; a ramp reports each step |

## Read the report

Every report, and the one of the whole run at the end, has:

- per operation, the requests, their rate, p50, p95, p99 and the
  longest, and the failures by status (`3×429`; 0 is no answer, a
  realtime command's refusal shows Centrifuge's code, such as 111 for
  too many connections);
- `push lag`: from sending a post until another person's connection
  hears its `message.posted`;
- the realtime events heard by type, with `connection.lost` for every
  connection that ended, `recovered` and `not recovered` for each topic
  subscribed again after it, and `event dropped: person behind` if the tool
  itself could not keep up;
- from the stack: the api's goroutines and heap (Prometheus, scraped every
  30 seconds), the memory of the api, work, postgres and redis
  containers, Redis's used memory, and the database connections by login.

At the end it adds the stack's values over the run, the queries by total
time or those seen running long or waiting for a lock, and the tables
read most in sequential scans, with their rows and size and the rows
each scan read: a scan of a small table is the planner's choice, one that
reads a large table whole is a missing index.

Look for:

- failures of any status, and `connection.lost` far above the
  connections the tool closed;
- an operation whose p95 grows from report to report at the same load;
- goroutines, heap or container memory that keep growing in a soak
  instead of levelling off;
- lock waits, and a table read in sequential scans as its rows grow.
