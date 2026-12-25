// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { keysFor } from './events';

test('each event makes exactly its queries stale', () => {
  const c = 'c1';
  expect(keysFor({ type: 'role.changed', userId: 'u1' })).toEqual([
    ['identity', 'me'],
    ['identity', 'users'],
    ['invocations', 'agents'],
  ]);
  expect(keysFor({ type: 'passkey.removed', userId: 'u1' })).toEqual([
    ['identity', 'passkeys'],
    ['identity', 'sessions'],
  ]);
  expect(keysFor({ type: 'preferences.changed', userId: 'u1' })).toEqual([
    ['identity', 'preferences'],
  ]);
  expect(keysFor({ type: 'sidebar.changed' })).toEqual([['chat', 'sidebar']]);
  // A renamed person refetches the lists of the directory, the
  // administration and, as an assistant, the assistants only where they
  // show them (holdingKey), and their profile. A new one is in no list
  // yet: every list refetches, and it counts in the statistics too.
  expect(keysFor({ type: 'profile.updated', userId: 'u1' })).toEqual([
    ['~holding', 'u1', 'identity', 'users'],
    ['~holding', 'u1', 'identity', 'directory'],
    ['~holding', 'u1', 'identity', 'me'],
    ['profiles', 'u1'],
    ['~holding', 'u1', 'assistant', 'list'],
    ['~holding', 'u1', 'invocations', 'agents'],
  ]);
  // An agent's runtime: the lists that show it, and its entry; without
  // the agent, nothing.
  expect(keysFor({ type: 'agent_runtime.changed', userId: 'a1' })).toEqual([
    ['~holding', 'a1', 'identity', 'users'],
    ['~holding', 'a1', 'identity', 'my-service-accounts'],
    ['~holding', 'a1', 'identity', 'directory'],
    ['profiles', 'a1'],
    ['~holding', 'a1', 'invocations', 'agents'],
  ]);
  expect(keysFor({ type: 'agent_runtime.changed' })).toEqual([]);
  const person = [
    ['identity', 'users'],
    ['identity', 'directory'],
    ['identity', 'me'],
    ['profiles', 'u1'],
    ['assistant', 'list'],
  ];
  expect(keysFor({ type: 'account.created', userId: 'u1' })).toEqual([
    ...person,
    ['invocations', 'agents'],
    ['workspace', 'statistics'],
  ]);
  expect(keysFor({ type: 'group.updated', groupId: 'g1' })).toEqual([['groups']]);
  expect(keysFor({ type: 'proposals.changed', proposalId: 'x' })).toEqual([
    ['notify', 'proposals'],
  ]);
  // A new message in the channel refetches only the newest page.
  expect(keysFor({ type: 'message.posted', channelId: c, messageId: 'm1' })).toEqual([
    ['chat', 'messages', c, 'newest'],
    ['chat', 'files', c],
    ['chat', 'positions'],
    ['chat', 'message', 'm1'],
  ]);
  expect(
    keysFor({ type: 'message.posted', channelId: c, messageId: 'r1', threadRootId: 'm1' }),
  ).toEqual([
    ['chat', 'messages', c],
    ['chat', 'files', c],
    ['chat', 'positions'],
    ['chat', 'message', 'r1'],
    ['chat', 'replies', 'm1', 'newest'],
    ['chat', 'message', 'm1'],
    ['documents', 'comments', c, 'sealed'],
  ]);
  // An edit changes no unread count, so the costly list stays; it may
  // change a pin, a saved message, a reminder of it or a search's results.
  const editedMessage = [
    ['chat', 'messages', c],
    ['chat', 'files', c],
    ['chat', 'pins', c],
    ['chat', 'saved'],
    ['chat', 'messages-by-id'],
    ['chat', 'search'],
  ];
  // The digest written from the message goes with the edit.
  expect(keysFor({ type: 'message.edited', channelId: c })).toEqual([
    ...editedMessage,
    ['workflows', 'digest', c],
  ]);
  // A link preview that came or went refetches the message as an edit
  // does; its text, and so the digest, stays.
  expect(keysFor({ type: 'message.previewed', channelId: c })).toEqual(editedMessage);
  expect(keysFor({ type: 'message.deleted', channelId: c })).toEqual([
    ['chat', 'messages', c],
    ['chat', 'files', c],
    ['chat', 'positions'],
    ['chat', 'pins', c],
    ['chat', 'saved'],
    ['chat', 'messages-by-id'],
    ['chat', 'search'],
    ['workflows', 'digest', c],
    ['search', 'workspace'],
  ]);
  // A change of a channel or its members leaves a system message.
  expect(keysFor({ type: 'channel.updated', channelId: c })).toEqual([
    ['chat', 'channel', c],
    ['chat', 'positions', c],
    ['chat', 'directory'],
    ['chat', 'messages', c, 'newest'],
    ['chat', 'posters', c],
  ]);
  expect(keysFor({ type: 'channel.private', channelId: c })).toEqual([]);
  expect(keysFor({ type: 'member.removed', channelId: c })).toEqual([
    ['chat', 'channel', c],
    ['chat', 'members', c],
    ['chat', 'presence'],
    ['chat', 'directory'],
    ['chat', 'messages', c, 'newest'],
    ['encryption', 'group', c],
  ]);
  expect(keysFor({ type: 'message.pinned', channelId: c, messageId: 'm1' })).toEqual([
    ['chat', 'pins', c],
  ]);
  // A save changes how its message shows wherever it is listed.
  expect(keysFor({ type: 'message.saved', channelId: c, messageId: 'm1' })).toEqual([
    ['chat', 'saved'],
    ['chat', 'replies'],
    ['chat', 'messages', c],
    ['chat', 'pins', c],
    ['chat', 'message', 'm1'],
  ]);
  expect(keysFor({ type: 'message.unsaved', messageId: 'm1' })).toContainEqual([
    'chat',
    'messages',
  ]);
  expect(keysFor({ type: 'typing.started', channelId: c, userId: 'u1' })).toEqual([]);
  // Naming no conversation, the list itself changed: it loads whole.
  expect(keysFor({ type: 'channels.changed' })).toEqual([
    ['chat', 'channels'],
    ['chat', 'directory'],
  ]);
  expect(keysFor({ type: 'channel.read', channelId: c })).toEqual([['chat', 'positions', c]]);
  expect(keysFor({ type: 'notification.created', notificationId: 'n1' })).toEqual([
    ['notify', 'notifications'],
    ['notify', 'inbox'],
  ]);
  expect(keysFor({ type: 'notification-settings.changed' })).toEqual([
    ['notify', 'settings'],
    ['notify', 'inbox'],
    ['chat', 'channels'],
  ]);
  expect(keysFor({ type: 'availability.changed', userId: 'u1' })).toEqual([]);
  expect(
    keysFor({ type: 'answer.updated', channelId: c, messageId: 'r1', threadRootId: 'm1' }),
  ).toEqual([
    ['chat', 'message', 'r1'],
    ['chat', 'replies', 'm1'],
  ]);
  expect(keysFor({ type: 'drafts.changed', channelId: c })).toEqual([
    ['schedule', 'drafts'],
    ['schedule', 'summary'],
  ]);
  expect(keysFor({ type: 'scheduled-messages.changed', scheduledMessageId: 's1' })).toEqual([
    ['schedule', 'scheduled-messages'],
    ['schedule', 'summary'],
  ]);
  expect(keysFor({ type: 'reminder.due', reminderId: 'r1' })).toEqual([
    ['schedule', 'reminders'],
    ['schedule', 'summary'],
  ]);
  expect(keysFor({ type: 'agent-tasks.changed', agentTaskId: 't1' })).toEqual([
    ['schedule', 'assistant-tasks'],
  ]);
  expect(keysFor({ type: 'mention.added', channelId: c, messageId: 'm1' })).toEqual([
    ['chat', 'positions', c],
  ]);
  // A reaction is no message: no unread count changes.
  expect(
    keysFor({ type: 'reaction.added', channelId: c, messageId: 'r1', threadRootId: 'm1' }),
  ).toEqual([
    ['chat', 'messages', c],
    ['chat', 'message', 'r1'],
    ['chat', 'replies', 'm1'],
    ['chat', 'threads'],
  ]);
  expect(keysFor({ type: 'reaction.removed', channelId: c })).toEqual([]);
  // An answer to a form, its sender's change or a poll's closing changes
  // how it shows for everyone.
  for (const type of ['interaction.answered', 'interaction.updated', 'poll.closed'])
    expect(keysFor({ type, channelId: c, messageId: 'f1', userId: 'u1' })).toEqual([
      ['chat', 'messages', c],
      ['chat', 'message', 'f1'],
      ['chat', 'threads'],
    ]);
  expect(keysFor({ type: 'thread.read', threadRootId: 'm1' })).toEqual([
    ['chat', 'positions', 'thread', 'm1'],
    ['notify', 'inbox'],
  ]);
  for (const type of ['message.acknowledged', 'message.unacknowledged'])
    expect(keysFor({ type, channelId: c, messageId: 'm1', userId: 'u1' })).toEqual([
      ['chat', 'messages', c],
      ['chat', 'message', 'm1'],
      ['chat', 'threads'],
    ]);
  for (const type of ['thread.followed', 'thread.unfollowed'])
    expect(keysFor({ type, channelId: c, threadRootId: 'm1' })).toEqual([
      ['chat', 'positions', 'thread', 'm1'],
      ['chat', 'message', 'm1'],
      ['chat', 'messages', c],
    ]);
  expect(keysFor({ type: 'share.changed', channelId: c })).toEqual([['integrations', 'share', c]]);
  // A workflow's change leaves the channel's limits; one without a
  // workflow is a change of the limits. The admins' overview hears of it
  // by its own event (workflow_overview.changed).
  expect(keysFor({ type: 'workflow.changed', channelId: c, workflowId: 'wf1' })).toEqual([
    ['workflows', 'channel', c],
    ['workflows', 'workflow', 'wf1'],
    ['workflows', 'digest', c],
  ]);
  expect(keysFor({ type: 'delivery.updated', channelId: c, webhookId: 'w1' })).toEqual([
    ['integrations', 'deliveries', 'w1'],
  ]);
  // A command that came or went may take a channel's workflow's command.
  expect(keysFor({ type: 'commands.changed' })).toEqual([
    ['integrations', 'commands'],
    ['workflows', 'channel'],
    ['workflows', 'workflow'],
  ]);
  // GIF search on or off changes the composer's menu too.
  expect(keysFor({ type: 'gifs.changed' })).toEqual([
    ['integrations', 'gif-settings'],
    ['integrations', 'commands'],
  ]);
  // How dictation works changes every composer's microphone.
  expect(keysFor({ type: 'dictation.changed' })).toEqual([['integrations', 'dictation-settings']]);
  // An upload no message holds yet: only its record, which the composer reads.
  expect(keysFor({ type: 'attachment.scanned', channelId: 'c1', attachmentId: 'at1' })).toEqual([
    ['files', 'attachment', 'at1'],
  ]);
  expect(keysFor({ type: 'emoji.changed' })).toEqual([['chat', 'emoji']]);
  const missed = keysFor({ type: 'resync' });
  for (const feature of [
    'identity',
    'chat',
    'notify',
    'integrations',
    'invocations',
    'workspace',
    'schedule',
    'memory',
    'workflows',
    'datasets',
  ])
    expect(missed).toContainEqual([feature]);
  // An open document brings its text up to date itself.
  expect(missed).toContainEqual(['documents', 'list']);
  expect(missed).toContainEqual(['documents', 'gone']);
  expect(missed).not.toContainEqual(['documents']);
  expect(missed).not.toContainEqual(['documents', 'text']);
  expect(keysFor({ type: 'something.new' })).toEqual([]);
});

