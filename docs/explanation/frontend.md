# Web app

The rules every part of the web app in `web/` follows. The `aiyori-web`
image serves it (ADR 0002), with the handbook of the same version at
`/docs/`. How one component behaves is in its doc comment and tests.

## Stack

React 19 and strict TypeScript, built by Vite. TanStack Router (typed
routes), TanStack Query over openapi-fetch, Centrifuge for realtime,
i18next, react-markdown, TanStack Virtual. MSW with openapi-msw for
mocks; Vitest with Testing Library and Playwright with axe for tests.
pnpm is pinned in `package.json` and runs through the corepack that
`tools/corepack` pins (`make corepack`).

## Design system

Every control, page frame and token comes from `@data-insights-ai/ui`
(GitHub Packages; `make web-install` passes `NODE_AUTH_TOKEN`, locally
`NODE_AUTH_TOKEN=$(gh auth token) make …`).

- Use the package's component when it has one. A missing or broken one
  is an issue at https://github.com/data-insights-ai/storybook/issues,
  named in a comment at the workaround.
- A rule for one feature lives in that feature's stylesheet, imported by
  every component that uses its classes; a feature's stylesheet loads with
  its chunk. `src/app/styles.css` loads first and holds the rest:
  - what more than one feature or `src/app` and `src/ui` use: tokens,
    the page frame, the phone shell and its top bar, list rows, avatar,
    presence, mentions, members, Markdown, link cards, the offline,
    realtime and boot notices;
  - the conversation's layout (`.chat`, `.composer`, `.msg`), which
    the media queries of the frame and of touch screens override, and
    which other features' parts (answers, encrypted messages, draft help)
    render inside.

  A rule moves out only where every rule that shares a class with it
  keeps its order: a stylesheet loaded later wins a tie of specificity,
  and the order of feature chunks is not fixed. Where two features style
  one element, specificity decides, not the load order.
- Colours, spaces and fonts are the package's tokens (`di-lint-tokens`).
  Icons are `lucide-react`.

## Layout

| Path | Holds |
|---|---|
| `src/main.tsx` | start: mocks in mock mode, language, render |
| `src/app/` | the module list (`features.ts`), the frame's routes (`baseRoutes.tsx`), router, query client, the device (`platform.ts`); `shell/` the frame of every page, one at a desk and on a phone, so a turned phone keeps the page; `phone/` what a phone's has (tab bar, start screen); `release/`, `failures/` |
| `src/api/` | the typed client; `schema.gen.ts` is generated from `api/openapi.yaml` |
| `src/ui/` | the page patterns (`lists/`, `page/`, `navigation/`, `when/`) and what any part needs (`PartBoundary`, `ErrorText`, `loadable`, `motion`) |
| `src/features/<feature>/` | one feature: manifest, entry, sub-features, mocks, tests |
| `src/features/slots/` | the slots a manifest fills (`index.ts`, `parts.ts`, `composer.ts`) |
| `src/realtime/` | the realtime connection and the map from events to query keys |
| `src/i18n/` | language selection and `locales/{en,de,es}.json` |
| `src/worker/`, `vite/appShell.ts` | the service worker and the installable app |
| `src/mocks/` | what the features' mocks share, `handlers.ts` |
| `src/test/` | test setup, helpers, the folder check |
| `e2e/` | Playwright specs on the mocks |

## Features

The web app is built from feature folders, as the server from modules
(ADR 0018). A feature takes the name of its Go module or core;
`src/app/features.test.ts` compares both lists.

### Folders

- A folder is one domain, named after it, never after a kind of code;
  at most 12 source files besides tests, a `mocks/` folder 25
  (`src/test/folders.test.ts`).
- A feature's root holds its manifest, its entry `index.ts` and what its
  sub-features build on. Each further domain is a sub-feature folder
  that builds on its parent's files; everyone else, the parent included,
  reaches it through its `index.ts`.
- A file goes into the folder of its domain, not next to the code it
  touches. A change that would pass the limit or bring a second domain
  into a folder splits it first, in its own commit.

### Manifests and slots

Each feature exports one `manifest.ts`; `src/app/features.ts` lists
them, and their order is each slot's order. A new feature is its folder
and one line there. The slots and what each adds are the documented
fields of `FeatureManifest` in `src/features/slots/index.ts`.

