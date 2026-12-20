# Workflows

Workflows post, ask, run polls, write to a channel's record and set
reminders on their own. A channel's owners write their channel's
workflows ([Workflows](../use/workflows.md)); you set the policy and its
limits, and write workspace workflows that run in every channel with a
label. The reasons behind the rules: [ADR 0037](../../adr/0037-workflows.md).

**Administration → Workflows** has three parts:

- **Workspace workflows**: the admins' workflows that run by label,
  each with the channels it paused in.
- **Channels' workflows**: every workflow of the channels you read, with
  its channel and whom it **Acts for**. End-to-end encrypted channels
  have none. You open, change, turn off and delete them as a channel's
  owner does.
- **Workflow policy**: what applies to every workflow.

A person's own workflows (**Settings → Workflows**) are theirs alone: the
overview does not list them, and you cannot read or change them. They
act as their person, and their agent steps are paid by that person's
personal side. The policy's step kinds and limits hold for them, but
**Who creates workflows** does not: two settings of their own decide.
**People's own workflows** (on by default) lets every person keep them;
turned off, nobody creates, changes the steps of, turns on or starts
one, and none runs on its trigger or schedule, while the ones there stay
for their persons to read and delete. **Workflows per person** (50 by
default) is how many each person keeps.

Over the API: `listWorkflows` without a channel gives the same overview;
`getWorkflowPolicy` and `setWorkflowPolicy` read and set the policy.

## Set the policy

**Administration → Workflows**, **Workflow policy**:

- **Who creates workflows**: **Channel owners and admins** (the default)
  or **Admins only**. With admins only, a channel's owners can still
  rename, turn off and delete their workflows, but not create one, change
  its steps or turn it on.
- **Allowed steps**: the kinds of step a workflow may use. With **All**,
  kinds a later release adds are allowed too. A step of a kind you no
  longer allow fails its run and pauses the workflow (**The workspace no
  longer allows a step's kind.**).
- The limits:

| Limit | Default |
|---|---|
| **Workflows per channel** | 50 |
| **Runs of one workflow per hour** (later runs are skipped) | 120 |
| **Runs of one workflow at once** (later runs queue) | 10 |
| **Failed runs in a row before a pause** | 5 |
| **Depth of what runs cause** | 3 |
| **Steps per workflow**, nested ones included | 100 |
| **Shortest schedule interval (minutes)** | 5 |
| **Data per run (bytes)** | 1 MiB |
| **Keep run data (days)** | 0: as long as each channel's retention |
| **Branches per parallel step** (kept for the parallel step of 0.6.0) | 5 |
| **People's own workflows** (Settings → Workflows) | on |
| **Workflows per person** (1 to 1000) | 50 |

By default channel owners create workflows and every step kind is
allowed. Your operator sets a ceiling for each limit
and a floor for the interval (`WORKFLOWS_MAX_*`,
`WORKFLOWS_MIN_INTERVAL_MINUTES`, [Configuration](../../reference/configuration.md));
the form says the range it accepts. If another admin changed the policy
while you edited it, reload it and make your change again. Each change
is in the audit log as **Workflow policy changed**.

A channel's owners narrow each limit and the retention of run data for
their channel (**Workflow limits** in the channel's **Workflows**), never
past your value. Each limit holds as the stricter of the two: a value
you lower below a channel's holds there at once. The run data of a
channel's runs is emptied after the shortest of the channel's retention,
your period and the channel's own; a legal hold keeps it.

## Labels

Labels such as "customer" or "project" mark kinds of channels.
**Administration → Channel labels** lists them; **New label** creates
one (up to 40 characters, unique in the workspace). A channel's owners
put labels on their channel under **Details → Settings → Labels**.
Deleting a label takes it off every channel, and workflows that name it
start no new runs there.

## Write a workspace workflow

A workspace workflow does the same in every channel with a label, such
as a weekly report in each customer channel.

1. **Administration → Workflows**, under **Workspace workflows** choose
   **New workflow**.
2. Choose the label under **Place: channels with the label**. It stays
   once the workflow is created.
3. Write the trigger and steps as for a channel's workflow. A step names
   no channel: it acts in **The run's channel**.
4. Choose **Create workflow**.

How it runs:

- **Each channel by itself.** The trigger fires in each labeled channel
  by itself, and each run belongs to one of them. A schedule starts one
  run per channel. The run uses that channel's limits, autonomy and
  retention, and the channel side pays for its assistant steps.
- **Its own account.** The workflow has no owner; it acts as its own
  account, made when you create it. The account joins each channel the
  label is on. When the label comes off a channel, the workflow starts no
  new run there, its open runs finish, and the account then leaves. If
  the label comes back, the account joins again at the next run.
- **Never in some channels.** Direct conversations, end-to-end encrypted
  channels and archived channels are never places, whatever their
  labels.
- **Seen, not managed, in the channel.** The channel's **Workflows**
  lists it with **via label \<name\>**. Everyone there, its owners too,
  sees it and its runs. Only admins see a run's data, act on its runs and
  change the workflow.
- **Its command gives way to the channel's own.** Two workspace
  workflows that are on never share a command; saving refuses it, as it
  refuses a built-in command's, an integration's and an assistant's.
  Registering an integration's command refuses a workspace workflow's
  command too, but not a channel's workflow's: that workflow then no
  longer starts from its command, and its channel's owners see why.
  A channel's own workflow may have the same command, also once the
  label comes on later, and in that channel typing the command starts
  the channel's own workflow. The overview then says **/\<command\>
  starts the channel's own workflow in N channels**, counting the
  channels you read.

A pause for one channel's reason (failed runs in a row, the assistant's
hourly limit, a billing refusal) holds in that channel alone; the
overview shows **Paused in N channels**. A workflow's own runs per hour
never pause it: later runs are skipped. To resume it in one channel,
fix the cause there, open the workflow and choose **Resume** beside the
channel under **Paused in these channels**, or **Resume in this
channel** in that channel's **Workflows**. It then runs there again, and
its failed runs in a row there count from then; its other channels stay
as they are. The list shows the channels you read; the count includes
the others. Over the API: `resumeWorkflow` with the channel. Turning
the workflow off and on again resumes it in every channel. Two causes
pause it everywhere: its account was disabled (**Its account is
gone.**; enable the account again, then turn the workflow on), and the
workspace no longer allows one of its step kinds.

## Autonomy

Whether entries and edits by assistants and workflows count at once or
wait for a person is a setting of each channel. **Administration →
Workspace → Autonomy** sets the **Default for channels** (act or
propose), and **Hold every channel to propose** makes every channel
propose, whatever its owners chose. A workflow set to **Propose**
proposes in every channel. Details:
[Autonomy](../use/workflows.md#autonomy).

## Audit

The audit log lists, by ids and without text: workflows created,
changed, enabled (also resumed in one channel, with that channel),
paused and deleted; runs started, canceled and
retried; each step's effect; changes of the policy and of a channel's
limits. Alerts for stuck, failing and pausing workflows are in the
[operations guide](../../../deploy/OPERATIONS.md#workflows).
