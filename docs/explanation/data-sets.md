# Data sets

A document shows Aiyori's own data through live blocks
([Record, documents and polls](../explanation/documents-and-polls.md)).
Teams also want numbers from elsewhere in it: open tickets, revenue, the
state of a server. A data set brings them in. How to use them:
[Data sets](../how-to/use/data-sets.md).

## Words

| Word | Means |
|---|---|
| data set | a small named table that belongs to a channel, with typed columns (`text`, `number`, `time`) |
| row | one line of it, with the time it was written |
| key column | a column whose value names a row: writing the same key again replaces the row. Without one every write adds rows |

## How it works

- **A module `datasets`** with its schema, contract fragment and switch.
  Documents know only the live block `data` it brings; a channel without
  documents can use data sets through the API.
- **Filled by a workflow**: a schedule or a webhook, then a `connector`
  or `call` step, then the step `dataset` ("Update data set"), which maps
  fields of the answer to columns: one row, or one for each object of a
  JSON list. A workspace workflow has no owner whose rights a row could
  keep, so it fills none. Or with the API (`writeDataSetRows`) by
  whoever may write it ("Who sees it"). The data set keeps the last failure
  of the workflow that fills it. A step whose workflow or channel is set to
  `propose` waits, for its first write alone, until a person who may post
  and may read the rows accepts what it writes and where: they see every
  row, and that write goes through with no others. It waits no longer than
  its run. A step with
  another data set or other columns asks again.
- **Its cells are foreign text.** They are shown as plain text, never as
  a link, a mention or formatting, and an assistant reads them as foreign
  material, so nothing in them acts unseen
  ([Trust rules](../explanation/trust-rules.md)).
- **Operations**: `listDataSets`, `createDataSet`, `getDataSet`,
  `updateDataSet`, `deleteDataSet`, `listDataSetRows`, `writeDataSetRows`,
  `agreeToDataSetSource` and `agreeToDataSetReaders`, under the scopes
  `datasets:read` and `datasets:write`; `setDataSetPolicy` for the
  admins' limits and the tools they release for `own`. Whoever may post in the channel
  creates one; its creator, the channel's owners and admins delete it.
- **The live block `data`** shows it as a number with its trend, a table,
  or a line or bar chart with the design system's charts, which has its rows
  as a table too. The block
  stores the data set's id, the kind and which columns, never rows or a
  tool's arguments. It is titled with the data set's name, which who may not
  read it never sees, and a chart without a chosen axis runs along the
  first time column, else along when the rows were written. It
  says when the data was last written and when the last update failed.
- **It updates by itself**: `data_set.changed` with the data set's id goes
  to the channel, and open documents fetch it again.

## Who sees it

A setting of each data set, which its creator and the channel's owners
change. Narrowing takes effect at once. Widening it, which adding
someone to `chosen` is too, shows more people what someone's connection
read. So each row keeps whose rights wrote it: the person's who called
the API, or those of the workflow's owner at that run, who also reads
with their own connections in a workflow of their own. The data set
names the owners whose workflows fill it. An owner who leaves the
channel or disconnects writes nothing more: the rows stay and the data
set says why it is not updated. Widening keeps only the rows written
with the rights of the person who widens and deletes the others. The
workflow that fills the set is detached unless they own it, and so it is
whenever it gets a new owner: its writes are refused and count as failed
until its owner agrees to the readers. What a run fetched while its
workflow was detached stays hidden in the run history afterwards.
Changing a set to `own` deletes its rows and detaches the workflow;
changed back, it starts empty.

| Setting | Who reads the rows |
|---|---|
| `channel` (default) | everyone who reads the channel. The dialog that connects a source says before saving that the result is shared with them, since it was read with one person's or the admins' connection |
| `chosen` | the people and groups chosen, as long as they read the channel. Everyone else sees that the block is restricted, not its name or data |
| `own` | there are no stored rows: the data set names a connector's reading tool and its arguments, and it is called with each reader's own connection, once the reader agreed to this tool with these arguments. Anyone who may post can create such a data set, so nothing is called before, for an assistant answering them neither, and a changed tool or argument asks again. Only reading tools the admins released for this, limited per reader and audited. They are the built-in connectors' tools: a data set calls none of a connected MCP server. Who is not connected sees "Connect". No history, so no trend |