A core feature names no module feature. A module plugs into a core
through slots; a slot that serves data (`groups`, `customEmoji`) is a
port that holds only what the core uses, and without the module the
core has none. Routes are constants in the manifest, hung on a parent
from `baseRoutes.tsx`.

### First load

Every page and plug-in part loads in its own chunk. A language's texts
come in two parts (`vite/textParts.ts`): what the page shows before
sign-in loads before the first render, the rest once the signed-in frame
shows (`RequireSignedIn`); a text a page before sign-in shows goes into
`startKeys`. The message editor and the Markdown renderer load through
`loadable` (`src/ui/loadable.tsx`). `make web-build` fails when the
first load passes its gzip budget (`web/scripts/first-load-budget.mjs`);
a change that rightly grows the shell sets the budget there from the
measured size with a small margin. The production build has no source
maps.

## Folder boundaries

dependency-cruiser (`web/.dependency-cruiser.json`) checks the imports
and names the rule that fails. In short: a feature or sub-feature is
reached only through its `index.ts`; only `src/app/features.ts` reads a
manifest; a core imports no module; the composer names nothing that
plugs into it; `src/api/`, `src/worker/` and `src/ui/` know no feature;
features use only `platform.ts`, `pageTitle.tsx`, `queryClient.ts` and
`signInCallback.tsx` of `src/app/`; app code never imports mocks; no
cycles. Tests, `testing.tsx` and mocks may reach further.

Widening an entry is a design decision; never widen one to make the
check pass.

## Server data

- Every request goes through `src/api/client.ts`, typed by the generated
  schema. No request or response type is written by hand.
- A query stays fresh (`staleTime: Infinity`) until a realtime event
  makes its key stale. Nothing refetches on a timer, and nothing polls
  (ESLint refuses `refetchInterval`). The realtime client tries to
  connect again at once when the person returns to the tab or the
  browser comes back online, and waits at most 5 s between attempts
  otherwise. A connection it still counts as up is asked then (and in
  Chromium when the browser sees another network) whether it still
  carries anything; one the network dropped without an offline event
  does not answer within 5 s and is made anew, instead of waiting up
  to 35 s for the server's next ping. A visible page that sees its clock
  jump (a laptop that slept) connects anew at once; after a sleep longer
  than the server's history, its topics refetch. Lost for 10 s, realtime
  counts as down
  (`src/realtime/status.ts`): the page says so and refetches when the
  person returns to the tab or the browser comes back online. Once it is
  back, each topic recovers what it missed from the server's history; a
  topic that cannot, or that is first subscribed after the outage,
  refetches its keys (`resync`).
- A call that did not reach the server fails as `Unreachable`
  (`src/api/`): the network did not carry it, or something in front
  answered in the server's place, with a failure of any status without a
  JSON body, such as the proxy's 502 while the server restarts. Only a
  413 stays a refusal, as the proxy bounds the size of a request's body
  itself. The person is signed out, and what the browser keeps of a
  conversation or document erased, only on a problem of the server's
  own type (`serversProblem`), never on another's JSON. A read runs up
  to three times more, and again when realtime connects or the browser
  comes back online; `ErrorText` says the server could not be reached,
  not that something went wrong. A change is never sent again by itself:
  the person does it again. Only what the person does not see failing
  tries again until it is through (`keepTrying`): saving a draft, and
  following what moved in the conversation list.
- What a change must clean up after itself goes into the mutation's own
  callbacks, or after `mutateAsync`, never into the callbacks given to
  `mutate()`: those are skipped once the component is gone (ESLint
  refuses clean-up there).
- What outlives its component (a draft being saved, a message or a file
  on its way) belongs to the account that began it: it takes
  `accountSignal()` as it starts, hands it to its requests and checks it
  after every wait, so it ends as the person signs out or another one is
  signed in, also in another tab (`src/features/identity/accountTime.ts`,
  `otherTabs.ts`).
- A change that fails is said where it was made (`ErrorText`,
  `failureText`, or `saysError` beside words of its own). One that
  nothing on the page says is said by a toast (`src/ui/failedChanges.ts`,
  wired in `src/app/queryClient.ts`); a change the app makes by itself
  carries `meta: quietChange` and fails silently.
