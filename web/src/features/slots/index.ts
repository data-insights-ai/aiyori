// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The slots a feature plugs into, and the list of installed features that
// fills them (src/app/features.ts, the web app's module list). The shell,
// the router, chat and realtime read the slots; no feature names another
// that plugs into it.
import type { QueryKey } from '@tanstack/react-query';
import type { AnyRoute } from '@tanstack/react-router';
import type { HttpHandler } from 'msw';
import type { ComponentType } from 'react';

import type { RealtimeEvent } from '../../realtime/contract';
import type { ComposerAction } from './composer';
import type {
  AnswerPart,
  BackgroundPart,
  NotificationSettingsPart,
  PushReceiver,
  GroupList,
  CustomEmojiSource,
  MarkdownImage,
  ChannelSettingsPart,
  DraftedChannels,
  BuiltinConnectorPanel,
  ChannelHeaderPart,
  ChannelMenuPart,
  ChannelTab,
  ChannelNoticePart,
  LiveBlockPart,
  MentionAgents,
  ExternalAgentPart,
  ProposalPart,
  AgentKind,
  AgentsTabPart,
  MessageMenuPart,
  MessagePart,
  Part,
  Sealing,
  Section,
  WritingHelpPart,
} from './parts';

export type * from './composer';
export type * from './parts';

/** What a feature's mocks add to the mock server, and how a test resets
 * their state. */
export interface FeatureMocks {
  handlers: readonly HttpHandler[];
  reset?: () => void;
}

/** One feature, as the app plugs it in. */
export interface FeatureManifest {
  /** Pages in the signed-in frame. */
  routes?: readonly AnyRoute[];
  /** Pages without the frame (signing in, joining). */
  standalone?: readonly AnyRoute[];
  /** Sections of the settings, each in a named group. */
  settings?: readonly Section<'account' | 'workspace' | 'security'>[];
  /** Sections of the administration, each in a named group. */
  admin?: readonly Section<'organization' | 'records'>[];
  /** Tabs of a conversation's details, after chat's own. */
  channelTabs?: readonly ChannelTab[];
  /** Sections of a conversation's settings, after who may post and
   * before leaving and archiving. */
  channelSettings?: readonly ChannelSettingsPart[];
  /** Sections of an outside agent's dialog, after its keys. */
  externalAgentParts?: readonly ExternalAgentPart[];
  /** Actions of an assistant on its page, after its own; each decides
   * whether it shows. */
  assistantActions?: readonly Part<{ assistantId: string }>[];
  /** Its runtime of agents on the Agents pages of the settings and the
   * administration: the dialog a row opens, the form "New agent" opens
   * for it and what a row adds of it. */
  agentKinds?: readonly AgentKind[];
  /** The owner's opt-in of an outside agent to being asked where it is
   * no member, on the page that connects a tool as it (/connect). */
  agentOptIn?: readonly ExternalAgentPart[];
  /** Panels of the Limits page, after the agents' invocations: each a
   * limit on what agents use, with its use. */
  limits?: readonly Part<object>[];
  /** Parts of a conversation's Agents tab, after its own. */
  agentsTabParts?: readonly AgentsTabPart[];
  /** Notices at the top of every signed-in page, after the offline and
   * update notices, each loaded with its own chunk. */
  notices?: readonly Part<object>[];
  /** Parts the signed-in frame keeps mounted: they show nothing, or only
   * a question while one is asked. */
  background?: readonly BackgroundPart[];
  /** Sections of the notification settings. */
  notificationSettings?: readonly NotificationSettingsPart[];
  /** Whether this device gets notifications by push. */
  pushReceivers?: readonly PushReceiver[];
  /** Entries of the sidebar's menu under the threads and saved messages. */
  sidebar?: readonly ComponentType[];
  /** The conversations the sidebar marks as drafted. */
  draftedChannels?: readonly DraftedChannels[];
  /** The groups chat and notify mention, name and pick. */
  groups?: readonly GroupList[];
  /** Parts of a message: above an answer, first under its text, among
   * the extras under it, or at its end. */
  messageParts?: readonly MessagePart[];
  /** Images a message's Markdown shows as images, where every other
   * image is a link (a posted GIF). */
  markdownImages?: readonly MarkdownImage[];
  /** The workspace's custom emoji, shown beside the standard ones; the
   * first installed serves. */
  customEmoji?: readonly CustomEmojiSource[];
  /** Parts of an assistant's answer: where it waits for the reader,
   * under it once closed, or at its end; each decides whether it shows. */
  answerParts?: readonly AnswerPart[];
  /** Items of a message's "…" menu. */
  messageMenu?: readonly MessageMenuPart[];
  /** Help with the text while a message is edited. */
  writingHelp?: readonly WritingHelpPart[];
  /** A mark after a conversation's name. */
  channelHeader?: readonly ChannelHeaderPart[];
  /** Notices above a conversation's messages, after chat's own. */
  channelNotices?: readonly ChannelNoticePart[];
  /** How it shows and decides the kinds of proposal its module keeps in
   * Waiting for you (Activity). */
  proposals?: readonly ProposalPart[];
  /** The kinds of live block its module brings to documents. */
  liveBlocks?: readonly LiveBlockPart[];
  /** Which agents that are no member the mention list offers; the first
   * installed serves. */
  mentionAgents?: readonly MentionAgents[];
  /** Items of a conversation's menu. */
  channelMenu?: readonly ChannelMenuPart[];
  /** End-to-end encryption of conversations (ADR 0006); the first
   * installed serves. */
  sealing?: readonly Sealing[];
  /** Panels of built-in connectors on the person's connectors page. */
  builtinConnectors?: readonly BuiltinConnectorPanel[];
  /** What it adds to the composer, each loaded with its own chunk. */
  composerActions?: readonly (() => Promise<ComposerAction>)[];
  /** Those of its composer actions that also serve an end-to-end
   * encrypted channel, whose composer runs no other: the others would
   * hand the server text (drafts, commands, scheduling). */
  sealedComposerActions?: readonly (() => Promise<ComposerAction>)[];
  /** The queries an event makes stale that the feature shows (undefined
   * when it shows none; every feature's keys refetch). */
  realtime?: {
    keys: (event: RealtimeEvent) => QueryKey[] | undefined;
  };
  /** Its mocks, loaded in mock mode and by tests; a production build drops them. */
  mocks?: (() => Promise<FeatureMocks>) | undefined;
}

