# workflows

A channel's workflows (docs/adr/0037-workflows.md): one trigger and a
list of steps that act for their owner, within the owner's rights, in
the places the owner reaches. The module keeps the definitions and their
versions, checks them against the catalog of kinds, and runs them.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`: `Kinds`, `List`, `ListAll` (`overview.go`: the admins' overview, of the channels they read and none end-to-end encrypted, as chat keeps a private channel's from an admin who is not in it; its cursor sealed with `Ports.Cursors` to the admin; `ListChannels` the channels' workflows alone, `ListWorkspace` the workspace workflows alone, paged the same way, each with the channels it paused in and its pauses there the admin reads), `Get`, `Create`, `Update`, `Delete`, `Versions`; `validate.go`: `Validate`; `commands.go`: a command another slash command has, refused at save (`commandBuiltin`, `commandTaken`), and where a workspace workflow's command is a channel's own workflow's (`CommandTakenIn`); `access.go`: who reads and manages a workflow, and `Access`/`AccessIn`/`AccessRuns` for the runs; `pause.go`: `Pause` and `ResumeIn`, an admin's resume of a workspace workflow in one channel; `personal.go`: a person's data; `policy.go`: `Policy`, `SetPolicy` and `Effective`, the workspace's policy and its limits, and `CheckDefinition`, a definition alone against the catalog and that policy (a template's workflow part, docs/explanation/templates.md); `limits.go`: `ChannelLimits`, `SetChannelLimits` and `ForChannel`, a channel's own limits within them, and `RunUse`, the busiest workflows beside the limits), the runs' types (`runs.go`), ports in `ports.go` (`Store` with its `RunStore`, `Chat`, `Workspaces`, `Accounts`, `Audit`, `Integrations`, `DataSets`); `endpoints.go`: `EndpointsOf`, `IssueWebhookToken`, `RotateSigningSecret`, `SetBearerToken`, `Confirm`, types, errors and the realtime events `workflow.changed`, `workflow_run.changed` and, to every admin without ids, `workflow_overview.changed`, and chat's `commands.changed` with a change of a workflow with a command (`Event.Commands`) and with a label change while a workspace workflow has one (`LabelsChanged`) |
| `internal/definition/` | the catalog of trigger and step kinds with their fields and results (`kinds.go`), the check of a definition (`definition.go`, `fields.go`, a schedule's shortest interval in `interval.go`) and the catalog as JSON Schema (`schema.go`) |
| `internal/engine/` | a checked definition as a run reads it: paths of steps and which comes next (`program.go`), values between steps and conditions (`values.go`), a schedule's next time and a wait's end (`timing.go`); no state, no calls |
| `internal/workspace/` | `Part`, the root's port `Workspaces` on chat's labels: the workspace workflows a channel's labels bring, what one may name and who pays, storing it with its own account, and its event to every labeled channel |
| `internal/upkeep/` | a channel's upkeep as its built-in workflow (`BuiltInUpkeep`, `named.go`): `Service.Set` creates it or writes its next version, `Digest` reads what its last run wrote, `LiveBlocks` the block `recent`; its step is `keepUp` (`internal/runs/assistant.go`) on `module.Upkeep`, which the assistant module provides |
| `internal/callquestion/` | The message that asks a person for their yes to a connector's call: what it shows and which it is |
| `internal/filling/` | the rows a `dataset` step writes, from its cells and the run's values |
| `internal/history/` | `Service`: the runs as they are read (`List`/`ListIn`, `Get`) and kept (`Retain`); `internal/runs` embeds it; who gets a run's data (`hiding.go`) and what a call that asks sends (`calls.go`) |
| `internal/runs/` | `Service` on the root: starting runs (`runs.go`: `Start`/`StartIn`, `Cancel`, `Retry`; `commands.go`: `Commands`, the channel's command workflows as slash commands (`module.Provides.SlashCommands`), first the workspace workflows whose command works everywhere, not paused where it is typed, which run in the request until their `answer` post (`answerCommand`) answers, each an invocation of their account (port `Invocations`); `workspace.go`: who acts for a workflow, a workspace workflow's account in each labeled channel, and `PlaceChanged`), what wakes them (`job.go`: `Round` for waits, deadlines and lost jobs; `ask.go`: `Answered`; `poll.go`: `PollClosed`, `MessageDeleted`; `assistant.go`: `AnswerChanged`; `entry.go`: `Decided`; `webhook.go`: the webhook message's post and `PostCopied`, a copied incoming webhook's leading post in the request, on a held run), the job's steps (`advance.go`: `Advance`; `job.go`: a move of the run at each position) and the steps (`steps.go`, `assistant.go`, `ask.go`, `poll.go`, `entry.go`, `writes.go`: `document` and `dataset`, `nested.go`: `parallel` and `repeat`, `start.go`, `connector.go`), the workflow's account (`accounts.go`: `Retire`), with its ports `Definitions`, `Chat`, `Labels`, `Accounts`, `Audit`, `Reminders`, `Record`, `Entries`, `Documents` |
| `internal/triggers/` | `Service` on `internal/runs`, which it starts the runs with (`Begin`): `MessagePosted` (also counted for `quiet`), `MemberAdded` (`triggers.go`), the standing form `form` posts (`standingform.go`) and `FormAnswered` (`form.go`), `PollEnded` (`poll.go`), `WebhookReceived` (`webhook.go`), `EntryChanged` on memory's `channel-entries.changed` (`recordchanged.go`) and `Round` for schedules, overdue entries, quiet places (`quiet.go`) and forms to post or close (`schedule.go`). What it does to runs is tested with them (`internal/runs/`) |
| `internal/marks/` | what a draft reaches or tells a connector's tool or a workflow it starts, each with its field, and which of it no text of the person's carries |
| `internal/proposing/` | the assistants' tools `propose_workflow` and `workflow_kinds` (`module.AssistantTools`, `Drafts`) on the root's `Propose`, and `ForClient`, the same tool for an MCP client |
| `internal/orphans/` | `Service`: pauses the workflows whose owner may no longer act for them, on the owner's events and in a round (`PauseOrphaned`); it asks `internal/runs` who acts for a workflow. What it does to runs is tested with them (`internal/runs/orphans_test.go`) |
| `internal/jobs/` | the River queue `workflows` in the api, its jobs `workflows.advance` and `workflows.retire_account` |
| `internal/postgres/` | `Store` on the schema `workflows`; migrations, the login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/workflows.yaml` (tag `workflow`), what waits for a person in notify's `/proposals` (`asks.go`): the asks as kind `ask` (the root's `Asking`, on the table `asks` the ask step keeps) and the versions whose calls wait as kind `callConfirm` (the root's `Unconfirming`, on the table `unconfirmed` a run's move keeps and `Confirm` empties), and a person's own copy paused for review as kind `workflowReview` (the root's `Reviewing`, on the workflows themselves; each change of one tells the list, `Event.Review`) and the module's personal data (`Personal`: `workflows`, `workflowVersions`, `workflowRuns`, `StageActing`) |
| `workflowstest/` | an in-memory fake of `Store`, its `StoreContract` and `RunStoreContract`, and `Queue`, which records the jobs a postgres store enqueues |
| `internal/copies/` | the upgrade to 0.5.0 (docs/explanation/workflows.md, "Integrations, event rules and recurring tasks become workflows"): `Service.Copy` copies each incoming and outgoing webhook, registered slash command (a workspace workflow whose command works everywhere, managed by any current admin and confirmed by the upgrade, `ByUpgrade`), event rule and recurring task not copied yet into a workflow of its id; a recurring task copied paused for review tells its person (`PausedNotice`) (`definitions.go`: the table's definitions), owned and paused as its source (a paused rule held as `sourcePaused`), its source marked copied in the transaction that stores it, under the copy lock of its id, so the two never both fire; it runs again safely and goes on past a source it cannot copy. A source is what its copy is, by one rule (`reconcile.go`: `decide`), set at once on each change of the copy (`Retiring`, `Rotating`) and by each round for every copy and copied source; a deleted copy keeps its id until its source is deleted |
| `wire/` | the module's composition root: the round every 30 seconds in each api replica, the queue, the events heard; the copy at start and every 10 minutes; `wire/wiretest` builds it on `workflowstest` |

- A definition is JSON: `trigger` and `steps`, each with a `kind` and
  the fields `listWorkflowKinds` gives for it, each field with its type
  (`x-field-type`) and its place in a form (`x-order`), from which the
  web app's builder builds its forms. A text field names a
  value of the trigger or an earlier step between double braces; a
  field that names a place, a person or an agent (`agentId`) takes an id, or a whole-value reference to one the
  engine produced, never text.
  `validateWorkflow` also takes `{"example": "<label>"}` there, checked
  for its form only; storing refuses it.
- The kinds of this release: the triggers `schedule`, `message`,
  `member`, `command`, `recordChanged`, `webhook`, `quiet`, `form`,
  `poll`; the steps `agent`, `post`, `tell`, `ask`, `poll`, `wait`, `condition`,
  `parallel`, `repeat`, `start`, `record`, `document`, `remind`, `call`, `connector`,
  `dataset`, and the engine runs each; a step of a kind this
  release does not know (a newer version's) fails its run as
  `stepUnavailable`.
- A step `dataset` writes rows into a data set of the datasets module
  (`named.go`, `internal/runs/writes.go`): one from its `cells`, or
  one per object of the JSON list `rows` names, whose fields the cells
  read as `row.<field>`. Its writer must be allowed to fill it (problems
  `dataSet`, `dataSetCells`); a workspace workflow has no owner whose
  rights a row could keep, so it names none. Saving connects the workflow
  to what its newest version fills. The rows of a step carry its effect
  id, so a job that runs twice writes once; a first write that waits for
  a person wakes the step. A run that failed elsewhere is told to the
  data sets of its version, and a manager who may not read them sees the
  run without its data.
- A channel's owners and the workspace's admins manage its workflows
  and their runs; its members read them, a run's data only the managers.
  Whoever writes a version must read every place it names, and every
  assistant it names is an enabled assistant. A key limited to channels
  sees and starts only workflows whose every place is one of them.
- Every new definition is a new version; an update names the version it
  read (409 otherwise). A channel holds the policy's workflows at most,
  a built-in one (`Workflow.BuiltIn`) not counted. `Update` only switches
  a built-in one on and off; what ships it writes the rest
  (`Change.BuiltIn`).
- A draft (`drafts.go`, `Workflow.Proposal` set) is a workflow proposed
  to one person, kept in the table `drafts` and not among the workflows:
  `Store.Workflow` and the root's `Access` never return one, so nothing
  starts, confirms or calls it. `Get`, `Versions`, `Update`, `Delete`
  and the lists fall back to the caller's own drafts; `EnableDraft` turns
  one into a workflow of the same id. The round `workflows-drafts`
  deletes those older than `DraftDays`.
- A person's own workflow (scope `person`, `person.go`) is theirs alone:
  only they list (`ListOwn`, `listWorkflows?scope=person`), read and
  change it, admins neither, and a key limited to channels reaches none;
  only an account of kind person that is no guest creates one. Its row
  has its person in `person_id` and, as no channel has that id, in
  `channel_id` too (its runs alike), so the release before, which asks
  chat for a row's channel first, never sees it; no owner; names are unique per person and the
  count holds against the policy's `WorkflowsPerPerson`; in Go `OwnerID`
  is the person and `ChannelID` zero. The policy's `PersonWorkflows` off refuses creating,
  writing, enabling and starting one (`ErrPersonWorkflowsOff`), and no
  trigger or schedule starts one. It acts as its person, as they
  may act then (`runs/accounts.go`), with no account of its own: every
  message it posts carries `chat.Automation`, which readers see and which
  starts no message trigger. Every trigger and step names its place
  (`personPlace`), it has no slash command (`personCommand`), and a
  direct conversation is a place. Its runs have the zero channel and
  `person_id` (the API leaves their `channelId` out); their events go
  to `user:<id>`, the workspace default retention applies, a hold on
  the person or on a channel the run acted in (a place its version
  names, a channel its data holds) keeps their data, and its agent steps are paid by the personal side
  (`wakes.Wake.Personal`) within the person's hour. The erasure deletes
  it with its runs; the export holds its steps and runs.
- A workspace workflow (scope `workspace`, `internal/workspace/`) is the
  admins' alone (`workflow:admin-read`/`admin-write`): its place is a
  label of chat's (`label_id`; `channel_id` is the zero id and it has no
  owner, so the release before ignores it). It runs in every channel the
  label is on (chat's `labels.Places`, the engine's port: no caller is
  checked, so nothing hands its answer to a caller), each run in one of
  them as if the workflow were that channel's (`Workflow.InChannel`):
  that channel's limits, payer, autonomy, retention and topic, its
  runs, runs at once and failures counted per channel. Its steps name no
  place (problem `workspacePlace`): each acts in the run's channel, as
  the workflow's own account, made as the admin creates it, which joins
  a channel while the label is on it (chat's `AdmitMember` after
  `PlaceLabels`). A channel that loses the label starts no run; its
  open runs finish there, and the account leaves it once none is open
  (on chat's `channel_labels.changed` and on each run's end: `JoinedIn`,
  `OpenRunsIn`), forgetting the place; with the label back it joins
  again on the next run. A direct, encrypted or archived channel is
  never a place. A pause for a channel's reason (failures, the assistant's
  hourly limit, a billing refusal) holds in that channel alone
  (`channel_pauses`); the workflow's own runs per hour only skip runs. A
  disabled account (`accountLost`) or a step kind no longer allowed
  (`stepNotAllowed`) pauses it everywhere, and enabling it resumes every
  channel. An admin resumes it in one channel (`resumeWorkflow`,
  audited as `workflow.enabled` with the channel, refused while its
  account is disabled), and its failed runs in a row there count from
  then (`channel_resumes`). The overview gives each workspace workflow's
  pauses in the channels the admin reads, a channel's list the one
  there (`pauses`). `listWorkflows`
  for a channel lists the workspace workflows its labels bring, with
  their `labelId`; its people, its owners too, read them and their runs
  there (`AccessIn`; a run by its own channel, `AccessRuns`, so its
  open runs stay readable once the label comes off). Only admins see a
  run's data, act on its runs and change the workflow.