- Query keys start with the feature's name (`['chat', 'messages', id]`).
- Reads by id are batched (`src/api/batch.ts`).
- Lists page on the server and load the next page as their end comes
  into view (`AutoLoad`, `src/ui/lists/LoadMore.tsx`, or
  `InfiniteTable`); no "Show more" button.
- A search field sends once typing pauses (`useSettled`).
- A change that can conflict sends the version it was made on; a 409 is
  said to the person.
- An enum value this build does not know (ADR 0033) shows as itself:
  `unknownValue` in `src/i18n`, `entryOf` for maps.
- A refusal is told apart by its problem `type`
  (`docs/reference/problems.md`, `src/api/problem.ts`), never by its
  text.
- Times go to the API as instants and show in the profile's time zone;
  wall-clock arithmetic goes through `src/ui/when/`, never `Date`
  methods.

## Page patterns

Settings and administration are each a `SectionedPage`: one h1, sections
in named groups, each section its own route. A phone screen's head and a
channel's details are a `TopBar`: back arrow, name, at most one action.

| Pattern | Component | Rule |
|---|---|---|
| Collection | `Collection`, `RecordRow` | one card: title and one "New …" action, lede, filters, rows or empty state; a row's name opens its record; actions and edits live in the record, never in the row |
| A row's trailing action | short, equal label | same width in every row; the accessible name keeps the record's name ("Connect Drive") |
| Record | `SideDialog` | facts as settings groups; a destructive action asks first (`ConfirmDialog`) |
| Creating | `FormDialog`, `CreateFlow` | a secret shown once replaces the form in the same dialog |
| Saved settings | `SettingsSection` | stored values as facts; Edit opens the fields in place |
| Immediate choice | a switch or choice | takes effect on change, no Save |
| Whose records | `ScopeTabs` | the same scopes in the same order in every AI section |

A new section uses these patterns. One that does not fit is changed in
`src/ui/` for every section, not copied.

## Visual check

A screen is done when its screenshots at 1440 and 390 px, light and
dark, pass this list, looked at in crops at full size. `review-change`
applies it to every screen a change touches.

- **Gaps.** Inline neighbours stand apart by a `--di-gap-*`; nothing
  touches. Rows have padding; blocks are separated.
- **Alignment.** One baseline per line; trailing actions centred on the
  row; columns line up across rows.
- **Touch.** On a touch screen every control's hit area is at least 44
  by 44 px. A design-system control keeps its look and its hit area
  (`.di-hit`) reaches 44 px; rows, options and fields are 44 px
  themselves. A control of our own uses `--di-target`. Check it with a
  coarse-pointer measurement of the hit area, not by eye.
- **Overlap.** Nothing overlaps or is cut off, hover, focus and selection
  included.
- **Hierarchy.** One title; no navigation or action twice; no card or
  tinted band without a reason.
- **Type.** Body font for text; the mono track (`MetaLine`) only for
  facts such as sizes, dates and counts.

## Realtime

`src/realtime/` keeps one Centrifuge connection per page. A realtime
message carries identifiers only; the client makes query keys stale and
refetches through the API, which checks what the reader may see. Topics
and the conversation-list sync: ADR 0032. A page follows a
conversation's `channel:<id>` topic only while it shows it (`useTopic`).
Presence is the exception to refetching: the states come with the event
and go into the cache as they are (`chat/presence/`).

Each feature maps the events it shows to query keys in its `realtime.ts`
or manifest; `events.ts` joins them. `everyEvent.test.ts` holds the
exact keys of each event and fails for an event from
`serverEvents.gen.ts` without a row. A new event follows
`add-realtime-event` and gets its row below.

