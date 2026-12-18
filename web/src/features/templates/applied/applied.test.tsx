// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { useTopic } from '../../../realtime/useTopic';
import { openRecord } from '../../../test/dialogs';
import { me } from '../../chat/mocks/chatState';
import { general, renderPage } from '../../chat/testing';
import { TemplatesPage } from '../TemplatesPage';

// The applied templates on the mocks, signed in as Ada: the standup
// applied in #general with a new assistant of hers, opened from its row
// and removed, with and without keeping the assistant.

function MyTopic() {
  useTopic(`user:${me()}`);
  return null;
}

async function applyStandup() {
  const { error } = await api.POST('/applied-assistant-templates', {
    body: {
      templateId: 'daily-standup',
      templateVersion: 1,
      values: { channel: general, questions: 'What blocks you?' },
      assistant: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    },
  });
  expect(error).toBeUndefined();
}

async function openApplied() {
  await applyStandup();
  renderPage(TemplatesPage, <MyTopic />);
  const list = await screen.findByRole('region', { name: 'Applied templates' });
  return openRecord('Daily standup', list);
}

async function confirmRemoval(record: { getByRole: typeof screen.getByRole }) {
  await userEvent.click(record.getByRole('button', { name: 'Remove' }));
  const question = await screen.findByRole('dialog', { name: /Remove the applied template/ });
  await userEvent.click(within(question).getByRole('button', { name: 'Remove' }));
}

test('removing asks first, turns off the assistant it created and says what became of each part', async () => {
  const record = await openApplied();
  expect(record.getByText(/turns off the assistant it created/)).toBeInTheDocument();
  await confirmRemoval(record);
  expect(
    await record.findByText('The template is removed. Here is what became of each part.'),
  ).toBeInTheDocument();
  expect(record.getByText('Turned off')).toBeInTheDocument();
  expect(record.getAllByText('Removed')).toHaveLength(2);
  expect(record.queryByRole('button', { name: 'Remove' })).not.toBeInTheDocument();
  // The list refetched on applied-assistant-template.changed.
  const list = screen.getByRole('region', { name: 'Applied templates' });
  await waitFor(() => {
    expect(within(list).queryByRole('button', { name: /Daily standup/ })).not.toBeInTheDocument();
  });
  expect(within(list).getByText('No applied templates yet')).toBeInTheDocument();
});

test('the assistant the template created can be kept on', async () => {
  const record = await openApplied();
  await userEvent.click(
    record.getByRole('checkbox', { name: 'Keep the assistant it created turned on' }),
  );
  expect(record.queryByText(/turns off the assistant it created/)).not.toBeInTheDocument();
  await confirmRemoval(record);
  expect(await record.findByText('Kept')).toBeInTheDocument();
  expect(record.queryByText('Turned off')).not.toBeInTheDocument();
});
