// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The parts a feature plugs into the pages of others: sections, tabs, a
// message's and a conversation's parts and menus, the sealing of an
// encrypted channel.
import type { AnyRoute } from '@tanstack/react-router';
import type { ComponentType, ReactNode } from 'react';

import type { components } from '../../api/schema.gen';

type Channel = components['schemas']['Channel'];
type Message = components['schemas']['Message'];

/** A component a slot shows; one loaded with its own chunk preloads. */
export type Part<P> = ComponentType<P> & { preload?: () => Promise<void> | undefined };

/** A section of the settings or of the administration, in its group of
 * the navigation (src/app/shell/sectionPages.tsx names the groups). Its route is
 * a child of settingsRoute or adminRoute (src/app/baseRoutes.tsx). */
export interface Section<G extends string = string> {
  group: G;
  /** The i18n key of its name. */
  label: string;
  route: AnyRoute;
  /** The label of the section it follows in its group, when that is
   * another feature's (meeting tools after slash commands); otherwise it
   * follows the features' order. */
  after?: string;
  /** The i18n key of the section it is a page of (Administration → AI):
   * the pages of one section show as that one section in the navigation,
   * and each under a strip of its pages. */
  under?: string;
  /** Shown to a guest too: its operations are open to guests (x-guests,
   * docs/explanation/guests.md). Every other section is left out of a guest's settings. */
  guests?: true;
  /** For compliance accounts alone (legal holds, docs/explanation/legal-holds.md): only they see
   * it, and of the administration they see nothing else. */
  compliance?: true;
}

/** A tab of a conversation's details, after chat's own (about, members,
 * files), for the readers it is shown to. */
export interface ChannelTab {
  id: string;
  /** The i18n key of its name. */
  label: string;
  shown: (channel: Channel, admin: boolean) => boolean;
  /** Shown to guests too: what it reads is open to them
   * (docs/explanation/guests.md). */
  guests?: boolean;
  /** Ids it had before, whose addresses open it (the AI tab became
   * Agents). */
  formerly?: readonly string[];
  /** The query `shown` reads, if any: the details fetch it, so a link
   * straight to the tab opens it once it answered. */
  query?: () => { queryKey: readonly unknown[]; queryFn: () => Promise<unknown> };
  Tab: Part<{ channel: Channel; admin: boolean }>;
}

/** A part of a message: above an assistant's answer, first under its
 * text (the reader's translation), among the extras under it, or at
 * their end after its form (link previews). */
export interface MessagePart {
  place: 'answer' | 'lead' | 'extras' | 'end';
  /** Set for one that also serves an end-to-end encrypted conversation:
   * shown as `lead` or `extras`, it takes nothing about the message from
   * the server's word (ADR 0006). */
  sealed?: true;
  /** `mine` when the reader wrote the message. */
  Part: Part<{ message: Message; mine: boolean }>;
}

/** Items a feature adds to a message's "…" menu (reminders' "Remind me"):
 * design system `MenuItem`s or a `MenuGroup` of them. `close` closes the
 * menu; `dialog` shows a dialog the menu outlives (it closes as an item is
 * chosen), and `dialog(undefined)` takes it away. */
export interface MessageMenuPart {
  /** Where its items stand: by default among saving and pinning; `text`
   * after copying the text and the link, for what works on the text
   * (Translate); `edit` after Edit, only while the reader may edit the
   * message (Edit with your agent). */
  place?: 'text' | 'edit';
  /** A part that is a submenu: the i18n key of the item that opens it;
   * the part names its items' group ("Set a reminder for:"). */
  submenu?: string;
  Part: Part<{
    message: Message;
    close: () => void;
    dialog: (node: ReactNode) => void;
    /** Starts editing the message with the help to write open
     * (WritingHelpPart), for a part at `edit`. */
    editWithHelp?: (() => void) | undefined;
  }>;
}