| State | Events |
|---|---|
| a conversation's messages, files, link previews, a file's malware scan; search results | `message.posted`, `message.edited`, `message.deleted`, `message.previewed`, `attachment.scanned`, `messages.expired`, `messages.imported` |
| a thread and the followed threads | a message event with `threadRootId`, `thread.advanced`, `thread.read`, `thread.followed`, `thread.unfollowed` |
| reactions, acknowledgements, buttons and forms, polls and their results | `reaction.*`, `message.acknowledged`, `message.unacknowledged`, `interaction.*`, `poll.closed` |
| an assistant's streaming answer | `answer.updated` |
| pins, saved messages | `message.pinned`, `message.unpinned`, `message.saved`, `message.unsaved` |
| the conversation list, unread and mentions, the channel browser | `channel.advanced`, `channels.changed`, `channel.updated`, `channel.read`, `mention.added`, `message.posted`, `message.deleted` |
| a channel's members and member counts | `member.added`, `member.removed` |
| a channel's linked groups | `group_links.changed` |
| the channel labels, a channel's labels | `labels.changed`, `channel_labels.changed` |
| presence, status, do not disturb | `presence.states` |
| the sidebar's sections | `sidebar.changed` |
| the bell, the inbox, notification settings, Waiting for you | `proposals.changed`, `notification.created`, `notification.changed`, `notifications.read`, `message.alerted`, `notification-settings.changed`, `thread.read` |
| names, avatars, the directory, people, assistants | `profile.updated`, `account.created` |
| who one is; preferences; devices and passkeys | `role.changed`, `preferences.changed`, `passkey.removed`, `session.ended` |
| the workspace's name, logo and settings | `workspace.updated` |
| the workspace's statistics | `statistics.changed`, `account.created` |
| the audit log | `audit.recorded` |
| API keys; connected tools and their requests to read for the person | `api_keys.changed`, `owner_access.changed` |
| the pending invitations and their mail | `invites.changed` |
| sign-on providers and provisioning | `sign_on.changed` |
| the internal hosts | `hosts.changed` |
| the kill switches | `switches.changed` |
| what a conversation allows agents that are no member (its Agents tab and banner), the workspace's switch | `agent_access.changed`, `agent_settings.changed` |
| an agent's runtime in its badge, the mention list and the lists of accounts | `agent_runtime.changed` |
| groups | `group.updated`, `group.member_added`, `group.member_removed` |
| reminders, scheduled messages, drafts | `reminders.changed`, `reminder.due`, `scheduled-messages.changed`, `drafts.changed` |
| encryption groups, keys, devices and welcomes | `encryption.committed`, `encryption.devices_changed`, `encryption.keys_changed`, `encryption.welcomed`, `member.added`, `member.removed` |
| custom emoji, GIFs, dictation, malware scanning and, for an admin, how many stored files it still has to check, slash commands | `emoji.changed`, `gifs.changed`, `dictation.changed`, `scanning.changed`, `commands.changed` |
| service accounts' webhooks, deliveries, meeting tools, feeds and imports | `account_webhook.changed`, `delivery.updated`, `meeting_apps.changed`, `meeting_feeds.changed`, `meeting_import.updated` |
| a channel's record, an assistant's notes and tasks | `channel-entries.changed`, `agent-notes.changed`, `agent-tasks.changed` |
| a conversation's documents, the open one's text, comments, versions and what automation wrote or suggests (by the event's `change`) | `document.changed` |
| where the others are in an open document, shown without a refetch | `document.caret` |
| a data set that changed, was written or whose update failed (its id alone, since the topic reaches people who may not read it) | `data_set.changed` |
| a channel's workflows and their limits | `workflow.changed` |
| a workflow's runs | `workflow_run.changed` |
| the admins' overview of workflows (to every admin, without ids) | `workflow_overview.changed` |
| the templates and their policy (to everyone; one written for oneself to its author alone) | `agent-template.changed` |
| the applied assistant templates (to their owner, or the admins for the organization's, and to who applied them) | `applied-agent-template.changed` |
| command answers, skills, AI providers, ratings, results, evaluations | `command.answer.updated`, `skill.updated`, `ai_key.updated`, `answer.rated`, `agent_results.updated`, `evaluation.updated`, `evaluation_set.updated` |
| the connectors' catalog, connectors and connections | `connector_server.updated`, `connector.updated`, `connector_connection.updated` |
| assistants, instructions, AI rules, always-allow caps, billing, usage | `agents.changed`, `agent_instructions.changed`, `hook.changed`, `agent_trust_policy.changed`, `billing.changed`, `ai_usage.changed` |
| retention, legal holds, sharing, imports | `retention.updated`, `channel.retention_updated`, `hold.updated`, `share.changed`, `import.updated` |
| nothing | `channel.private`, `account.disabled`, `guest.admitted`, `typing.started`, `webhooks.changed` and `event_rule.updated` (no page lists webhooks or event rules since 0.5.0; their workflows refetch on `workflow.changed`) |

`contract.ts` defines the event source; `centrifuge.ts` implements it
for the browser, `src/mocks/realtime.ts` for mocks and tests.

## Messages

### Mentions

A mention is a token in the message's Markdown: `<@user-id>`,
`<@group:group-id>`, `<@channel>`, `<@here>`. It counts only in text as
written: not in code, raw HTML or alt text, not after a backslash. The
server (goldmark) and the web app (remark) both run
`internal/chat/mentions/testdata/mention-tokens.json`, so a chip shows
exactly where a token notifies. Any other renderer shows the token as
written.

### Message text

- The composer's editor (`composer/editor/`) keeps the message as
  Markdown, the format it is sent and stored in.
- `Markdown.tsx` renders GFM without raw HTML and allows only http,
  https, mailto, xmpp and irc links (`markdown/injection.test.tsx`).
- Images in the text show as links; only attachments and GIFs served by
  the API show inline.
- Forms and buttons in a message (A2UI) render only through the catalog
  in `chat/forms/`, never as HTML; a poll, whose form is derived from
  it, renders as a poll (`chat/polls/`).

## Installable app and offline

`vite/appShell.ts` writes the head's tags, Aiyori's own web manifest and
builds the one service worker, `/sw.js`, from `src/worker/worker.ts`.
The worker answers pages and build files from its cache and sends
`/api/` and `/docs/` to the network, never cached. It runs only in a
build: try it with `make dev-up` or the e2e `pwa` project.

- The installed app shows the workspace's name and logo. The head names
  the manifest and iOS's icon at fixed paths (`/manifest.webmanifest`,
  `/icons/apple-touch-icon.png`), which the web image's Caddy answers
  from the api (`getAppManifest`, `getAppIcon`); the build's files,
  Aiyori's, stand in while the api cannot answer or there is no logo.
  Neither is precached. The other icons are named by the manifest: with
  a logo the api's, at a URL with their version, so they are cached for
  good; without, the build's. Theme colours stay the design system's;
  the api keeps the light ground as `AppGround`, which
  `vite/appShell.test.ts` holds to the design system.
- The head has no `apple-mobile-web-app-title`: Safari takes the
  home-screen name from the manifest's `name` (since iOS 11.3), so a
  fixed title would hide the workspace's. The tab's favicon stays
  Aiyori's simplified mark, which is legible at 16 pixels where a logo
  often is not; an installed app's window and dock use the manifest's
  icons.
- A changed name or logo reaches an installed app on Chrome, Edge and
  Android at a later start, possibly after the browser asks the person;
  iOS keeps what it was added with.
- A new release's worker takes over at once; an open page only offers
  the reload (`UpdateDialog`) and never reloads while a field holds
  typed text.
- A breaking release (0.x: a new minor) requires the reload
  (`RequiredUpdate`, `src/app/release/`); a patch keeps the offer.
- Signing out, deleting the account and an ended session clear the
  caches.
- Offline, queries pause and the page says so. The composer empties as a
  message leaves it; the messages of a place go out one after the other,
  offline once the connection is back, and one that fails gives its text
  and what it took along back, before what was written since
  (`chat/composer/sending`). Text, files and choices are kept by place
  (`src/ui/keptState.ts`), so nothing of this depends on the composer
  being shown.
- A message is read while the person looks at it: the window visible and
  with the focus (`useAttended`), so one that comes behind another window
  alerts.
- The tab decides its own alerts in one place (`useAlerts`); a device
  that receives push shows no browser alert of its own.

## Failures

A page or part that fails while it renders fails alone. The router's
`defaultErrorComponent` covers pages; `PartBoundary` (`src/ui/`) stands
around each part the shell renders and each slot part another feature
plugs in. The update dialogs are
mounted in `App.tsx` outside every boundary.

Caught errors go to `reportClientError` (`src/app/failures/`) with the
error, the path without query or fragment, the release and the failed
call's request id, never what the page showed. `ErrorText` shows a
failed call's request id in its technical details.

## Mocks

`make dev`, the unit tests and the Playwright specs run on the same MSW
handlers.

- Handlers are typed by the contract (openapi-msw).
- Each feature keeps its handlers, state and seed data in its `mocks/`,
  loaded by its manifest; `src/mocks/handlers.ts` collects them.
- A mock behaves as the server does for the rules the page depends on:
  access, paging (`src/mocks/paging.test.ts` pages every list of the
  contract), search syntax, limits.
- An API change updates the owning feature's mocks in the same change.
- Sign in with `/join#mock-invite`. `VITE_MOCK_SCALE=large` seeds the
  server's maximums (`src/mocks/scale.ts`).

## Unit tests

Vitest runs on jsdom with the mock handlers and `isolate: false`, so
modules stay loaded across files.

- A module jsdom lacks is mocked once in `src/test/setup.ts`; a test file
  has no `vi.mock` (ESLint).
- A test that needs its own fake hands it in where the code takes it, or
  uses the mock handlers, a store's setter or `vi.stubGlobal`.
- A new module-level store gets its reset in `src/test/setup.ts`.

## Texts

- Every visible text is a key in `src/i18n/locales/{en,de,es}.json`
  (`i18n.test.ts` fails on a missing key), under its feature's name;
  what every part shows is under `ui.`.
- German and Spanish address the reader formally (Sie, usted).
- Words a command parses (`/remind me … in 20 min`) are English in every
  language.

## Accessibility

Every page meets WCAG 2.2 AA; the e2e specs run axe on every page they
open.

- **Keyboard.** Everything works by keyboard. A modifier shortcut does
  nothing in a text field or behind a modal (`shortcutGuards.ts`); a
  single-key one acts only on the focused element. Every shortcut is in
  the help that "?" opens.
- **Focus.** Focus never falls to the page: a control that removes
  itself hands it on; a new page focuses its heading
  (`shell/pageFocus.ts`).
- **Escape.** One Escape closes one layer.
- **Announcements.** A change away from the focus gets a status line. A
  virtualized list is never a live region.
- **Motion.** Nothing moves on its own (`src/ui/motion.ts`); an animated
  image starts still.
- **Targets.** At least 24 px; on a touch screen a 44 px hit area
  (Visual check, Touch).
- **Colour** is never the only cue.
- **Names.** An icon button has a name; a control's name holds its
  visible text.
- **Width.** Nothing scrolls sideways at 360 px.

## End-to-end tests

The specs in `web/e2e/` check that a person can do an action and sees
its result, not how the page is built.

- **User terms.** Find by `getByRole` or `getByLabel` with the
  accessible name; no CSS class, DOM order or test id where a role and a
  name exist.
- **Visible outcomes.** Assert what the person sees.
- **One helper per action.** A spec reaches an action through its helper
  (`e2e/navigation.ts`, `e2e/chat.ts`), which knows the desk and the
  phone layout. A new action gets its helper.
- **Projects.** `chromium` (desk), `phone`, `iphone` (WebKit, for what
  Safari does its own way) and `pwa`. A desk-only control's spec skips
  itself on the phone.
- **Guards.** `e2e/test.ts` fails a spec on a console error, a refused
  request or an uncaught exception; a spec that provokes one names it
  (`failingRequests`, `failingParts`).
- **Fast.** No retries, sleeps or longer timeouts. `make e2e SPEC=…`
  runs one spec (`debug-e2e`).
- **Quarantine.** A flaky test goes on `e2e/quarantine.json` with day and
  reason; `make test` fails on an entry older than 30 days.

## Checks

| Command | Checks |
|---|---|
| `make web-lint` | TypeScript, ESLint (size and complexity limits), knip, jscpd, dependency-cruiser, the token lint, Prettier |
| `make test` | Vitest, including the folder check, the module list, every realtime event and every text |
| `make test-e2e` | Playwright with axe on the mocks; only on merged `main` before a release |
| `make web-sweep` | screenshots of every screen in `e2e/sweep/screens.ts` into `web/screenshots/`, for looking at: on large mocks, in German, light and dark, at four widths, each checked for overflow and axe findings. A new page or dialog gets its line in `screens.ts` |
