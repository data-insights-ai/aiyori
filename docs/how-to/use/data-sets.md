# Data sets

A **data set** is a small table of a channel that is filled from
elsewhere: open tickets, revenue, the state of a server. A workflow or a
program writes it, and it updates on every screen by itself.

There are none in an end-to-end encrypted conversation.

## Create a data set

1. Open the channel's details and choose **Data sets**, then **New data
   set**.
2. Enter a **Name** and the **Columns**, each a text, a number or a time.
3. Choose a **Key column** if each row stands for something, such as a
   queue: writing the same key again replaces its row. Without one every
   write adds rows, which gives a number its trend.
4. Under **Who sees the rows**, choose who reads them.

| Setting | Who sees the rows |
|---|---|
| **Everyone in the channel** | everyone who reads the channel |
| **Chosen people and groups** | only they, while they read the channel. The others see that the data is restricted, not its name |
| **Each reader their own** | nobody shares any: a tool your admin released is called with each reader's own connection, once they agreed to it |

The template **Dashboard** creates a data set, the workflow that fills it
and a document that shows it in one step
([Set up an assistant from a template](assistants.md#set-up-an-assistant-from-a-template)).

## Fill it

- **With a workflow**: add the step **Update data set**, for example after
  **Call an outside system** or in a workflow that a webhook starts.
  Choose the data set and enter a value for each column. For many rows at
  once, name a JSON list under **List of rows** and its fields as
  `row.name` between double braces.
- **With a program**: `POST /api/v1/data-sets/{dataSetId}/rows` with an
  API key of the scope `datasets:write`.

What a workflow writes was read with one person's or the admins'
connection. The step says who will see it: check that before you save. The
data set names the people with whose rights workflows fill it.

A workflow that proposes instead of acting waits with its first write
until someone accepts it under **Waiting for you**, where **Show all**
lists every row. Later writes of the same columns go through unasked.

## Let an assistant build a dashboard

Ask an assistant in the channel: "build a dashboard of our open tickets,
updated every hour". It creates three things:

1. a **data set** in the channel, empty at first, which everyone in the
   channel sees;
2. a **document** that shows it, as a number, a chart or a table;
3. a **workflow** that fills the data set, as a proposal only you see.

The document says **No data yet.** until you open the proposal, check
what it calls and who will see the result, and choose **Enable
workflow** ([Let an assistant propose one](workflows.md#let-an-assistant-propose-one)).

The assistant creates a data set only where you may create one yourself.
The channel's owners change or delete it.

## Read it

Open it under **Data sets** in the channel's details. It says when it was
last written, and when and why an update failed since.

In a document, choose **Insert live data**, then **Data set**: it stands
there as a table, a number with its trend, a line or a bar chart, and
follows every update. It is titled with the data set's name, and with the
column where it shows only one. A chart runs along the first time column
unless you choose another column; without a time column it runs along when
the rows were written. Each reader sees what the data set lets them see.

**Agree and show** asks before anything is called with your own
connection. It names the tool and what it is asked; if either changes,
you are asked again.

## Change who sees it

The person who created it and the channel's owners choose **Edit**.

- Showing it to fewer people takes effect at once.
- Showing it to more people keeps only the rows written with your own
  rights and deletes the others. Workflows of other people stop filling it
  until their owners open it and choose **Agree**.
- Changing it to **Each reader their own** deletes all rows.
