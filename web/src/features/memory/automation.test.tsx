// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import type { components } from '../../api/schema.gen';
import { server } from '../../mocks/server';
import { mockAccounts } from '../identity/mocks/identity';
import { mockAutomationEntries } from './mocks/memory';
import { channelDetailsPage, chatPages, engineering, renderChat } from '../chat/testing';
import { state } from '../chat/mocks/chatState';

type Channel = components['schemas']['Channel'];

// What automation wrote in #engineering's record on the mocks, a channel
// that acts (ADR 0038): the daily standup's decision from the deploy
// bot's message is in effect and not confirmed; the release helper's
// question for Ada from Devika's message waits, since a URL in it came
// only from the deploy bot's message and a tool's result.

const decision = 'v0.4 is on staging.';
const question = 'Are the v0.4 release notes final?';
const url = 'https://example.org/releases/v0.4';
const startsWith = (text: string) => (name: string) => name.startsWith(text);

async function openRecord() {
  renderChat(`/channels/${engineering}/details`, [...chatPages, channelDetailsPage]);
  await userEvent.click(await screen.findByRole('link', { name: 'Record' }));
  return {
    proposed: await screen.findByRole('region', { name: 'Proposed' }),
    decisions: screen.getByRole('region', { name: 'Decisions' }),
  };
}

/** Opens the workflow's decision from its row in the record. */
async function openDecision() {
  const { decisions } = await openRecord();
  await userEvent.click(
    await within(decisions).findByRole('button', { name: startsWith(decision) }),
  );
  return screen.findByRole('dialog', { name: decision });
}

test('an entry in effect by a workflow says so in the record, and a person undoes it', async () => {
  const { decisions } = await openRecord();
  const row = await within(decisions).findByRole('button', { name: startsWith(decision) });
  expect(within(decisions).getByText('by Workflow: Daily standup')).toBeInTheDocument();
  expect(within(decisions).getByText('Not confirmed yet')).toBeInTheDocument();
  await userEvent.click(row);
  const entry = await screen.findByRole('dialog', { name: decision });
  await userEvent.click(within(entry).getByRole('button', { name: 'Undo' }));
  await waitFor(() => {
    expect(within(decisions).queryByText(decision)).not.toBeInTheDocument();
  });
});

test('a proposal from foreign input names where its URL came from, and a person accepts it', async () => {
  const { proposed } = await openRecord();
  const row = await within(proposed).findByRole('button', { name: startsWith(question) });
  expect(
    within(proposed).getByText(/for Ada Admin, by assistant Release Helper/),
  ).toBeInTheDocument();
  await userEvent.click(row);
  const entry = await screen.findByRole('dialog', { name: question });
  const why = within(within(entry).getByRole('region', { name: 'Why it waits' }));
  expect(why.getByText(url)).toBeInTheDocument();
  const deployed = state.messages.find((m) => m.markdown.startsWith('**Deployed**'));
  expect(why.getByRole('link', { name: 'a message in this channel' })).toHaveAttribute(
    'href',
    `/messages/${deployed?.id ?? ''}`,
  );
  expect(why.getByText(/a tool’s result/)).toBeInTheDocument();
  // A message of another channel is named by its kind alone, not linked.
  expect(why.getByText(/a message elsewhere/)).toBeInTheDocument();
  expect(why.getAllByRole('link')).toHaveLength(1);
  await userEvent.click(within(entry).getByRole('button', { name: `Accept: ${question}` }));
  const questions = screen.getByRole('region', { name: 'Open questions' });
  expect(await within(questions).findByText(question)).toBeInTheDocument();
});

/** Changes #engineering as the test needs it, until the returned
 * function restores it; Ada stays its member. */
function engineeringAs(change: Partial<Channel>, adaRole?: 'member'): () => void {
  const channel = state.channels.find((c) => c.id === engineering);
  const [ada, bob] = mockAccounts();
  if (!channel || !ada || !bob) throw new Error('no seed');
  const before = { ...channel };
  Object.assign(channel, { createdBy: bob.id, ...change });
  if (adaRole) ada.role = adaRole;
  return () => {
    Object.assign(channel, before);
    ada.role = 'admin';
  };
}

