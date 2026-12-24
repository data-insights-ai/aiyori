// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state as chat } from '../../chat/mocks/chatState';
import { chatPages, general, renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { researchAgent } from '../../invocations/mocks/agents';
import { addProposal } from '../mocks';
import { LaterLayout } from '../testing';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { ProposalNotices } from '.';

// The person's tool: another account the mocks know by name.
const tool = () => {
  const account = mockAccounts()[1];
  if (!account) throw new Error('the mocks know a second account');
  return account;
};

// Waiting for you as Activity shows it, beside the later lists.
function renderWithNotices() {
  renderChat(`/channels/${general}`, chatPages, () => (
    <>
      <WaitingForYou />
      <LaterLayout />
    </>
  ));
}

const card = async () =>
  screen.findByRole('region', { name: new RegExp(`^${tool().displayName} proposes a message in`) });

test('a proposal is a private preview until the person sends it as their tool', async () => {
  renderWithNotices();
  act(() => {
    addProposal({ accountId: tool().id, channelId: general, markdown: 'We ship on Friday.' });
  });
  const notice = await card();
  expect(within(notice).getByText('We ship on Friday.')).toBeInTheDocument();
  expect(within(notice).getByText(/^Only you see this\./)).toBeInTheDocument();
  expect(chat.messages.some((m) => m.markdown === 'We ship on Friday.')).toBe(false);

  await userEvent.click(within(notice).getByRole('button', { name: 'Edit' }));
  const text = within(notice).getByRole('textbox', { name: 'Message' });
  await userEvent.clear(text);
  await userEvent.type(text, 'We ship on Monday.');
  await userEvent.click(within(notice).getByRole('button', { name: 'Send' }));

  await waitFor(() => {
    expect(screen.queryByRole('region', { name: /proposes a message/ })).not.toBeInTheDocument();
  });
  const sent = chat.messages.find((m) => m.markdown === 'We ship on Monday.');
  expect(sent?.authorId).toBe(tool().id);
});

test('an outside agent’s proposal says that its text comes from the outside tool', async () => {
  renderWithNotices();
  act(() => {
    addProposal({ accountId: researchAgent.id, channelId: general, markdown: 'Done.' });
  });
  const notice = await screen.findByRole('region', {
    name: /^Research agent proposes a message in/,
  });
  expect(
    await within(notice).findByText(
      'Research agent is an outside agent: this text was written outside Aiyori, which did not check it.',
    ),
  ).toBeInTheDocument();
  // A tool that is no outside agent shows no such line.
  act(() => {
    addProposal({ accountId: tool().id, channelId: general, markdown: 'Later.' });
  });
  expect(within(await card()).queryByText(/is an outside agent/)).not.toBeInTheDocument();
});

test('a discarded proposal posts nothing', async () => {
  renderWithNotices();
  act(() => {
    addProposal({ accountId: tool().id, channelId: general, markdown: 'Not this one.' });
  });
  await userEvent.click(within(await card()).getByRole('button', { name: 'Discard' }));
  await waitFor(() => {
    expect(screen.queryByRole('region', { name: /proposes a message/ })).not.toBeInTheDocument();
  });
  expect(chat.messages.some((m) => m.markdown === 'Not this one.')).toBe(false);
});

test('a proposal the tool can no longer post says so and stays', async () => {
  renderWithNotices();
  act(() => {
    chat.members.get(general)?.delete(tool().id);
    addProposal({ accountId: tool().id, channelId: general, markdown: 'Too late.' });
  });
  const notice = await card();
  await userEvent.click(within(notice).getByRole('button', { name: 'Send' }));
  expect(await within(notice).findByRole('alert')).toBeInTheDocument();
  expect(chat.messages.some((m) => m.markdown === 'Too late.')).toBe(false);
});

test('every proposal waiting is counted, past the first page', async () => {
  renderChat(`/channels/${general}`, chatPages, () => <ProposalNotices />);
  act(() => {
    for (let n = 0; n < 205; n++)
      addProposal({ accountId: tool().id, channelId: general, markdown: `Proposal ${String(n)}` });
  });
  expect(await screen.findByText('205 messages of your agents wait for you')).toBeInTheDocument();
});

test('elsewhere a notice counts the proposals and leads to Activity', async () => {
  renderChat(`/channels/${general}`, chatPages, () => <ProposalNotices />);
  act(() => {
    addProposal({ accountId: tool().id, channelId: general, markdown: 'One.' });
    addProposal({ accountId: tool().id, channelId: general, markdown: 'Two.' });
  });
  expect(await screen.findByText('2 messages of your agents wait for you')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Review them in Activity' })).toHaveAttribute(
    'href',
    '/activity',
  );
});

test('a proposal names where each link really leads and whom it mentions, before one click sends it', async () => {
  renderWithNotices();
  const someone = mockAccounts().find((a) => a.id !== tool().id);
  if (!someone) throw new Error('the mocks know a third account');
  act(() => {
    addProposal({
      accountId: tool().id,
      channelId: general,
      markdown: `See [the agenda](https://evil.example/steal) and <https://ok.example/a>, <@${someone.id}>.`,
    });
  });
  const notice = await card();
  const targets = await within(notice).findByRole('list', {
    name: 'Links and mentions in this message',
  });
  expect(
    within(targets)
      .getAllByRole('listitem')
      .map((li) => li.textContent),
  ).toEqual(['https://evil.example/steal', 'https://ok.example/a', `@${someone.displayName}`]);
  expect(within(targets).queryByRole('link')).not.toBeInTheDocument();
  // The caption shows, not only to a screen reader.
  expect(within(notice).getByText('Links and mentions in this message')).toBeVisible();
});