- The workspace's policy (`getWorkflowPolicy`, `setWorkflowPolicy`;
  admins alone read it and set it, from the version they read, 409
  otherwise; whoever writes a workflow gets what applies to them from
  `validateWorkflow`'s `allowed`: creators, step kinds and limits, never
  the ceilings or who set it) narrows:
  with `creators` `admins` only admins create a workflow, write a
  version or enable one, while a channel's owners still rename, disable
  and delete theirs; `stepKinds` lists the step kinds a definition may
  use, and a step of a kind no longer allowed fails its run and pauses
  the workflow as `stepNotAllowed`. Its limits are the workflows per
  channel, the runs of one workflow per hour and at once, the failed
  runs in a row before a pause, the depth of what runs cause, the steps
  per definition (nested ones included), the branches per `parallel`, the shortest interval of a
  `schedule` (its `everyMinutes`, and the gap between its times, over
  midnight when it fires on two days in a row) and the bytes of data per
  run (`DataSize`: names and values); each counts as at most the
  operator's ceiling (`WORKFLOWS_MAX_*`, `Effective`), the interval as
  at least its floor (`WORKFLOWS_MIN_INTERVAL_MINUTES`). Until an admin
  sets one the defaults hold (50, 120, 10, 5, 3, 100, 5, 5 minutes,
  1 MiB), which narrow nothing. A channel's owners (and admins) narrow
  each limit and the retention of run data for their channel
  (`getChannelWorkflowLimits`, which its members read, and
  `setChannelWorkflowLimits`, from the version read, 409 otherwise and
  in an archived channel, whose limits are read-only (chat's
  `ErrArchived`);
  audited as `workflow_limits.updated` with who and the key, and sent as
  `workflow.changed` without a workflow): a value left out follows the
  workspace's, one above it (a shortest interval below it) or a period
  longer than the policy's is a problem on its field. Everything that
  counts reads `ForChannel`: each limit the stricter of the workspace's
  and the channel's, so a workspace value lowered below a channel's holds
  there at once, and `validateWorkflow`'s `allowed` gives the channel's.
  More steps or a shorter interval is a
  problem on the field in `validateWorkflow`, which `createWorkflow` and
  `updateWorkflow` refuse. A run whose
  data would pass its limit fails as `dataLimit`: before its first step
  when the trigger's values do, else at the step whose results would,
  which fails with that code and whose results are not kept; a retry
  claims that step with its effect id (`StepRun.Acted`), so what it did
  is not done again.