/** Help with a text the person writes outside the composer, whose actions
 * are its own slot: under the text while they edit a message (the
 * assistant's suggestions). Never for an end-to-end encrypted one. */
export type WritingHelpPart = Part<{
  channelId: string;
  threadRootId: string | undefined;
  /** The text field's id, which gets the focus back. */
  fieldId: string;
  text: string;
  /** Replaces the text as one step the person can undo. */
  revise: (text: string) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}>;

/** A mark of a conversation's header, after its name (shares' mark,
 * notify's "Muted"). */
export interface ChannelHeaderPart {
  place: 'marks';
  Part: Part<{ channel: Channel; title: string; me: string }>;
}

/** A notice above a conversation's messages, after chat's own (archived,
 * guests): which outside agents read more there than the asking message
 * (invocations). It shows nothing when it has nothing to say. */
export type ChannelNoticePart = Part<{ channel: Channel }>;

/** How Waiting for you in Activity shows a kind of proposal (notify's
 * listProposals), deciding it in place: the feature of the module that
 * keeps that kind gives it. A kind no feature shows is left out, as the
 * API asks of a client. */
export interface ProposalPart {
  kind: string;
  Part: Part<{ proposal: components['schemas']['Proposal'] }>;
}

/** Whether an agent that is no member of a conversation may be mentioned
 * there by the reader (ADR 0040, mention without membership), given who
 * is a member: a hook, called on every render of the mention list. The
 * first installed serves; without one only chat's own rule holds (an
 * assistant in a direct conversation). A guest is never offered one. */
export type MentionAgents = (
  channel: Channel | undefined,
) => (agent: components['schemas']['DirectoryEntry'], memberIds: ReadonlySet<string>) => boolean;

/** Items a feature adds to a conversation's menu, under its name in the
 * header (notify's notification levels, each a `MenuSubmenu`, and mute);
 * `close` closes it. */
export interface ChannelMenuPart {
  Part: Part<{ channel: Channel; title: string; me: string; close: () => void }>;
}

/** An end-to-end encrypted channel's messages and files (ADR 0006):
 * encrypted and opened in the browser, never as text on the server. Chat
 * and files use the first installed one; without one, an encrypted
 * channel shows nothing to read and takes nothing to write. */
export interface Sealing {
  /** The channels marked encrypted for good here (ADR 0006), as read;
   * onMarked hears of each one another tab or the crypto worker marks. */
  openSealed: (userId: string, onMarked: (id: string) => void) => Promise<ReadonlySet<string>>;
  /** Whether marked, from memory; undefined until the marks are read. */
  sealedNow: (userId: string, channelId: string) => boolean | undefined;
  knownSealed: (userId: string, channelId: string) => Promise<boolean>;
  markSealed: (userId: string, channelId: string) => Promise<void>;
  /** Encrypts and posts a message, with the keys of its files. */
  post: (
    channelId: string,
    body: components['schemas']['NewMessage'],
  ) => Promise<Pick<Message, 'id' | 'threadRootId' | 'notAsked'>>;
  /** Encrypts a file for send to upload, named blank; its key goes with the message. */
  upload: <A extends { id: string }>(
    channelId: string,
    file: File,
    send: (sealed: File) => Promise<A>,
  ) => Promise<A>;
  /** Drops the key of an upload a draft let go unsent. */
  forget: (uploadId: string) => void;
  /** A sealed message's text and files as this device opened them. */
  Body: Part<{ message: Message; mine: boolean }>;
  /** The composer (children) once this device may write; until then why not. */
  Gate: Part<{ channelId: string; children: ReactNode }>;
}

/** The panel of a built-in connector on Settings → Connectors (Google's
 * accounts), for the catalog's built-in connector of that name. The page
 * shows it while the catalog has that connector, and people's own apps
 * for it below while the admin allows them. */
