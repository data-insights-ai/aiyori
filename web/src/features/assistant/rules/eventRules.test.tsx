// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { openNew, openRecord } from '../../../test/dialogs';
import { engineering } from '../../chat/testing';
import { EventRuleMark } from './EventRuleMark';
import { EventRules } from './EventRules';

function renderRules(manage: boolean) {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <EventRules channelId={engineering} manage={manage} />
      <EventRuleMark channelId={engineering} ruleId="gone" />
    </QueryClientProvider>,
  );
}

test('an owner adds an event rule for a member assistant, pauses, resumes and removes it', async () => {
  renderRules(true);
  expect(await screen.findByText('No event rules')).toBeInTheDocument();
  const form = await openNew('Add event rule');
  await userEvent.type(form.getByLabelText('Name'), 'Alerts');
  await userEvent.selectOptions(
    form.getByLabelText('Assistant'),
    await form.findByRole('option', { name: 'Release Helper' }),
  );
  await userEvent.type(form.getByLabelText('Words'), 'alert, sev1');
  await userEvent.type(form.getByLabelText('What the assistant does'), 'Summarize the alert.');
  await userEvent.click(form.getByRole('button', { name: 'Add event rule' }));
  const row = (await screen.findByRole('heading', { name: 'Alerts' })).closest('.di-record');
  expect(row).toHaveTextContent(/A message matches.*by Release Helper.*words alert, sev1/);
  const rule = await openRecord('Alerts');
  await userEvent.click(rule.getByRole('button', { name: 'Pause Alerts' }));
  expect(await rule.findByText('Paused')).toBeInTheDocument();
  await userEvent.click(await rule.findByRole('button', { name: 'Resume Alerts' }));
  expect(await rule.findByRole('button', { name: 'Pause Alerts' })).toBeInTheDocument();
  await userEvent.click(rule.getByRole('button', { name: 'Remove Alerts' }));
  expect(await screen.findByText('No event rules')).toBeInTheDocument();
  expect(screen.getByText('Started by an event rule that was removed since')).toBeInTheDocument();
});

test('the mark of an answer says nothing until the rules are loaded', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <EventRuleMark channelId={engineering} ruleId="gone" />
    </QueryClientProvider>,
  );
  expect(screen.queryByText(/Started by/)).not.toBeInTheDocument();
  expect(
    await screen.findByText('Started by an event rule that was removed since'),
  ).toBeInTheDocument();
});

test('a follow-up rule asks how long it waits instead of an instruction', async () => {
  renderRules(true);
  const form = await openNew('Add event rule');
  await userEvent.selectOptions(form.getByLabelText('When'), 'question');
  expect(form.queryByLabelText('What the assistant does')).not.toBeInTheDocument();
  expect(form.getByText(/Only that person is reminded, once/)).toBeInTheDocument();
  expect(form.getByLabelText('After hours')).toHaveValue(24);
});

test('a reader without the right to manage sees the rules but cannot add one', async () => {
  renderRules(false);
  expect(await screen.findByText('No event rules')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add event rule' })).not.toBeInTheDocument();
});
