// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { chooseFilter } from '../../../test/filters';
import { renderPage } from '../../chat/testing';

import { openNew, openRecord } from '../../../test/dialogs';
import { MyAiBillingPage, OrganizationAiBillingPage } from './BillingPage';

test('an admin adds an organization key, which shows only its last four characters', async () => {
  renderPage(OrganizationAiBillingPage);
  expect(await screen.findByText('No AI providers yet')).toBeInTheDocument();
  let form = await openNew('Add AI provider');
  await userEvent.type(form.getByLabelText('API key'), 'sk-ant-unit-secret-4321');
  await userEvent.type(form.getByLabelText('Limit per person in US dollars'), '5');
  await userEvent.click(form.getByRole('button', { name: 'Add AI provider' }));
  const key = await openRecord('anthropic, key ending in 4321');
  expect(key.getByText('$5.00')).toBeInTheDocument();
  expect(screen.queryByText(/sk-ant-unit-secret/)).not.toBeInTheDocument();
  await userEvent.click(key.getByRole('button', { name: 'Close' }));

  // A second key of the same provider is refused.
  form = await openNew('Add AI provider');
  expect(form.getByLabelText('API key')).toHaveValue('');
  await userEvent.type(form.getByLabelText('API key'), 'sk-ant-other-0000');
  await userEvent.click(form.getByRole('button', { name: 'Add AI provider' }));
  expect(await form.findByText(/This AI provider is added already/)).toBeInTheDocument();
});

test("an admin changes a key's limits in place", async () => {
  renderPage(OrganizationAiBillingPage);
  const form = await openNew('Add AI provider');
  await userEvent.type(form.getByLabelText('API key'), 'sk-ant-unit-secret-4321');
  await userEvent.click(form.getByRole('button', { name: 'Add AI provider' }));
  const key = await openRecord('anthropic, key ending in 4321');
  await userEvent.click(key.getByRole('button', { name: 'Change the limits' }));
  await userEvent.type(key.getByLabelText('Monthly limit in US dollars'), '40');
  await userEvent.click(key.getByRole('button', { name: 'Save the limits' }));
  expect(await key.findByText('$40.00')).toBeInTheDocument();
});

test('an admin changes the policy and reads usage by person', async () => {
  renderPage(OrganizationAiBillingPage);
  const policy = await screen.findByRole('region', { name: 'Who pays' });
  await userEvent.click(await within(policy).findByRole('button', { name: 'Edit' }));
  await userEvent.selectOptions(
    within(policy).getByLabelText('Billing policy'),
    'channel_and_user',
  );
  expect(within(policy).getByText(/There is no fallback/)).toBeInTheDocument();
  await userEvent.click(within(policy).getByRole('button', { name: 'Save the policy' }));
  await waitFor(() => {
    expect(within(policy).queryByLabelText('Billing policy')).not.toBeInTheDocument();
  });
  expect(within(policy).getByText(/There is no fallback/)).toBeInTheDocument();
  const usage = screen.getByRole('region', { name: 'Usage' });
  expect(await within(usage).findByRole('cell', { name: 'Ada Admin' })).toBeInTheDocument();
  // By channel, the evaluations' runs, which have no channel, are a row of their own.
  await chooseFilter('Show by', 'Conversation');
  expect(
    await within(usage).findByRole('cell', { name: 'Comparisons of assistants' }),
  ).toBeInTheDocument();
});

test('a person reads the policy and keeps keys of their own', async () => {
  renderPage(MyAiBillingPage);
  expect(
    await screen.findByText(/The organization's AI providers pay every answer/),
  ).toBeInTheDocument();
  const form = await openNew('Add AI provider');
  await userEvent.selectOptions(form.getByLabelText('Provider'), 'openai');
  await userEvent.type(form.getByLabelText('API key'), 'sk-openai-unit-5555');
  await userEvent.click(form.getByRole('button', { name: 'Add AI provider' }));
  const key = await openRecord('openai, key ending in 5555');
  await userEvent.click(key.getByRole('button', { name: 'Remove openai, key ending in 5555' }));
  expect(await screen.findByText('No AI providers yet')).toBeInTheDocument();
});

test('an admin gives one person a limit, found by name or address', async () => {
  renderPage(OrganizationAiBillingPage);
  await userEvent.click(await screen.findByRole('tab', { name: "People's" }));
  const form = await openNew('Set a limit');
  const person = form.getByRole('combobox', { name: 'Person' });
  await userEvent.type(person, 'bob@');
  await userEvent.click(await screen.findByRole('option', { name: 'Bob <bob@example.org>' }));
  expect(person).toHaveValue('Bob <bob@example.org>');
  await userEvent.type(form.getByLabelText('Monthly limit in US dollars'), '3');
  await userEvent.click(form.getByRole('button', { name: 'Set the limit' }));
  expect(await screen.findByRole('heading', { name: /^Bob: \$3\.00 a month/ })).toBeInTheDocument();
});

test('an admin sets the embedding model of the workspace search with Edit', async () => {
  renderPage(OrganizationAiBillingPage);
  const search = await screen.findByRole('region', { name: 'Workspace search' });
  expect(await within(search).findByText(/finds by words alone/)).toBeInTheDocument();
  await userEvent.click(within(search).getByRole('button', { name: 'Change the model' }));
  await userEvent.selectOptions(
    await within(search).findByLabelText('Embedding model'),
    'openai/text-embedding-3-small',
  );
  await userEvent.click(within(search).getByRole('button', { name: 'Save the model' }));
  expect(
    await within(search).findByText('Finds by meaning with Text Embedding 3 Small (openai).'),
  ).toBeInTheDocument();
});