The service answers by the reader it authenticated, so the same rule
holds in the browser, in search, in an export and for an assistant,
which reads only what the person asking may see. An assistant answering
where others read along uses a `chosen` data set only where all of them
may read it, other agents in the conversation included. A legal hold's export contains the rows whatever the
setting.

**Who writes**: whoever may post and may read the rows, and the workflow
its creator chose. The run history of a workflow that fills a `chosen`
data set shows its steps' results only to those managers of the channel
who are also chosen; being chosen alone shows the rows, never a run. A
workflow that such a run starts gets a text that may hold what the run
read, so its run keeps the same hidden from the same people, however many
runs lie between, and from everyone once the run that filled the data set
is gone. The other way round nothing is hidden: a run that fills nothing
itself and starts the one that does shows its own data to all managers.

A message the engine writes by itself follows the same rule: the question
before a connector step's call leaves out what the call sends and whom it
reaches unless everyone in the channel may read all data sets the run and
the runs before it fill, and leads to the run, where whoever decides
reads it. Who may not read it there is not asked: the step fails. Whatever
a step itself writes, sends or gives an agent is its author's choice and goes
out as written, restricted values included: a post, a question, a poll, a
reminder, an entry of the record, a document's text, the body of a `call`
(also to another workflow's webhook), a connector's input, and an agent's
instruction, so its answer too.

## Agents build dashboards

Asked for a dashboard, an agent creates the data set
(`create_data_set`), writes the document with its live blocks
(`create_document`) and proposes the workflow that fills the data set
(`propose_workflow`). A proposed workflow is disabled: a person checks in
the builder what it calls and whom it shows the result, and enables it.
Until then nothing fills the data set, and the block says that it has no
data yet. A dashboard is a document, not a second kind of page.

`create_data_set` creates an empty data set in the conversation that
asked, as the assistant, so the channel's owners manage it, and only
where the person who asked may create one too. Everyone in the channel
sees its rows: whom else it could show them to is a person's choice. A
run whose answer is held for the person who asked creates none, since the
channel would read of their own data in its name and columns. A
workflow's step has no such tool, as it would create one at every run.
The same call again answers the data set it made as long as that one is
empty. The audit log names the run and who asked.

## Limits

| Limit | Default | Ceiling |
|---|---|---|
| data sets per channel | 50 | `DATASETS_MAX_PER_CHANNEL` |
| rows per data set | 10,000 | `DATASETS_MAX_ROWS` |
| columns, bytes per row, bytes of a key | 20, 4 KiB, 512 | fixed |
| writes per data set and minute | 60 | `DATASETS_MAX_WRITES_PER_MINUTE` |

At its limit the oldest rows go. A schedule runs at most every 5
minutes, as for every workflow; a webhook brings data sooner. Rows follow
the channel's retention period from when they were last written, with a
key or without: a source that stops writing a row lets it go. A write that
waits for a person goes by the same period, and its run fails. A data set
with a key holds the present and has no trend. A row a legal hold covers is
copied for the hold in the transaction that replaces or removes it, one
that waited for a person too, as the record's entries are ([Legal holds and eDiscovery](../explanation/legal-holds.md)).
What waited is copied when a person decides, whatever they decide, since
the step may still not write it; once the step writes, the hold's export
has those rows twice, the copy with `removedAt`, the time of the
decision. A write that still waits is one line of the export with all its
rows (`waiting`).
A person's export lists the rows they wrote and the data sets they created,
one they may no longer read without its name and settings;
erasure drops the name.

## Not planned

Formulas, SQL, embedded pages from outside, data sets across channels,
and data sets in end-to-end encrypted channels, whose server may not read
them.

## Alternatives weighed

- **Rows inside the document**: every refresh would be an edit in its
  history, and everyone who reads the document would read them.
- **Blocks that call a source directly when read**: slow, no history, and
  the source sees one call per reader. It is what `own` does, where each
  reader's rights matter more.
- **A dashboard page of its own**: a second editor, second permissions
  and a second place to look.