export interface BuiltinConnectorPanel {
  /** The built-in connector's name in the catalog (`google`). */
  connector: string;
  /** `server` is undefined while the catalog loads or failed to load:
   * the panel shows its loading state, then the error. */
  Part: Part<{ server: components['schemas']['ConnectorServer'] | undefined }>;
  /** What people's own apps say of this provider alone: the handbook's
   * page on registering an app there, and the i18n keys of the section's
   * intro, of where the secret is found, and of what the admin's switch
   * that allows own apps says when on (`{{connector}}` its name). */
  ownApps?: { guide: string; intro: string; secretHint: string; allowedOn: string };
}

/** What an answer part is shown with: the answer's message id and its
 * conversation's, the answer, its assistant's name and the
 * conversation's way of rendering Markdown. */
export interface AnswerPartProps {
  id: string;
  channelId: string;
  answer: NonNullable<Message['answer']>;
  author: string;
  render: (markdown: string) => ReactNode;
}

/** A part of an assistant's answer in a conversation: where it waits for
 * the reader (`waiting`: their review of a held answer, their
 * confirmation of a call), under it once it closed (`done`: rating it),
 * or at its end (`end`: a kept answer's text). The part decides from the
 * answer whether it shows. */
export interface AnswerPart {
  place: 'waiting' | 'done' | 'end';
  Part: Part<AnswerPartProps>;
}

/** The conversations the reader keeps a draft in, which the sidebar marks:
 * a hook the sidebar calls on every render. */
export type DraftedChannels = () => ReadonlySet<string>;

/** A section of a conversation's settings, after who may post and before
 * leaving and archiving (sharing it with another organization). */
export type ChannelSettingsPart = Part<{ channel: Channel; admin: boolean }>;

/** What a part of an outside agent's dialog reads of the agent: its
 * Agent or its User. */
export interface ExternalAgentRef {
  id: string;
  displayName: string;
  ownerId?: string | undefined;
  askable?: boolean | undefined;
}

/** A section of an outside agent's dialog, after its keys: its owner's
 * own agent (mine) or, in the administration, any. `set` says whether
 * the caller may change what the part manages: the owner of a person's
 * agent, an admin for the organization's (its webhook). */
export type ExternalAgentPart = Part<{ account: ExternalAgentRef; set: boolean }>;

/** A part of a conversation's Agents tab, after its agents, policy and
 * yeses, where it is shown (the assistant's settings there). */
export interface AgentsTabPart {
  shown: (channel: Channel) => boolean;
  Part: Part<{ channel: Channel; admin: boolean }>;
}

/** One runtime of the agents on the Agents pages (docs/explanation/agents.md, "One thing:
 * the agent"), whose rows the invocations feature lists from listAgents:
 * hosted (assistant) or external (identity). The page has one "New
 * agent" that asks where it runs, then opens that runtime's form. */
export interface AgentKind {
  /** The runtime it handles, as listAgents names it. */
  runtime: components['schemas']['AgentRuntime'];
  /** One agent's dialog, opened from its row: its runtime's own
   * sections, as the caller manages them on that page. */
  Dialog: Part<{ agentId: string; place: AgentPlace; onClose: () => void }>;
  /** The form that creates one, after "New agent" chose this runtime:
   * the caller's own in the settings, the organization's in the
   * administration. `onCreated` hears of the new agent. */
  New: Part<{ place: AgentPlace; onCreated: () => void; onClose: () => void }>;
  /** What a row says of the agent beyond its runtime and grant (an
   * assistant's model), as MetaLineItems, if anything. */
  Detail?: Part<{ agentId: string }>;
  /** What its runtime says above the list on the page (the organization's
   * instructions, a missing AI provider), if anything. */
  Lead?: Part<{ place: AgentPlace }>;
}

/** The Agents page of the settings or of the administration. */
export type AgentPlace = 'settings' | 'admin';

/** An image a message's Markdown shows as one, where every other image is
 * a link, so a message loads no tracking pixel: one a feature passes on
 * through the API (a posted GIF). */