type Slot = Exclude<
  keyof FeatureManifest,
  'realtime' | 'mocks' | 'composerActions' | 'sealedComposerActions'
>;

let installed: readonly FeatureManifest[] = [];

/** Installs the app's features; src/app/features.ts calls it once. */
export function installFeatures(features: readonly FeatureManifest[]) {
  installed = features;
}

/** The installed features. */
export function installedFeatures(): readonly FeatureManifest[] {
  return installed;
}

/** A slot's entries, in the order of the features. */
export function slot<K extends Slot>(key: K): NonNullable<FeatureManifest[K]>[number][] {
  return installed.flatMap((f): readonly unknown[] => f[key] ?? []) as NonNullable<
    FeatureManifest[K]
  >[number][];
}

let preloading: Promise<unknown> | undefined;
let composer: readonly ComposerAction[] = [];
let sealedComposer: readonly ComposerAction[] = [];

/** The composer's actions, once the signed-in frame loaded them; in an
 * end-to-end encrypted channel only those that serve one. */
export function composerActions(sealed = false): readonly ComposerAction[] {
  return sealed ? sealedComposer : composer;
}

/** What preloadSlots leaves out: the pages, which the router loads, and
 * what holds no parts. */
const notParts = new Set<keyof FeatureManifest>([
  'routes',
  'standalone',
  'settings',
  'admin',
  'composerActions',
  'sealedComposerActions',
  'realtime',
  'mocks',
]);

/** A part in a chunk of its own (lazyRouteComponent), until it loaded. */
type Preloadable = { preload?: () => Promise<unknown> };

/** Every part the features plug into a slot: the entry itself (a notice)
 * or its fields (a tab's Tab, sealing's Body and Gate). */
function parts(): unknown[] {
  return installed.flatMap((feature) =>
    Object.entries(feature as Record<string, unknown>)
      .filter(([key]) => !notParts.has(key as keyof FeatureManifest))
      .flatMap(([, entries]): unknown[] => (Array.isArray(entries) ? entries : []))
      .flatMap((entry): unknown[] => [
        entry,
        ...(entry !== null && typeof entry === 'object'
          ? Object.values(entry as Record<string, unknown>)
          : []),
      ]),
  );
}

/** Loads every part the features plug into a slot (notices, tabs, message
 * and header parts, a service account's dialog) and the composer's
 * actions, which come in chunks of their own, so a page shows them at
 * once: a part still loading shows nothing in its place (PartBoundary).
 * The signed-in frame waits for it once. */
export function preloadSlots(): Promise<unknown> {
  const actions = installed.flatMap((f) => f.composerActions ?? []);
  const sealed = installed.flatMap((f) => f.sealedComposerActions ?? []);
  preloading ??= Promise.all([
    ...parts().flatMap((p) => (typeof p === 'function' && (p as Preloadable).preload?.()) || []),
    Promise.all(actions.map((load) => load())).then((loaded) => {
      composer = loaded;
    }),
    Promise.all(sealed.map((load) => load())).then((loaded) => {
      sealedComposer = loaded;
    }),
  ]);
  return preloading;
}
export * from './liveParams';
