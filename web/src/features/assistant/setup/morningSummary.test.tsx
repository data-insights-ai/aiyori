// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { general } from '../../chat/testing';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { current as workflowsMock } from '../../workflows/mocks/workflowState';
import { MorningSummary } from './MorningSummary';

const researchAid = '0193a5d0-0000-7000-8000-0000000000e2';

test('a person sets up the offered morning summary of their new assistant, of a channel', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <MorningSummary agentId={researchAid} name="Research Aid" />
    </QueryClientProvider>,
  );
  expect(
    screen.getByRole('region', { name: 'A morning summary from Research Aid' }),
  ).toBeInTheDocument();
  expect(screen.getByText(/Research Aid can write you a summary on weekdays/)).toBeInTheDocument();
  await userEvent.clear(screen.getByLabelText('At'));
  await userEvent.type(screen.getByLabelText('At'), '07:30');
  await userEvent.type(screen.getByRole('combobox', { name: 'Of channel (optional)' }), 'gen');
  await userEvent.click(await screen.findByRole('option', { name: /#general/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Set up the morning summary' }));
  expect(
    await screen.findByText('The morning summary comes on weekdays at 07:30.'),
  ).toBeInTheDocument();
  // A workflow of the person's own: on weekdays, the agent answers in
  // their direct conversation with it, reading #general as them.
  const made = workflowsMock().workflows.find(
    (w) => w.name === 'Morning summary from Research Aid',
  );
  expect(made?.scope).toBe('person');
  expect(made?.definition.trigger).toMatchObject({ kind: 'schedule', times: ['07:30'] });
  expect(made?.definition.steps[0]).toMatchObject({
    kind: 'agent',
    agentId: researchAid,
    reads: general,
  });
});
