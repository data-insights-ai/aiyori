// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { mockCreateExternal, serviceAccounts } from '../../identity/mocks/apiKeys';
import { mockAccounts } from '../../identity/mocks/identity';
import { envelopes, researchAgent } from '../mocks/agents';
import { AgentEnvelopeSection } from './AgentEnvelopeSection';

const choices = () => screen.findByRole('group', { name: 'Who may ask it where it is no member' });

test("an admin lets nobody ask the organization's agent where it is no member, and everyone again", async () => {
  renderPage(() => <AgentEnvelopeSection account={researchAgent} set />);
  const group = await choices();
  const everyone = within(group).getByRole('radio', { name: /Everyone/ });
  await waitFor(() => {
    expect(everyone).toBeChecked();
  });
  expect(within(group).queryByRole('radio', { name: /Only me/ })).not.toBeInTheDocument();
  await userEvent.click(within(group).getByRole('radio', { name: /Nobody/ }));
  await waitFor(() => {
    expect(envelopes.has(researchAgent.id)).toBe(false);
  });
  await userEvent.click(everyone);
  await waitFor(() => {
    expect(envelopes.get(researchAgent.id)?.askers).toBe('everyone');
  });
  // Its own log, empty so far.
  await userEvent.click(screen.getByRole('button', { name: 'Invocations of Research agent' }));
  expect(await screen.findByText('No invocations yet')).toBeInTheDocument();
});

test("a person keeps their agent to themselves or lets their conversations' members ask it", async () => {
  const [me] = mockAccounts();
  if (!me) throw new Error('no mock accounts');
  const made = mockCreateExternal(me, {
    owner: 'me',
    runtime: 'external',
    displayName: 'My agent',
  });
  if (!('id' in made)) throw new Error(made.detail);
  const mine = { ...made, askable: false };
  renderPage(() => <AgentEnvelopeSection account={mine} set />);
  // Rendering reset the mock's accounts; the agent stays among them.
  serviceAccounts().push(made);
  const group = await choices();
  const nobody = within(group).getByRole('radio', { name: /Nobody/ });
  await waitFor(() => {
    expect(nobody).toBeChecked();
  });
  expect(within(group).queryByRole('radio', { name: /Everyone/ })).not.toBeInTheDocument();
  const onlyMe = within(group).getByRole('radio', {
    name: /Only me/,
    description: 'Only you can ask it, in conversations you are a member of.',
  });
  await userEvent.click(onlyMe);
  await waitFor(() => {
    expect(onlyMe).toBeChecked();
  });
  expect(envelopes.get(mine.id)?.askers).toBe('owner');
  // Opted in without a webhook, it says it is asked once it has one.
  expect(
    await screen.findByText('Opted in. It is asked once it has a webhook.'),
  ).toBeInTheDocument();
  await userEvent.click(within(group).getByRole('radio', { name: /Members of my conversations/ }));
  await waitFor(() => {
    expect(envelopes.get(mine.id)?.askers).toBe('members');
  });
});

test('who may not change the account sees the choice, fixed', async () => {
  renderPage(() => <AgentEnvelopeSection account={researchAgent} set={false} />);
  for (const radio of within(await choices()).getAllByRole('radio')) expect(radio).toBeDisabled();
});