export interface MarkdownImage {
  /** Whether the image's address is this feature's. */
  accepts: (src: string) => boolean;
  Image: Part<{ src: string; alt: string }>;
}

/** The workspace's custom emoji, which messages, reactions and the emoji
 * picker show beside the standard ones: a hook that reads them (undefined
 * while they load), called on every render, and the image of one, whose
 * name `decorative` leaves to what surrounds it. The first installed
 * serves. */
export interface CustomEmojiSource {
  emoji: () => readonly components['schemas']['CustomEmoji'][] | undefined;
  Image: Part<{ emoji: components['schemas']['CustomEmoji']; decorative: boolean }>;
}

/** A group of people as chat and notify name, mention and pick it (docs/explanation/user-groups.md). */
export interface NamedGroup {
  id: string;
  handle: string;
  displayName: string;
  memberIds: readonly string[];
  /** The account that manages it by hand, its creator; undefined while an
   * identity or sign-on provider manages it. */
  handManagedBy: string | undefined;
}

/** The groups the reader may mention and pick: a hook, called on every
 * render; undefined while they load and for a guest, to whom groups are
 * closed. The first installed serves; without one there are none. */
export type GroupList = () => readonly NamedGroup[] | undefined;

/** A section of the notification settings, after notify's own and before
 * the conversations' own settings (browser alerts, push, the digest). */
export type NotificationSettingsPart = Part<{
  settings: components['schemas']['NotificationSettings'];
}>;

/** Whether this device gets the person's notifications by push, given
 * their push setting, so an open page leaves its alerts to push: a hook,
 * called on every render. The first installed serves; without one no
 * device does. */
export type PushReceiver = (pushOn: boolean) => boolean;

/** The parameters of a live block: JSON its module's schema takes. */
export type LiveBlockParams = Record<string, unknown>;

/** A kind of live block in documents, by the feature of the module that
 * brings it (module.LiveBlock in internal/module): a document holds the
 * kind and the parameters, and the block reads its data itself, with the
 * reader's rights. The document names the block by its kind unless the block
 * gives a title of its own (`onTitle`), says when its module is
 * switched off and holds the buttons that change and remove it. */
export interface LiveBlockPart {
  /** The kind, as the server's side names it. */
  kind: string;
  /** The i18n key of its name, over the block and in the insert menu. */
  label: string;
  /** Set where it serves a document of an end-to-end encrypted conversation:
   * the server learns nothing by it of what the text says but that somebody
   * looks at a message of the same conversation. The others say that they are
   * not available there. */
  sealed?: true;
  /** Whether it can show these parameters; what is pasted with others is
   * left out, as the server refuses it. */
  accepts: (params: LiveBlockParams) => boolean;
  /** How many of them a document holds at most, as the server's side says
   * (LiveBlock.Most); without it as many as live blocks altogether. */
  most?: number;
  /** The data. `channelId` is the document's conversation, whose topic the
   * page follows; a block of another one follows that itself (useTopic),
   * and its feature's realtime keys make its queries stale. */
  Block: Part<LiveBlockData>;
  /** A dialog that asks for the parameters of a new block, or changes
   * those of one; onDone with what the document stores, then it closes. */
  Settings: Part<LiveBlockSettings>;
}

/** What a live block's data gets. */
export interface LiveBlockData {
  params: LiveBlockParams;
  channelId: string;
  /** Names the block after what it shows, for as long as the reader may
   * know that name; undefined goes back to the kind's. */
  onTitle: (title: string | undefined) => void;
}

/** What the dialog of a live block's parameters gets: those it has now,
 * none for a new block. */
export interface LiveBlockSettings {
  channelId: string;
  params: LiveBlockParams | undefined;
  onDone: (params: LiveBlockParams) => void;
  onClose: () => void;
}

/** What the signed-in frame keeps mounted that shows nothing (keeping this
 * device's push subscription fresh). */
export type BackgroundPart = Part<object>;
