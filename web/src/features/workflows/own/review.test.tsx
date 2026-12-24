// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';

import { api } from '../../../api/client';
import { useTopic } from '../../../realtime/useTopic';
import { me } from '../../chat/mocks/chatState';
import { chatPages, general, renderChat } from '../../chat/testing';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { seedWorkflows } from '../mocks/seed';
import { resetWorkflowsMock } from '../mocks/workflowState';

// Ada's recurring task, copied paused for her to check it, on the mocks.

// MyTopic follows Ada's topic, where her Waiting for you list hears of a change.
function MyTopic() {
  useTopic(`user:${me()}`);
  return null;
}

function seedReview() {
  const { workflows, runs } = seedWorkflows();
  resetWorkflowsMock(workflows, runs);
  const report = workflows.find((w) => w.name === 'Plan my week');
  if (!report) throw new Error('no copy for review seeded');
  return report;
}

test('a copied task waits in Waiting for you until its person deletes it', async () => {
  const report = seedReview();
  renderChat(`/channels/${general}`, chatPages, () => (
    <>
      <MyTopic />
      <WaitingForYou />
    </>
  ));
  const item = await screen.findByRole('region', {
    name: 'Plan my week waits for you to check it',
  });
  // Decided at the workflow: the item leads there and decides nothing.
  expect(within(item).queryByRole('button')).not.toBeInTheDocument();
  expect(within(item).getByRole('link', { name: 'Open the workflow to check it' })).toHaveAttribute(
    'href',
    `/settings/workflows?workflow=${report.id}`,
  );
  await act(async () => {
    await api.DELETE('/workflows/{workflowId}', { params: { path: { workflowId: report.id } } });
  });
  // The delete's own event may remove the item before act returns.
  await waitFor(() => {
    expect(item).not.toBeInTheDocument();
  });
});