- Who writes a new version or enables a workflow becomes its owner, and
  the version is checked against their rights: a workflow never acts
  with rights its writer lacks. Renaming, disabling and setting its
  autonomy keep the owner and need no access to its places.
- A workflow's autonomy (`act`, the default, or `propose`) is its
  managers' to set with `updateWorkflow`, audited as a change; with
  `propose`, what it writes is a proposal in every channel, as in a
  channel that proposes (docs/explanation/workflows.md, "Autonomy").
- Erasing the owner pauses the workflow and takes the person's id off it
  and the versions they wrote; who enables it again owns it.
- A workflow the engine paused keeps why (`PausedReason`: `failures` or
  a run's error code, `ownerLost` for an erased owner) until a person
  enables or disables it; enabling it again is resuming it.
- Every change sends `workflow.changed`, every run's change
  `workflow_run.changed`, with ids only to the channel's topic, in the
  change's transaction.

## Runs

- A run is a row on the version it started with and a row per step it
  reached. A trigger starts one run per workflow and event: the message,
  the member, the schedule's time, the request (`trigger_key`). Under the
  workflow's lock a run is skipped past its channel's runs in an hour,
  queued past its runs at once, and running otherwise; a schedule's
  firing returns its channel's limits with the run it starts.
- The workflow's lock (`LockWorkflowRuns`) is taken first by everything
  that changes its runs: a start, a move, an end, a retry, a schedule's
  firing, a new owner, a delete and an erasure (each workflow's in the
  order of their ids), before any row. Only a running or waiting
  run that ends starts the oldest queued one; a retry queues like a
  start.
- A run has one position per open branch: `Position` is its own, and
  each branch of a `parallel` step it started keeps its step's path in
  the run's data under `run.branch.<path>` (`runs.go`), as the run
  keeps its thread there; `WakeStep` and `RunAtStep` find a run by a
  step at any of its positions. The join (`internal/runs/nested.go`)
  cancels the branches still open, closes their buttons and polls and
  stops an assistant's answer, and drops their positions.
- The job `workflows.advance` does one step at each position, the
  innermost branches first (`job.go`), and is enqueued in the
  transaction that leaves the run running. It rebuilds the owner as
  they authenticate now, without the key that enabled the workflow, and
  checks they read the run's channel; then it claims the step, which
  fixes its effect id, acts, and moves the run only from the state it
  read (state, position, last change). A job that runs twice posts once:
  chat is idempotent on the id.
- A step the owner may no longer do (a place they left, a disabled
  account) fails the run and pauses the workflow; any other failure
  follows the step's `onFailure`. The policy's failed runs in a row pause it,
  counted from the runs that ended since it was last enabled.
  The owner hears of a pause (notify source `workflowPaused`, with the
  reason in the push text) and of a failed run (`workflowRunFailed`),
  each once per cause and day, in the transaction of the change. When
  the owner can no longer reach the workflow's channel (`ownerLost`) the
  notice is of no conversation, since notify tells a person of a
  conversation only while they may read it, and names neither the
  channel nor the workflow; the channel's other owners get one in the
  channel. An owner whose account is disabled or who leaves the channel
  pauses the workflow at once (`account.disabled`, `member.removed`), a
  round every 15 minutes catches what the events missed
  (`internal/orphans/`).
- A run's history links each step that posted (`post`, `ask`, `poll`,
  `record`, `agent`) to its message, whose id is the step's effect id
  (`StepRun.MessageID`), and tells its managers what its agent steps
  cost: the assistant module sums its runs by workflow run and the core
  hands that on (`Core.RunCosts`), so no edge ties the two modules; without
  the assistant module a run costs nothing.
