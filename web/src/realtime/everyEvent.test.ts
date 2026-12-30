// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from './contract';
import { keysFor } from './events';
import { serverEvents } from './serverEvents.gen';

// Every event the server sends a browser (serverEvents, generated from the
// Go constants by internal/checks), with the queries it makes stale, which
// docs/explanation/frontend.md lists by the state they hold. A new event
// fails here until it has a row (add-realtime-event).
// Keys several events share.
const changedMessage: QueryKey[] = [
  ['chat', 'pins', 'c1'],
  ['chat', 'saved'],
  ['chat', 'messages-by-id'],
  ['chat', 'search'],
  ['chat', 'message', 'm1'],
  ['chat', 'replies', 'r1'],
  ['chat', 'message', 'r1'],
];
const onTheMessage: QueryKey[] = [
  ['chat', 'messages', 'c1'],
  ['chat', 'message', 'm1'],
  ['chat', 'replies', 'r1'],
  ['chat', 'threads'],
];
const history: QueryKey[] = [
  ['chat', 'messages', 'c1'],
  ['chat', 'pins', 'c1'],
  ['chat', 'channels'],
  ['chat', 'saved'],
  ['chat', 'threads'],
  ['chat', 'replies'],
  ['chat', 'message'],
  ['notify', 'inbox'],
  ['chat', 'search'],
  ['search', 'workspace'],
];
const saved: QueryKey[] = [
  ['chat', 'saved'],
  ['chat', 'replies'],
  ['chat', 'messages', 'c1'],
  ['chat', 'pins', 'c1'],
  ['chat', 'message', 'm1'],
];
const account: QueryKey[] = [
  ['identity', 'users'],
  ['identity', 'directory'],
  ['identity', 'me'],
  ['profiles', 'u1'],
  ['assistant', 'list'],
];
const following: QueryKey[] = [
  ['chat', 'positions', 'thread', 'r1'],
  ['chat', 'message', 'r1'],
  ['chat', 'messages', 'c1'],
];

// Who is in a channel: its members, whose presence one sees, the channel
// browser's counts, the system line, and who waits for its encrypted group.
const membership = [
  ['chat', 'channel', 'c1'],
  ['chat', 'members', 'c1'],
  ['chat', 'presence'],
  ['chat', 'directory'],
  ['chat', 'messages', 'c1', 'newest'],
  ['encryption', 'group', 'c1'],
];