test('retention events make the periods and an emptied channel stale', () => {
  expect(keysFor({ type: 'retention.updated' })).toEqual([['compliance']]);
  expect(keysFor({ type: 'channel.retention_updated', channelId: 'c1' })).toEqual([
    ['compliance', 'channel', 'c1'],
  ]);
  const expired = keysFor({ type: 'messages.expired', channelId: 'c1' });
  expect(expired).toContainEqual(['chat', 'messages', 'c1']);
  expect(expired).toContainEqual(['chat', 'replies']);
  expect(expired).toContainEqual(['notify', 'inbox']);
  expect(keysFor({ type: 'messages.imported', channelId: 'c1' })).toEqual(expired);
  expect(keysFor({ type: 'import.updated' })).toEqual([['imports']]);
});

test('a changed skill makes the lists, the skill, what waits for the person and what assistants can do stale, a changed AI key the keys and the models', () => {
  expect(keysFor({ type: 'skill.updated', skillId: 's1' })).toEqual([
    ['skills', 'list'],
    ['skills', 'one', 's1'],
    ['notify', 'proposals'],
    ['assistant', 'capabilities'],
  ]);
  expect(keysFor({ type: 'ai_key.updated', keyId: 'k1' })).toEqual([
    ['billing', 'keys'],
    ['assistant', 'models'],
  ]);
});

