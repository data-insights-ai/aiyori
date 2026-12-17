// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { researchAgent } from '../mocks/agents';
import { turnOverAndBack } from '../testing';
import { AgentEnvelopeSection } from './AgentEnvelopeSection';

test('an owner opts the agent out of mention without membership and in again', async () => {
  renderPage(() => <AgentEnvelopeSection account={researchAgent} set />);
  const toggle = await screen.findByRole('switch', {
    name: /People may ask this agent where it is no member/,
  });
  await waitFor(() => {
    expect(toggle).toHaveAttribute('aria-checked', 'true');
  });
  await turnOverAndBack(toggle, true);
  // Its own log, empty so far.
  await userEvent.click(screen.getByRole('button', { name: 'Invocations of Research agent' }));
  expect(await screen.findByText('No invocations yet')).toBeInTheDocument();
});

test('who may not change the account sees the opt-in, fixed', async () => {
  renderPage(() => <AgentEnvelopeSection account={researchAgent} set={false} />);
  expect(
    await screen.findByRole('switch', { name: /People may ask this agent where it is no member/ }),
  ).toBeDisabled();
});

test('a provisioning connection is never an agent', () => {
  renderPage(() => (
    <AgentEnvelopeSection
      account={{
        ...researchAgent,
        scimConnection: { providerId: researchAgent.id, providerName: 'Okta' },
      }}
      set
    />
  ));
  expect(screen.queryByRole('switch')).not.toBeInTheDocument();
});