const updates: Record<string, QueryKey[]> = {
  // The Agents pages list a new service account.
  'account.created': [...account, ['invocations', 'agents'], ['workspace', 'statistics']],
  'account_webhook.changed': [['integrations', 'account-webhook', 'sa1']],
  'agent_access.changed': [['invocations', 'access', 'c1']],
  // Only the lists that show the agent (holdingKey), and its entry, whose
  // badge and mention list name its runtime.
  'agent_runtime.changed': [
    ['~holding', 'u1', 'identity', 'users'],
    ['~holding', 'u1', 'identity', 'my-service-accounts'],
    ['~holding', 'u1', 'identity', 'directory'],
    ['profiles', 'u1'],
    ['~holding', 'u1', 'invocations', 'agents'],
  ],
  'agent_settings.changed': [
    ['invocations', 'settings'],
    // Every conversation's rules carry the workspace's switch.
    ['invocations', 'access'],
  ],
  'ai_key.updated': [
    ['billing', 'keys'],
    ['assistant', 'models'],
  ],
  'ai_usage.changed': [
    ['billing', 'usage'],
    ['billing', 'run-use'],
  ],
  'answer.rated': [['assistant', 'ratings', 'x1']],
  'answer.updated': [
    ['chat', 'message', 'm1'],
    ['chat', 'replies', 'r1'],
  ],
  'api_keys.changed': [
    ['identity', 'api-keys'],
    ['identity', 'service-account-keys'],
  ],
  'agent-notes.changed': [['memory', 'notes', 'a1']],
  'agent-tasks.changed': [['schedule', 'assistant-tasks']],
  'agent_instructions.changed': [
    ['assistant', 'instructions'],
    ['assistant', 'capabilities'],
  ],
  'agent_trust_policy.changed': [
    ['assistant', 'trust-policy'],
    ['assistant', 'capabilities'],
  ],
  'agent_results.updated': [['assistant', 'versions', 'a1']],
  'agents.changed': [
    ['assistant', 'list'],
    ['assistant', 'capabilities'],
    ['invocations', 'agents'],
  ],
  // A file of a message shows anew, and an upload in the composer.
  'attachment.scanned': [
    ['chat', 'messages', 'c1'],
    ['chat', 'files', 'c1'],
    ...changedMessage,
    ['files', 'attachment', 'at1'],
  ],
  'audit.recorded': [['audit', 'events']],
  'billing.changed': [
    ['billing', 'policy'],
    ['billing', 'person-limits'],
    ['billing', 'search'],
    ['assistant', 'models'],
  ],
  'channel-entries.changed': [
    ['memory', 'entries', 'c1'],
    ['chat', 'search'],
  ],
  'document.changed': [
    ['documents', 'list', 'c1'],
    ['documents', 'ofChannel', 'c1'],
    ['chat', 'search'],
  ],
  'data_set.changed': [
    ['datasets', 'list', 'c1'],
    ['datasets', 'one', 's1'],
  ],
  // The list and the inbox follow the positions (positionsKey): one
  // syncChanges, and the entries that moved by id.
  'channel.advanced': [['chat', 'positions']],
  'channel.read': [['chat', 'positions', 'c1']],
  'channel.retention_updated': [['compliance', 'channel', 'c1']],
  'channel.updated': [
    ['chat', 'channel', 'c1'],
    ['chat', 'positions', 'c1'],
    ['chat', 'directory'],
    // A system line is posted with it, and it is the newest message.
    ['chat', 'messages', 'c1', 'newest'],
    // Who may post there: the posters changed with the mode or alone.
    ['chat', 'posters', 'c1'],
  ],
  'channels.changed': [
    // Only the named conversation's entry refetches.
    ['chat', 'positions', 'c1'],
    ['chat', 'directory'],
    // The named conversation changed for the caller: a direct one turned
    // read-only or writable as its other person was disabled or enabled.
    ['chat', 'channel', 'c1'],
  ],
  'command.answer.updated': [['assistant', 'command-answer', 'x1']],
  'commands.changed': [
    ['integrations', 'commands'],
    // A command an integration took marks a channel's workflow
    // (commandShadowed): every channel's list and an open workflow.
    ['workflows', 'channel'],
    ['workflows', 'workflow'],
  ],
  'connector.updated': [
    ['connectors', 'list'],
    ['skills', 'list'],
    ['assistant', 'capabilities'],
  ],
  'connector_app.updated': [['connectors', 'apps']],
  'connector_connection.updated': [
    ['connectors', 'connections'],
    ['assistant', 'capabilities'],
    ['integrations', 'google-reads'],
  ],
  'connector_server.updated': [
    ['connectors'],
    ['skills'],
    ['assistant', 'capabilities'],
    ['integrations', 'google-reads'],
  ],
  'delivery.updated': [['integrations', 'deliveries', 'w1']],
  'drafts.changed': [
    ['schedule', 'drafts'],
    ['schedule', 'summary'],
  ],
  'encryption.committed': [
    ['encryption', 'group', 'c1'],
    ['encryption', 'opened', 'c1'],
  ],
  'encryption.devices_changed': [
    ['encryption', 'devices'],
    ['encryption', 'group'],
    ['encryption', 'status'],
  ],
  'encryption.keys_changed': [
    ['encryption', 'keys'],
    ['encryption', 'status'],
  ],
  'encryption.welcomed': [
    ['encryption', 'welcomes'],
    ['encryption', 'group'],
    ['encryption', 'opened'],
  ],
  'dictation.changed': [['integrations', 'dictation-settings']],
  'emoji.changed': [['chat', 'emoji']],
  'evaluation.updated': [['assistant', 'evaluations', 'o1']],
  'evaluation_set.updated': [['assistant', 'evaluation-sets', 'o1']],
  'workflow.changed': [
    ['workflows', 'channel', 'c1'],
    ['workflows', 'limits', 'c1'],
  ],
  'workflow_run.changed': [
    ['workflows', 'runs'],
    ['workflows', 'run'],
    // A run that ended may have written the channel's digest.
    ['workflows', 'digest', 'c1'],
  ],
  'workflow_overview.changed': [['workflows', 'overview']],
  'agent-template.changed': [
    ['templates', 'gallery'],
    ['templates', 'preview'],
  ],
  'applied-agent-template.changed': [
    ['templates', 'applied'],
    ['templates', 'preview'],
  ],
  'gifs.changed': [
    ['integrations', 'gif-settings'],
    ['integrations', 'commands'],
  ],
  'group.member_added': [['groups']],
  'group.member_removed': [['groups']],
  'group.updated': [['groups']],
  'group_links.changed': [
    ['chat', 'group-links', 'c1'],
    ['chat', 'members', 'c1'],
  ],
  'hold.updated': [['holds']],
  'labels.changed': [['chat', 'labels']],
  // A label on or off a channel also brings or takes its workspace workflows.
  'channel_labels.changed': [
    ['chat', 'labels', 'channel', 'c1'],
    ['workflows', 'channel', 'c1'],
  ],
  'hook.changed': [
    ['assistant', 'hooks'],
    ['assistant', 'capabilities'],
  ],
  'hosts.changed': [['workspace', 'hosts']],
  'invites.changed': [['identity', 'invites']],
  'switches.changed': [['workspace', 'switches']],
  'import.updated': [['imports']],
  'interaction.answered': onTheMessage,
  'interaction.updated': onTheMessage,
  'poll.closed': onTheMessage,
  'meeting_apps.changed': [['integrations', 'meeting-apps']],
  'meeting_feeds.changed': [['integrations', 'meeting-feeds', 'c1']],
  'meeting_import.updated': [['integrations', 'meeting-imports', 'f1']],
  'member.added': membership,
  'member.removed': membership,
  'mention.added': [['chat', 'positions', 'c1']],
  'message.acknowledged': onTheMessage,
  'message.deleted': [
    ['chat', 'messages', 'c1'],
    ['chat', 'files', 'c1'],
    ['chat', 'positions'],
    ...changedMessage,
    // It may have been a comment on a document.
    ['documents', 'comments', 'c1'],
    // The digest written from it goes with it.
    ['workflows', 'digest', 'c1'],
    ['search', 'workspace'],
  ],
  'message.edited': [
    ['chat', 'messages', 'c1'],
    ['chat', 'files', 'c1'],
    ...changedMessage,
    ['workflows', 'digest', 'c1'],
  ],
  'message.pinned': [['chat', 'pins', 'c1']],
  'message.alerted': [['notify', 'inbox']],
  'message.posted': [
    ['chat', 'messages', 'c1'],
    ['chat', 'files', 'c1'],
    ['chat', 'positions'],
    ['chat', 'message', 'm1'],
    ['chat', 'replies', 'r1', 'newest'],
    ['chat', 'message', 'r1'],
    ['documents', 'comments', 'c1', 'sealed'],
  ],
  'message.previewed': [['chat', 'messages', 'c1'], ['chat', 'files', 'c1'], ...changedMessage],
  'message.saved': saved,
  'message.unacknowledged': onTheMessage,
  'message.unpinned': [['chat', 'pins', 'c1']],
  'message.unsaved': saved,
  'messages.expired': history,
  'messages.imported': history,
  'notification-settings.changed': [
    ['notify', 'settings'],
    ['notify', 'inbox'],
    // Ignoring mentions of everyone changes the counts the server sends.
    ['chat', 'channels'],
  ],
  'notification.created': [
    ['notify', 'notifications'],
    ['notify', 'inbox'],
  ],
  'notification.changed': [
    ['notify', 'notifications'],
    ['notify', 'inbox'],
  ],
  'notifications.read': [
    ['notify', 'notifications'],
    ['notify', 'inbox'],
  ],
  'owner_access.changed': [
    ['identity', 'owner-access-requests'],
    ['identity', 'api-keys'],
    ['identity', 'service-account-keys'],
  ],
  'passkey.removed': [
    ['identity', 'passkeys'],
    ['identity', 'sessions'],
  ],
  'preferences.changed': [['identity', 'preferences']],
  'proposals.changed': [['notify', 'proposals']],
  // Only the lists that show the person (holdingKey), and their profile.
  'profile.updated': [
    ['~holding', 'u1', 'identity', 'users'],
    ['~holding', 'u1', 'identity', 'directory'],
    ['~holding', 'u1', 'identity', 'me'],
    ['profiles', 'u1'],
    ['~holding', 'u1', 'assistant', 'list'],
    ['~holding', 'u1', 'invocations', 'agents'],
  ],
  'reaction.added': onTheMessage,
  'reaction.removed': onTheMessage,
  'reminder.due': [
    ['schedule', 'reminders'],
    ['schedule', 'summary'],
  ],
  'reminders.changed': [
    ['schedule', 'reminders'],
    ['schedule', 'summary'],
  ],
  'retention.updated': [['compliance']],
  // An admin's role shows everyone's agents.
  'role.changed': [
    ['identity', 'me'],
    ['identity', 'users'],
    ['invocations', 'agents'],
  ],
  'scanning.changed': [['integrations', 'scanning-settings']],
  'scheduled-messages.changed': [
    ['schedule', 'scheduled-messages'],
    ['schedule', 'summary'],
  ],
  'session.ended': [
    ['identity', 'sessions'],
    ['identity', 'me'],
  ],
  'share.changed': [['integrations', 'share', 'c1']],
  'sidebar.changed': [['chat', 'sidebar']],
  'sign_on.changed': [
    ['identity', 'signOn'],
    ['scim', 'connections'],
  ],
  'skill.updated': [
    ['skills', 'list'],
    ['skills', 'one', 's1'],
    ['notify', 'proposals'],
    ['assistant', 'capabilities'],
  ],
  'statistics.changed': [['workspace', 'statistics']],
  'thread.advanced': [['chat', 'positions']],
  'thread.followed': following,
  'thread.read': [
    ['chat', 'positions', 'thread', 'r1'],
    ['notify', 'inbox'],
  ],
  'thread.unfollowed': following,
  'workspace.updated': [['workspace']],
};

