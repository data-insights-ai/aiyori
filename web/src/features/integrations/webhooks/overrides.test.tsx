// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Outlet } from '@tanstack/react-router';

import { openRecord } from '../../../test/dialogs';
import { mockRealtime } from '../../../mocks/realtime';
import { SignedInTopics } from '../../../realtime/useTopic';
import { addMessage, me } from '../../chat/mocks/chatState';
import { channelDetailsPage, chatPages, engineering, renderChat } from '../../chat/testing';
import { integrations } from '../mocks/integrationState';

function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

const deployBot = () => integrations.webhooks.find((w) => w.name === 'Deploy bot');

test('the owner allows an incoming webhook a name and icon of its own', async () => {
  renderChat(`/channels/${engineering}/details/integrations`, [...chatPages, channelDetailsPage]);
  const hook = await openRecord('Deploy bot');
  const allow = hook.getByRole('switch', { name: /Allow a name and icon of its own/ });
  expect(allow).not.toBeChecked();
  await userEvent.click(allow);
  await waitFor(() => {
    expect(deployBot()?.allowOverrides).toBe(true);
  });
});

test('a message under a webhook’s own name shows it, its emoji and the App badge', async () => {
  renderChat(`/channels/${engineering}`, chatPages, WithTopics);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  act(() => {
    const m = addMessage(engineering, deployBot()?.accountId ?? '', 'The train left');
    m.persona = { name: 'Release train', emoji: '🚂' };
    mockRealtime.emit(`channel:${engineering}`, {
      type: 'message.posted',
      channelId: engineering,
      messageId: m.id,
    });
  });
  const item = await within(list).findByRole('article', { name: /^Release train at/ });
  expect(within(item).getByText('🚂')).toBeInTheDocument();
  expect(within(item).getByText('Workflow')).toBeInTheDocument();
});
