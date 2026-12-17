// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, engineering, renderChat } from '../chat/testing';
import { state } from '../chat/mocks/chatState';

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
  await userEvent.click(within(entry).getByRole('button', { name: `Confirm: ${question}` }));
  const questions = screen.getByRole('region', { name: 'Open questions' });
  expect(await within(questions).findByText(question)).toBeInTheDocument();
});

test('in the channel, an entry by automation shows under its message with its actions', async () => {
  renderChat(`/channels/${engineering}`);
  const undo = await screen.findByRole('button', { name: `Undo: ${decision}` });
  expect(screen.getByText(/by Workflow: Daily standup/)).toBeInTheDocument();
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