test('a connector event makes its lists stale, the skills its import or deletion changed, what assistants can do, and what the person reads at Google', () => {
  expect(keysFor({ type: 'connector_server.updated', serverId: 's1' })).toEqual([
    ['connectors'],
    ['skills'],
    ['assistant', 'capabilities'],
    ['integrations', 'google-reads'],
  ]);
  expect(keysFor({ type: 'connector.updated', connectorId: 'c1' })).toEqual([
    ['connectors', 'list'],
    ['skills', 'list'],
    ['assistant', 'capabilities'],
  ]);
  expect(keysFor({ type: 'connector_connection.updated', connectionId: 'n1' })).toEqual([
    ['connectors', 'connections'],
    ['assistant', 'capabilities'],
    ['integrations', 'google-reads'],
  ]);
});

test('a channel’s record and a person’s notes make only their lists stale, the record also a search', () => {
  expect(keysFor({ type: 'channel-entries.changed', channelId: 'c1', entryId: 'e1' })).toEqual([
    ['memory', 'entries', 'c1'],
    ['chat', 'search'],
  ]);
  expect(keysFor({ type: 'agent-notes.changed', agentId: 'a1', noteId: 'n1' })).toEqual([
    ['memory', 'notes', 'a1'],
  ]);
});

test('a rating makes only the rater’s rating stale, the owner’s results only that assistant’s; an evaluation and a set only their lists', () => {
  expect(keysFor({ type: 'answer.rated', answerId: 'm1', ownerId: 'a1' })).toEqual([
    ['assistant', 'ratings', 'm1'],
  ]);
  expect(keysFor({ type: 'agent_results.updated', agentId: 'a1' })).toEqual([
    ['assistant', 'versions', 'a1'],
  ]);
  expect(keysFor({ type: 'evaluation.updated', evaluationId: 'e1', ownerId: 'a1' })).toEqual([
    ['assistant', 'evaluations', 'a1'],
  ]);
  expect(keysFor({ type: 'evaluation_set.updated', setId: 's1', ownerId: 'a1' })).toEqual([
    ['assistant', 'evaluation-sets', 'a1'],
  ]);
});
