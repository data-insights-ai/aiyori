// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { openRecord } from '../../../test/dialogs';
import { me, state as chat } from '../../chat/mocks/chatState';
import { channelDetailsPage, chatPages, engineering, renderChat } from '../../chat/testing';
import { mockMeAs } from '../../identity/mocks/identity';
import { integrations } from '../mocks/integrationState';

const hook = (name: string) => integrations.webhooks.find((w) => w.name === name);

/** Opens the webhook's settings for editing, as role. */
async function editSettings(name: string, role: 'admin' | 'member' = 'admin') {
  renderChat(`/channels/${engineering}/details/integrations`, [...chatPages, channelDetailsPage]);
  // renderChat signs Ada in as an admin; the role changes before the
  // page asks who is signed in.
  mockMeAs(role);
  const dialog = await openRecord(name);
  await userEvent.click(dialog.getByRole('button', { name: 'Edit' }));
  return dialog;
}

/** With the token field gone, Save stores the change and no token. */
async function savesWithoutToken(dialog: Awaited<ReturnType<typeof editSettings>>, name: string) {
  expect(dialog.queryByLabelText(/Bearer token/)).toBeNull();
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(dialog.queryByRole('button', { name: 'Save' })).toBeNull();
  });
  expect(hook(name)?.bearerTokenSet).toBe(false);
}

test('a token typed for an action URL that is cleared again is not sent', async () => {
  const dialog = await editSettings('Deploy bot');
  await userEvent.type(dialog.getByLabelText('Action URL (optional)'), 'https://bot.example.org/a');
  await userEvent.type(dialog.getByLabelText(/Bearer token/), 'routine-key');
  await userEvent.clear(dialog.getByLabelText('Action URL (optional)'));
  await savesWithoutToken(dialog, 'Deploy bot');
  expect(dialog.queryByRole('alert')).toBeNull();
});

test('an owner’s token for an admin’s webhook is not sent once the URL is back', async () => {
  const ci = hook('CI');
  if (!ci) throw new Error('no CI webhook');
  ci.privileged = true;
  // Ada owns #engineering here, as a member: she manages its webhooks.
  const channel = chat.channels.find((c) => c.id === engineering);
  if (!channel) throw new Error('no #engineering');
  channel.createdBy = me();
  const dialog = await editSettings('CI', 'member');
  expect(dialog.queryByLabelText(/Bearer token/)).toBeNull();
  const url = dialog.getByLabelText('URL');
  await userEvent.clear(url);
  await userEvent.type(url, 'https://ci2.example.org/aiyori');
  await userEvent.type(dialog.getByLabelText(/Bearer token/), 'routine-key');
  await userEvent.clear(url);
  await userEvent.type(url, 'https://ci.example.org/aiyori');
  await savesWithoutToken(dialog, 'CI');
});