// Events no query refetches for, and why.
const without: Record<string, string> = {
  'account_notice.created':
    'for the server: the delivery worker mails the person their account notices',
  'invite_mail.queued': 'for the server: the delivery worker mails the invitation links',
  'availability.changed': 'for the server: the relay sends the whole state to who watches them',
  'status.changed': 'for the server: the relay sends the whole state to who watches them',
  'typing.started': 'the whole news; chat/presence/typing.ts keeps it',
  'document.caret': 'the whole news; the open document keeps it',
  'channel.private': 'the channel.updated beside it refetches',
  'account.disabled': 'its own topic, which nobody hears any more',
  'account.enabled': 'its own topic; its direct partners hear channels.changed',
  'guest.admitted': 'for the server; the member.added that follows updates',
  'event_rule.updated':
    'no page lists event rules since 0.5.0: they are workflows, which workflow.changed refetches',
  'webhooks.changed':
    'no page lists webhooks since 0.5.0: they are workflows, which workflow.changed refetches',
};

const event = (type: string): RealtimeEvent => ({
  type,
  channelId: 'c1',
  messageId: 'm1',
  userId: 'u1',
  threadRootId: 'r1',
  agentId: 'a1',
  answerId: 'x1',
  webhookId: 'w1',
  accountId: 'sa1',
  feedId: 'f1',
  ownerId: 'o1',
  skillId: 's1',
  attachmentId: 'at1',
  documentId: 'd1',
  dataSetId: 's1',
});

