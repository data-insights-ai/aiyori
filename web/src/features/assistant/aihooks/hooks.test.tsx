// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';

import { api } from '../../../api/client';
import { server } from '../../../mocks/server';
import { resetPreferencesMock } from '../../people/mocks/preferences';
import { renderPage } from '../../chat/testing';

import { openNew, openRecord } from '../../../test/dialogs';
import type { AssistantHook } from './hookQueries';
import { MyAgentRulesPage, OrganizationAgentRulesPage } from '../agentrules';

/** Adds the rule "No reactions", which denies the tool react. */
async function denyReactions() {
  const form = await openNew('New rule');
  await userEvent.type(form.getByLabelText('Name'), 'No reactions');
  await userEvent.type(form.getByLabelText('Tools'), 'react');
  await userEvent.click(form.getByRole('button', { name: 'Add rule' }));
}

test('an admin denies a tool for the organization and removes the rule again', async () => {
  renderPage(OrganizationAgentRulesPage);
  expect(await screen.findByText('No rules yet')).toBeInTheDocument();
  await denyReactions();
  const rule = await openRecord('No reactions');
  expect(rule.getByText('react', { selector: 'dd' })).toBeInTheDocument();
  await userEvent.click(rule.getByRole('button', { name: 'Remove No reactions' }));
  expect(await screen.findByText('No rules yet')).toBeInTheDocument();
});

test('a person redacts a pattern from the results in their own conversations', async () => {
  renderPage(MyAgentRulesPage);
  const form = await openNew('New rule');
  await userEvent.type(form.getByLabelText('Name'), 'IBAN');
  await userEvent.selectOptions(form.getByLabelText('What it does'), 'redact');
  expect(form.getByText(/replaced with \[redacted\]/)).toBeInTheDocument();
  await userEvent.type(form.getByLabelText('Pattern'), 'DE\\d{{20}');
  await userEvent.click(form.getByRole('button', { name: 'Add rule' }));
  expect(await screen.findByRole('heading', { name: 'IBAN' })).toBeInTheDocument();
  expect(screen.getByText(/pattern DE\\d\{20\}/)).toBeInTheDocument();
});

test('the organization lets named tools run without asking, payments included', async () => {
  renderPage(OrganizationAgentRulesPage);
  const form = await openNew('New rule');
  await userEvent.type(form.getByLabelText('Name'), 'Shop unasked');
  await userEvent.selectOptions(form.getByLabelText('What it does'), 'trust');
  expect(form.getByText(/run without asking the person first/)).toBeInTheDocument();
  await userEvent.type(form.getByLabelText('Tools'), 'use_browser');
  await userEvent.click(form.getByLabelText('paying'));
  await userEvent.click(form.getByRole('button', { name: 'Add rule' }));
  expect(await screen.findByRole('heading', { name: 'Shop unasked' })).toBeInTheDocument();
  expect(screen.getByText('For a whole tool')).toBeInTheDocument();
  expect(screen.getByText('paying')).toBeInTheDocument();
});

test('a person allows always from a confirmation, not here', async () => {
  renderPage(MyAgentRulesPage);
  const form = await openNew('New rule');
  expect(form.queryByRole('option', { name: 'Run without asking' })).not.toBeInTheDocument();
});

test('a rule that lets tools run without asking names them', async () => {
  renderPage(OrganizationAgentRulesPage);
  const form = await openNew('New rule');
  await userEvent.type(form.getByLabelText('Name'), 'Everything unasked');
  await userEvent.selectOptions(form.getByLabelText('What it does'), 'trust');
  await userEvent.type(form.getByLabelText('Tools'), '*');
  await userEvent.click(form.getByRole('button', { name: 'Add rule' }));
  expect(await form.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Everything unasked' })).not.toBeInTheDocument();
});

test('an admin turns off allowing every outbound tool and keeps mail inside', async () => {
  renderPage(OrganizationAgentRulesPage);
  // A value of the panel reads as the others do.
  expect(await screen.findByText('Never')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Edit' }));
  await userEvent.click(
    screen.getByLabelText('People may allow every tool that sends out (30 days)'),
  );
  await userEvent.click(screen.getByLabelText('Mail without asking only to our domains'));
  await userEvent.type(screen.getByLabelText('Our domains'), 'example.com');
  await userEvent.selectOptions(screen.getByLabelText('Browser'), 'ask');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('example.com')).toBeInTheDocument();
  expect(screen.getByText('Always ask')).toBeInTheDocument();
});

test('a rule’s end shows in the person’s language and time zone', async () => {
  await api.PATCH('/me/profile', { body: { timeZone: 'Asia/Tokyo' } });
  resetPreferencesMock({ language: 'de' });
  const hook: AssistantHook = {
    id: '0193a5d0-0000-7000-b000-000000000001',
    scope: 'person',
    name: 'Bis März',
    action: 'deny',
    type: 'validation',
    phase: 'request',
    events: ['tools/call'],
    tools: ['react'],
    targets: [],
    priority: 100,
    mode: 'active',
    // 1 March in UTC, already 2 March in Tokyo.
    expiresAt: '2026-03-01T20:00:00Z',
    createdBy: '0193a5d0-0000-7000-b000-000000000002',
    createdAt: '2026-01-01T00:00:00Z',
  };
  server.use(http.get('*/api/v1/assistant-hooks', () => HttpResponse.json({ items: [hook] })));
  renderPage(MyAgentRulesPage);
  expect(await screen.findByText(/bis 02\.03\.2026/)).toBeInTheDocument();
});