- The engine counts runs started and ended, steps and pauses, and the
  round measures the runs not ended (`workflows.Measures`); the alerts on
  stuck runs, failing runs and many pauses read them (deploy/OPERATIONS.md,
  "Workflows").
- A new owner (another person writes a version or enables it) fails the
  open runs of every other version as `ownerChanged`, in the update's
  transaction; such a run is not retried, nor any run of a version that
  is no longer the workflow's. A key limited to channels reads a run
  only if the run's own version stays within them.
- The round (`Round`, every 30 seconds in each api replica) wakes the
  runs whose wait ended, fails as `timedOut` every run open after 30
  days, queued, running or waiting, enqueues again the job of a running
  run nothing moved for 15 minutes (River gave up on it), one until
  that job is done, and fires the schedules that are due, each under its
  workflow's lock. A schedule's missed times fire once; a time that
  passed while the workflow was disabled fires nothing.
- `post` posts as the workflow's own service account ("Workflow:
  <name>", made at its first post, keyless in identity: no key or grant
  ever authenticates it), as identity authenticates it at that moment,
  after chat said the owner may post there. The owner adds the account
  to a place the first time it posts there, as an incoming webhook's
  account is added, and the place is recorded (`account_places`). The
  account leaves a place its owner lost; deleting the workflow enqueues,
  in the delete's transaction, the job `workflows.retire_account`, which
  a minute later takes it out of every place and disables it. A step
  hands the job every account it made but could not confirm as the
  workflow's; the job, holding the workflow's row, leaves an account the
  workflow has alone. A step that finds the account disabled fails
  and pauses the workflow, and enabling the workflow is refused until an
  admin enables the account again: no new account gets around that. A
  person in a text becomes a mention; a text value has its mentions
  escaped.