test.each([
  ['a reader of an announcement channel', { postingMode: 'announcement' as const }],
  ['a member of an archived channel', { archived: true }],
])('%s sees automation’s entries but cannot act on them', async (_, change) => {
  const restore = engineeringAs(change, 'member');
  try {
    renderChat(`/channels/${engineering}`);
    expect(await screen.findByText(decision)).toBeInTheDocument();
    expect(screen.getByText(question)).toBeInTheDocument();
    for (const name of [`Undo: ${decision}`, `Accept: ${question}`, `Reject: ${question}`])
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
  } finally {
    restore();
  }
});

test('the record of a channel one may not post in offers no action on an entry', async () => {
  const restore = engineeringAs({ postingMode: 'announcement' }, 'member');
  try {
    const entry = await openDecision();
    for (const name of ['Undo', 'Edit', /^Confirm/])
      expect(within(entry).queryByRole('button', { name })).not.toBeInTheDocument();
  } finally {
    restore();
  }
});

// ADR 0038: a person accepts a proposal; confirming marks an entry that is
// in effect already.
test('a proposal is accepted, and an entry automation put in effect is confirmed', async () => {
  const { proposed, decisions } = await openRecord();
  expect(
    await within(proposed).findByRole('button', { name: `Accept: ${question}` }),
  ).toBeInTheDocument();
  expect(
    within(proposed).queryByRole('button', { name: `Confirm: ${question}` }),
  ).not.toBeInTheDocument();
  await userEvent.click(
    await within(decisions).findByRole('button', { name: startsWith(decision) }),
  );
  const entry = await screen.findByRole('dialog', { name: decision });
  expect(within(entry).getByRole('button', { name: `Confirm: ${decision}` })).toBeInTheDocument();
  expect(
    within(entry).queryByRole('button', { name: `Accept: ${decision}` }),
  ).not.toBeInTheDocument();
});

test('every action of an entry is a touch-sized target', async () => {
  const entry = await openDecision();
  const actions = [
    ...['Undo', 'Edit'].map((name) => within(entry).getByRole('button', { name })),
    within(entry).getByRole('button', { name: `Confirm: ${decision}` }),
    within(entry).getByRole('link', { name: 'Go to message' }),
  ];
  // record.css makes .entry-action 44 px on a phone (frontend.md, Touch).
  for (const action of actions) expect(action).toHaveClass('entry-action');
});

// The channel reads only automation's listing, never the whole record nor
// one message's entries.
test('older messages page the channel’s automation entries further back, never one request a message', async () => {
  // 205 newer entries from the newest message push the seeded ones to a
  // second page.
  const newest = state.messages
    .filter((m) => m.channelId === engineering && !m.threadRootId)
    .at(-1);
  mockAutomationEntries(engineering, newest?.id ?? '', 205);
  const listed: URLSearchParams[] = [];
  const hear = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (url.pathname.endsWith(`/channels/${engineering}/entries`)) listed.push(url.searchParams);
  };
  server.events.on('request:start', hear);
  try {
    renderChat(`/channels/${engineering}`);
    expect(await screen.findByRole('button', { name: `Undo: ${decision}` })).toBeInTheDocument();
    expect(listed.some((q) => q.has('cursor'))).toBe(true);
    for (const q of listed) {
      expect(q.get('by')).toBe('automation');
      expect(q.get('order')).toBe('newest');
      expect(q.has('messageId')).toBe(false);
    }
  } finally {
    server.events.removeListener('request:start', hear);
  }
});

test('the record pages through a channel with more than one page of entries', async () => {
  const message = state.messages.find((m) => m.channelId === engineering);
  const entries = Array.from({ length: 205 }, (_, i) => ({
    kind: 'decision' as const,
    text: `Decision ${String(i + 1)}`,
    messageId: message?.id ?? '',
  }));
  await api.POST('/channels/{channelId}/entries', {
    params: { path: { channelId: engineering } },
    body: { entries },
  });
  const { proposed } = await openRecord();
  expect(await within(proposed).findByText('Decision 205')).toBeInTheDocument();
});

test('in the channel, an entry by automation shows under its message with its actions', async () => {
  renderChat(`/channels/${engineering}`);
  const undo = await screen.findByRole('button', { name: `Undo: ${decision}` });
  expect(await screen.findByText(/by Workflow: Daily standup/)).toBeInTheDocument();
  expect(screen.getByText(url)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: `Reject: ${question}` }));
  await waitFor(() => {
    expect(screen.queryByText(question)).not.toBeInTheDocument();
  });
  await userEvent.click(undo);
  await waitFor(() => {
    expect(screen.queryByText(decision)).not.toBeInTheDocument();
  });
});
