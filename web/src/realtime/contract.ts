// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a realtime source delivers, apart from where it comes from, so the
// Centrifuge source and the mock implement it without knowing each other.

import type { components } from '../api/schema.gen';

/** Not a topic of the server's: what the connection itself hears. On each
 * connect `connection.opened` with its client id (`connectionId`), and the
 * messages the server sends the connection alone, such as the states of
 * the people it watches (`presence.states`, watchPresence). */
export const connectionTopic = 'connection';

/** What the server sends: what changed, with identifiers only. `resync`
 * is the client's own, after a reconnect that may have missed events. */
export interface RealtimeEvent {
  type: string;
  channelId?: string;
  messageId?: string;
  userId?: string;
  notificationId?: string;
  /** The thread a reply belongs to. */
  threadRootId?: string;
  /** The position of its channel a change took (channel:<id> only); what
   * came after a position is listChannelChanges. */
  seq?: number;
  /** How a conversation stands (channel.advanced): the positions of what
   * can be unread in it, of the newest mention of everyone and of the
   * newest change of what a list shows of it beyond messages (its name,
   * settings or members, a deleted message). The one that equals seq is
   * what this change moved. */
  lastMsgSeq?: number;
  lastBroadcastSeq?: number;
  lastMetaSeq?: number;
  scheduledMessageId?: string;
  reminderId?: string;
  /** The assistant's follow-up, task or long job that changed (agent-tasks.changed). */
  agentTaskId?: string;
  /** The channel entry that changed (channel-entries.changed), and what happened
   * to it: written, confirmed, done, changed or removed. */
  entryId?: string;
  change?: string;
  /** The document that changed (document.changed, with the version it has
   * and as change what happened: created, renamed, text, comments, version
   * or deleted), or
   * that a person is in (document.caret, with their selection's ends at a
   * version; without them they left). */
  documentId?: string;
  /** The data set that changed, was written or whose update failed
   * (data_set.changed). */
  dataSetId?: string;
  version?: number;
  anchor?: number;
  head?: number;
  /** The assistant whose notes changed, and the note (agent-notes.changed);
   * or whose results changed (agent_results.updated). */
  agentId?: string;
  noteId?: string;
  /** The webhook whose delivery changed. */
  webhookId?: string;
  /** A service account whose webhook changed (account_webhook.changed,
   * delivery.updated of its webhook). */
  accountId?: string;
  /** The meeting feed whose import changed (meeting_import.updated). */
  feedId?: string;
  /** The group that changed (group.updated). */
  groupId?: string;
  /** The channel label that changed (labels.changed), or that was put on
   * the channel or taken off (channel_labels.changed). */
  labelId?: string;
  /** The caller's command answer that changed (command.answer.updated), or
   * the answer they rated (answer.rated). */
  answerId?: string;
  /** The workflow that changed (workflow.changed; absent when the
   * channel's own limits changed), or whose run did
   * (workflow_run.changed). */
  workflowId?: string;
  /** The skill that changed (skill.updated). */
  skillId?: string;
  /** The written template that changed (agent-template.changed); absent for the policy. */
  templateId?: string;
  /** The applied template that changed (applied-agent-template.changed). */
  appliedId?: string;
  /** The proposal that came or went (proposals.changed). */
  proposalId?: string;
  /** The AI key that changed (ai_key.updated). */
  keyId?: string;
  /** The catalog entry that changed (connector_server.updated). */
  serverId?: string;
  /** The connector that changed (connector.updated). */
  connectorId?: string;
  /** The connection that changed (connector_connection.updated), or the
   * client id of the realtime connection that opened (connection.opened). */
  connectionId?: string;
  /** The person's own app that changed (connector_app.updated). */
  appId?: string;
  /** What an assistant's change belongs to: its id (answer.rated,
   * evaluation.updated, evaluation_set.updated). */
  ownerId?: string;
  /** The evaluation or the evaluation set that changed. */
  evaluationId?: string;
  setId?: string;
  /** The event rule that changed (event_rule.updated), with its channel as ownerId. */
  ruleId?: string;
  /** The hook that changed (hook.changed), with its scope and owner. */
  hookId?: string;
  scope?: string;
  /** The run whose usage counts (ai_usage.changed), or the workflow run
   * that started, moved on or ended (workflow_run.changed). */
  runId?: string;
  /** The file the malware scanner is done with (attachment.scanned). */
  attachmentId?: string;
  /** What changed of the people the connection watches, whole
   * (presence.states). */
  states?: components['schemas']['Presence'][];
}

/** Delivers the events of one topic until the returned function is called.
 * restart drops the connection, made as whoever was signed in, and follows
 * the topics still subscribed on a new one as whoever is signed in now. */
export interface RealtimeSource {
  subscribe(topic: string, onEvent: (event: RealtimeEvent) => void): () => void;
  restart(): void;
}

/** Each field's kind, for every field of RealtimeEvent (the type makes
 * this list whole). */
const kinds: { [K in keyof RealtimeEvent]-?: 'string' | 'number' | 'list' } = {
  type: 'string',
  channelId: 'string',
  messageId: 'string',
  userId: 'string',
  notificationId: 'string',
  threadRootId: 'string',
  scheduledMessageId: 'string',
  reminderId: 'string',
  agentTaskId: 'string',
  templateId: 'string',
  appliedId: 'string',
  labelId: 'string',
  entryId: 'string',
  change: 'string',
  documentId: 'string',
  dataSetId: 'string',
  version: 'number',
  anchor: 'number',
  head: 'number',
  agentId: 'string',
  noteId: 'string',
  webhookId: 'string',
  accountId: 'string',
  feedId: 'string',
  groupId: 'string',
  answerId: 'string',
  skillId: 'string',
  workflowId: 'string',
  proposalId: 'string',
  keyId: 'string',
  serverId: 'string',
  connectorId: 'string',
  connectionId: 'string',
  appId: 'string',
  ownerId: 'string',
  evaluationId: 'string',
  setId: 'string',
  ruleId: 'string',
  hookId: 'string',
  scope: 'string',
  runId: 'string',
  attachmentId: 'string',
  seq: 'number',
  lastMsgSeq: 'number',
  lastBroadcastSeq: 'number',
  lastMetaSeq: 'number',
  states: 'list',
};

const kindOf = (value: unknown) => (Array.isArray(value) ? 'list' : typeof value);

/** Whether data the connection delivered has an event's shape: a type, and
 * each field this build knows of its kind. A field it does not know
 * passes (a newer server's); an event of a wrong shape is dropped at the
 * boundary instead of reaching a query key as something else. */
export function isRealtimeEvent(data: unknown): data is RealtimeEvent {
  if (typeof data !== 'object' || data === null || Array.isArray(data)) return false;
  if (typeof (data as { type?: unknown }).type !== 'string') return false;
  return Object.entries(data).every(([field, value]) => {
    const kind = kinds[field as keyof RealtimeEvent] as string | undefined;
    return kind === undefined || value === undefined || kindOf(value) === kind;
  });
}