test('every event of the server has a row', () => {
  expect([...Object.keys(updates), ...Object.keys(without)].sort()).toEqual(
    [...serverEvents].sort(),
  );
});

test.each(Object.entries(updates))('%s refetches %j', (type, keys) => {
  expect(keysFor(event(type))).toEqual(keys);
});

test.each(Object.entries(without))('%s refetches no list: %s', (type) => {
  expect(keysFor(event(type))).toEqual([]);
});

test('a conversation nobody shows any more is stale in every feature that showed it', () => {
  // Not from the server: useTopic says it when the last page left.
  expect(keysFor({ type: 'channel.stale', channelId: 'c1' })).toEqual([
    ['chat', 'channel', 'c1'],
    ['chat', 'members', 'c1'],
    ['chat', 'posters', 'c1'],
    ['chat', 'messages', 'c1'],
    ['chat', 'files', 'c1'],
    ['chat', 'pins', 'c1'],
    ['chat', 'group-links', 'c1'],
    ['chat', 'replies'],
    ['chat', 'message'],
    ['memory', 'entries', 'c1'],
    ['documents', 'list', 'c1'],
    ['documents', 'ofChannel', 'c1'],
    ['documents', 'comments', 'c1'],
    ['datasets', 'list', 'c1'],
    ['datasets', 'one'],
    ['billing', 'keys'],
    ['assistant', 'models'],
    ['invocations', 'access', 'c1'],
    ['integrations', 'meeting-feeds', 'c1'],
    ['integrations', 'share', 'c1'],
    ['compliance', 'channel', 'c1'],
    ['encryption', 'group', 'c1'],
    ['encryption', 'opened', 'c1'],
  ]);
  expect(keysFor({ type: 'channel.stale' })).toEqual([]);
});

test('a conversation whose name, settings or members changed refreshes more than a new message does', () => {
  const advanced = { type: 'channel.advanced', channelId: 'c1', seq: 7 };
  // A message alone: the positions, and not the conversation itself.
  expect(keysFor({ ...advanced, lastMsgSeq: 7, lastMetaSeq: 3 })).toEqual([['chat', 'positions']]);
  // Who is in it, whose presence one sees, the channel browser, and the
  // pages that show its messages elsewhere.
  expect(keysFor({ ...advanced, lastMsgSeq: 5, lastMetaSeq: 7 })).toEqual([
    ['chat', 'positions'],
    ['chat', 'channel', 'c1'],
    ['chat', 'members', 'c1'],
    ['chat', 'presence'],
    ['chat', 'directory'],
    ['chat', 'saved'],
    ['chat', 'messages-by-id'],
    // Who waits to be taken into an encrypted channel's group.
    ['encryption', 'group', 'c1'],
  ]);
});

test('a conversation followed only now reads its newest messages, the open thread and itself again, and no more', () => {
  expect(keysFor({ type: 'channel.opened', channelId: 'c1' })).toEqual([
    ['chat', 'channel', 'c1'],
    ['chat', 'messages', 'c1', 'newest'],
    ['chat', 'replies'],
    // Whether the sealed documents this device keeps are still there.
    ['documents', 'gone', 'c1'],
  ]);
  expect(keysFor({ type: 'channel.opened' })).toEqual([]);
});