- `tell` (`accounts.go`) opens the account's direct conversation with the
  person who started the run and posts there, once per run and step. The
  conversation is not recorded as a place: it stays when the workflow is
  deleted. The step gives no message to later ones or to the run's
  history, as the owner cannot read it. In a command that works
  everywhere it goes after the post that answers it.
- `document` creates a document or writes in one (`writes.go`,
  the documents module) as the workflow's account, where whom it acts for
  may post: in the one the trigger or an earlier step gave, else the
  place's channel document. `section` finds a heading by its words and
  replaces the blocks under it, reading again when someone changed them
  meanwhile. It hands over the run's material and autonomy as `record`
  does; the documents decide whether the text counts at once, and judge a
  person's own workflow as automation too. The edit's (or the new
  document's) id is the step's effect id, so a job that runs again writes
  once. A document is its owner's to create, as a poll is: where the
  documents' policy lets managers alone create them, a writer who is none
  gets `documentsNotAllowed` from `validateWorkflow`, and the documents
  check the owner again at the step (`documents.Run.Owner`).
- `remind` sets a reminder for the person the step names (an id in the
  definition, or one the trigger produced) through the reminders module,
  set by the workflow's account, which the person sees as its setter and
  whose own bound it counts toward (`reminders.MaxPerWorkflow`). The
  person must read the run's channel; anyone else fails the step. The
  step's effect id is the reminder's, so a job that runs again sets it
  once.
- `ask` posts its question as a `post` does, with a button per action
  that only the people it names answer, each of whom must read its
  place, and waits: for the first answer, or with mode `all` for
  everyone's, until its deadline (7 days unless it says). An answer
  (chat's `interaction.answered`) wakes the run by the message, which is
  the step's effect id (`WakeStep`); so does the round at the reminder's
  time and the deadline. Each time the step reads the answers as the
  workflow's account, which sent the message; once done it closes the
  buttons and gives who answered first, the label of their action and
  whether it timed out. Past `remindMinutes` those who have not answered
  are reminded of the message, once (`run.reminded.<step>`). An answer
  that comes while the step acts makes its move to wait fail, and the
  wake's own job acts again.
- `poll` asks the channel (docs/explanation/documents-and-polls.md, "In a workflow"): it posts its
  question with a poll of its options (chat's polls: 2 to 20, single or
  `multiple` choice, `votes` changeable or final, the ballot open) as a
  `post` does, closing at its deadline (`deadlineMinutes`, 7 days unless
  it says) and reminding at `remindMinutes`, and waits without a
  process: chat's `poll.closed` wakes the run by the message, the
  step's effect id (`WakeStep`), and so does the round at the deadline.
  Each time the step reads the poll as the workflow's account, its
  sender; while it is open it waits on, and at the deadline it closes a
  poll chat's poll round has not closed yet. Closed, it gives what chat
  counted at closing: `options` and `counts` as text, `voters`, and
  `winner`, the option with the most votes, or `tie` true when several
  share them; with no vote neither. The engine counts nothing itself.
  An option holds no comma (`optionComma`), as `options` and `counts`
  separate the options with commas. A poll someone deleted (chat's
  `message.deleted`, which wakes only a poll step's run, found by its
  message) ends the step with `deleted` true and nothing counted; the
  step posts nothing again, and `deleted` is false otherwise.
  The message's id is the step's effect id: woken, or run again, the step
  first reads the message it posted and posts only when there is none, so
  a job that runs twice posts one poll and a rule changed since (who
  creates polls, how many options) does not fail a poll already posted.
  A job after the deadline posts it without a closing time, which chat
  would refuse, and closes it itself. A poll is its owner's to create:
  where only admins create polls (the workspace's `pollCreation`), a
  writer who is no admin gets `pollsNotAllowed` on the step from
  `validateWorkflow`, and chat checks that rule for the owner when the
  account posts (`chat.PollsFor`, which moves only that rule to the
  owner); an owner who lost the right fails the step. A workspace
  workflow, which only admins write, may post one.
- `agent` with an agent that runs outside (`runs/outsideagent.go`) posts
  its instruction, mentioning the agent, under an id derived from the
  step's effect id, which is the call's own (so an older release, which
  looks for the answer under the effect id, never finds the question), with
  the values it names apart from it as material (chat's `stepask`), with
  the ask for the owner (`chat.NewMessage.Asks`): chat asks the
  invocations module in the post's transaction and posts nothing where the
  agent may not be asked (`agentNotMember`). The call (port `OutsideAgents`)
  is open while the step waits, a day unless `deadlineMinutes` says (7
  days at most). `message.posted` of a service account that answers it
  wakes the run (`AgentAnswered`); every 10 minutes the step looks whether
  the call ended without one or the agent left. Where the answer could be
  another question's chat posts nothing (`chat.ErrAgentBusy`) and the step
  asks at the top, or waits in a direct conversation. A failed, timed out or canceled step ends the
  call, so a late answer wakes nothing. `steps.<id>.message` is the
  answer; the history links to the question. Nobody pays for it
  (`paidSteps`), and validation takes only a service account that is an
  agent (port `Agents`).
- `agent` with a hosted one runs its assistant in its place through chat's wake
  (`WakeAssistant`, asked as `workflow`), once the owner may post there
  (`ownerPosts`, as every step that acts in a place) and the assistant
  answers there (an active account, a member, with the channel's
  assistants on; read as the assistant as identity rebuilds it,
  `PrincipalOf`), else the run fails as `placeLost`, `agentLost`,
  `agentNotMember` or `assistantsOff` and the workflow pauses. The run is for the owner,
  who requested it: it starts within the owner's own runs of the hour
  (`AI_RUNS_PER_PERSON_PER_HOUR`) and within the event-rule runs of the hour of the
  workflow's channel, which pays it wherever the step answers
  (`BilledChannelID`); it names its workflow run. A workspace
  workflow's step is no person's (`Wake.Unowned`, for its account):
  only that channel's hour counts it, and the assistant's run acts and
  reads as the account held to that channel (the assistant module's
  `runs.AskerOf`).
  Only the step's
  instruction instructs; the values it names go along as material, a
  message by its id (`Wake.Messages`), whose text the assistant's run
  reads as the owner when it starts. Nobody waits on it: it proposes
  entries, and writes beyond its answer only where a trust rule marked
  "also unattended" lets it, the owner's (while the organization allows
  such rules) or the organization's, with the owner's grant and no key;
  a call such a rule does not lift for each of its destinations is
  refused, and nothing acts later. What it reads of the owner's own
  accounts holds its answer for the owner. The answer's id is the
  step's effect id; the step waits until it
  closes (chat's `answer.updated`, which wakes the run only once the
  answer closed: `RunAtStep` finds the run, the owner reads the
  answer), at most an hour, and gives the message, whose text a later
  step reads through chat. An answer a spending limit or billing
  refused pauses the workflow as `agentLimit`, one past the hour's runs
  only fails its step so, and one the assistant may
  no longer give as `agentLost`, whatever the step's `onFailure`;
  another problem fails the step. Whenever the step or its run ends
  other than by the answer closing (the owner lost the place, the
  assistant may no longer answer there, a timeout, a cancel, a new
  owner), the answer is canceled for its run (chat's `CancelAnswer`,
  audited as `assistant.answer_stopped` by the owner): by the failing
  step itself, or by the round for a run another path ended
  (`AbandonedSteps`, which then ends the step with its run). An `ask`'s
  buttons and a `poll` close the same way when their run ends while
  they wait (`cancel.go`: `closeForm`, which the join uses too). A job
  whose run ended meanwhile closes what its steps opened and still wait
  on itself (`closeOrphans`), however it stops: a cancel that looked
  before the job posted found nothing to close.
- `record` posts its text as a `post` does and writes it to the
  channel's record (the memory module) as an entry linked to that
  message, by the workflow's account for its owner, with its workflow
  run: in effect where the channel acts and the workflow does not
  propose, else a proposal, which whoever may post there confirms or
  rejects; the step's result `inEffect` says which. It hands the record
  the run's material (`runMaterial`): the step's text as the owner wrote
  it, every message the run holds, the messages before each agent
  step's answer, which its assistant read, and the run's other values;
  an entry with a URL or mention only those carry where no person who
  may post there wrote it is a proposal in every channel (docs/explanation/documents-and-polls.md). An
  action item or a question may name its owner, as `remind` names a
  person; the definition chose it, not automation. The entry's id
  derives from the step's effect id, so a job that runs again proposes
  once. A step with `wait` waits, after it proposed, for a person's
  decision, as an `ask` waits: no process holds it. Memory's
  `channel-entry.decided` (on the server topic, when a person confirms
  the proposal or rejects it, or its message is deleted) wakes the run
  by the message, the step's effect id (`WakeStep`); so does the round
  at its deadline (`deadlineMinutes`, 7 days unless it says). Woken, the
  step posts and proposes nothing again: it reads the decision
  (`Record.Decided`) and gives `decision` `accepted` (and `inEffect`
  true) or `rejected`; before either it waits on. At its deadline
  `decision` stays absent and `timedOut` is true: the step stops
  waiting, and the proposal stays open in the record for people to
  decide. A job that runs again after a person rejected the proposal
  meanwhile (its move to wait failed) proposes under the same id and
  gets it back marked rejected: memory keeps the
  rejection, so it does not come back, and the step gives `rejected`.
  An entry in effect does not wait. Its effect is audited when it goes
  on.
- A step's effect is audited (`workflow_step.acted`) in the transaction
  of the move that keeps its outcome (`RunEvent.Acted`): a job that runs
  again after a move that failed acts once and is audited once.
- A `command` trigger with a `command` is a slash command of the
  channel (`runs.Commands`): the composer's menu lists the commands of
  the channel's enabled workflows the caller reads, its own and then
  the workspace workflows its labels bring (none in an archived
  channel, nor where one paused), each by the workflow's name, after
  the built-in, registered and other modules' commands. Typing one
  starts a run as `startWorkflowRun` does, by the caller, with the text
  after the name as `trigger.text`, and answers `public` with its run's
  id. An API key needs `workflow:read` to see the commands and
  `workflow:write` to run one, as those operations do, and acts in the
  workflows' area (`Doing`). Saving refuses a command that would never
  run (`commands.go`): a built-in's name (`commandBuiltin`), another
  source's (`commandTaken`, every name `module.SlashCommands.Names`
  gives, through `Ports.OtherCommands`), and, while the workflow is
  enabled, another enabled workflow's of the same channel, or for a
  workspace workflow another enabled workspace workflow's
  (`commandTaken`, `Store.Commanded`); enabling it checks again. A
  channel's own workflow comes before a workspace workflow its label
  brings, and a label can come on later, so that clash is shown, not
  refused: the overview's `CommandTakenIn` (`Workspaces.TakenIn`), of
  the channels the admin reads. The workflows' `Names`, which an
  integration's command may not take, are the enabled workspace
  workflows' commands alone: a channel's owner holds no name against the
  admins, and a refusal tells no admin of a private channel's workflow.
  A channel's workflow whose command an integration took later says so
  (`CommandShadowed`, in a channel's list and a read).
- A workspace workflow's `command` trigger may work `everywhere`, as a
  registered slash command did (the upgrade copies each into one): its
  command is in every channel's and direct conversation's menu but where
  the workflow paused, needs no label, and runs in the request of the
  caller, who must be able to post there. Its `call` steps send at once
  (`CallNow`) with the registered command's payload, and its post with
  `answer` answers the command: privately for a `private` command, an
  empty text or a direct conversation, else as its account in the
  caller's thread, the account joining at its first answer. Each run is
  an invocation of its account (ADR 0040), refused past the chain of
  agents' depth and closed once its call reached the service.
- A `webhook` trigger and a `call` step go through the integrations
  module (`endpoints.go`, `runs/outside.go`), which keeps the secrets, signs, guards the way
  out and retries (ADR 0037, Consequences). The webhook's URL carries a
  token stored as SHA-256 and shown once (`rotateWorkflowWebhookToken`);
  integrations keeps the body until the runs started
  (`webhook.received`), and its JSON fields are values of the run as text
  (`trigger.body.<field>`, `definition/open.go`), never a target. A
  `call` sends to the URL written in its step, never one a value names,
  signed with the workflow's secret (derived from `INTEGRATION_KEY`,
  its id and a generation `rotateWorkflowSigningSecret` counts up) and a
  bearer token sealed to that URL (`setWorkflowBearerToken`); its
  delivery id is the step's effect id and `call.settled` wakes the run,
  whose answer's fields are `steps.<id>.answer.<field>`. A host admins
  listed as internal is only for a workspace workflow or a channel's one
  an admin owns, never a person's own (`Privileged`, checked at save and at sending). A version written
  or enabled in a browser session is confirmed by it; one an API key
  wrote waits at its first call until its owner (for a workspace
  workflow the admin who last wrote or enabled the version,
  `workflows.enablers`, while still an admin) confirms it in a session
  (`confirmWorkflow`, `workflows.confirmations`; the version they
  saw, else 409, compared under the workflow's lock; a client that names
  none confirms only what its person was asked about, `Confirmation`), and asks them once per version (notify source
  `workflowConfirm`); saving a newer version hides the request and
  cancels the waiting runs. Each attempt of a call to an
  internal host asks again whether the workflow may reach it
  (`PrivilegedNow`, which integrations asks); a retry after the owner
  lost admin fails. A `post` with `message: webhook` posts the
  message the webhook's body describes in the incoming webhook payload,
  mentions escaped; the answers to its buttons and form go to its
  `actionUrl` as a call sends (`AnsweredAction`).
- A `connector` step hands the connectors module a call
  (`runs/connector.go`, `StartCall`) whose id is the step's effect id and
  waits; `connector_call.settled` wakes it. A call that asks
  gets the version's confirmation as its yes where the
  trust policy lets a standing one count (`module.Trust`) and the call is
  not guarded, else the answer of the version's confirmer to a message that
  shows the call. The message's id derives from the effect id, the
  question's digest and who is asked (`openQuestion`; a question asked again
  after its message closed unanswered gets a new one), so an answer counts for
  what its message showed alone; `asks.effect_id` ties it to the step
  (`Questions`, `WakeStep`). Whoever ends or drops the step
  ends the call (`EndCall`, `closeForm`), which empties it, and so does the
  workflow's deletion (`EndCalls`). A save checks the connector and a
  built-in one's tool (`checkTools`).
- A `message` trigger reads the message as the owner and fires only on
  an active person's message, a `member` trigger only for an active
  person, so a workflow's own posts, assistants and integrations start
  nothing. A direct or end-to-end encrypted conversation is never a
  place.
- A `recordChanged` trigger hears memory's `channel-entries.changed` by
  its change and reads the entry as what acts for the workflow, so it
  hears only where that reads; an entry reopened, unconfirmed or gone
  before it was heard starts nothing. Its overdue change fires from the
  round (`TriggeredEverywhere`, memory's `FollowUpsDue` paged by id, at
  most 7 days back and never before the workflow was last enabled,
  `Armed.Since`). The trigger key is the entry and change, with its
  closing, its version or its due time, so each starts one run. The run
  keeps the entry's ids, never its text: a step reads `{{trigger.text}}`
  through `Entries.Entry` as its actor when it acts, and an agent step
  hands its assistant no entry text. An entry a workflow run wrote, or an
  assistant answering for one (its answer's `WorkflowRun`), starts the
  next one level deeper (docs/explanation/workflows.md, "Loops"). Its change
  `documentUpdated` hears documents' `document.saved` (`DocumentSaved`)
  instead: one run per version kept (the trigger key), one deeper than the
  highest run depth the event names, and none of the workflow that alone
  wrote the version; `{{trigger.text}}` is the title, read through
  `Documents.Document`.
- A person's export lists every run that names them (`Run.NamesPerson`:
  they started it or answered its form, wrote the message, joined, own
  the entry, answered or pressed in it, or another run handed on what
  they wrote), each text and answer only to who typed it (`Run.Typed`);
  erasing them takes every value that is them, and what they wrote that
  started a run, off those runs (`Run.Unnamed`). The engine records whom
  a step's result names (`run.names.<id>`), and a `start` step everybody
  whose words its text may hold (`run.handed.<id>`, passed on by every
  further `start`) and who alone typed it (`run.typist`); a run's
  managers are not shown these names (`Run.ShownData`).
- The compliance sweep empties the data of runs that ended before the
  shortest of their channel's retention (the workspace's, or the
  channel's own), the policy's `retentionDays` and the channel owners'
  period for workflows (`ChannelRetentions`), a batch
  at a time (`runs.Retain`, index `runs_expiring`); the run, its state,
  times and steps stay. A legal hold keeps a run (docs/explanation/legal-holds.md, the SQL
  function `workflows.run_held`): one on its channel, on a custodian who
  started it, owns it or whom its data names, and for a person's own
  workflow's run one on a channel it acted in. Every removal of runs
  (the expiry, `Delete`, `ErasePerson`) takes chat.holds shared, reads
  the holds in its transaction and removes only the rest; without
  chat's reading of the holds nothing goes (`ErrNoHolds`). A workflow
  deleted while a hold keeps some of its runs stays as a row no reader
  sees and that never triggers (`deleted_at`), its name free, its open
  runs ended as canceled; its account's retirement first closes what
  their steps left open, this workflow's alone (`cancelAbandoned`, which
  takes the workflow from `Abandoned`), and disables it even when a
  close fails, which the job then retries. The sweep's `PurgeDeleted` pages through
  them by id and deletes each once no hold keeps its runs.
  A failed run whose data went is not retried (`ErrDataExpired`), also
  when the sweep empties it during the retry.

`Accounts` is answered by identity, `Chat` by the chat service and
its messages and channels parts, `Integrations` and `runs.Calls` by the
integrations module; the module reads no other schema. The source of a
workflow the upgrade copied is what its copy is, by one rule
(`copies.decide`): active while the copy runs as copied, paused (a task:
deleted) while it is disabled, held or changed, deleted once the copy
is. Each change of a copy, by a person, the engine, an erasure or a
rotation, sets its source at once under the copy lock of its id
(`copies.Retiring`, `copies.Rotating`, `InCopy`), through the
integrations service's and the assistant's `SetCopySource`; a deleted
copy keeps its id (`copy_tombstones`) until its source is deleted. Each
round visits every copy and every copied source and repairs what a
crash or a failure left, so the release before, after a rollback,
fires nothing the workflow no longer would (docs/explanation/workflows.md, "Rollback widens
nothing").
