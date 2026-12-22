// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { meetings } from '../mocks/meetings';
import { channelDetailsPage, chatPages, engineering, renderChat } from '../../chat/testing';
import { openRecord } from '../../../test/dialogs';
import { MeetingApps as MeetingToolsAdminPage } from '../apps';
import { MeetingCallbackPage } from './MeetingCallback';

// Meeting transcripts on the mocks (src/features/meetings/mocks/meetings.ts), signed in as
// Ada, an admin: Zoom is set up and no channel is connected yet.

function renderAt(path: string) {
  // The callback page reads the meeting tool's answer from the address.
  window.history.replaceState({}, '', path);
  renderChat(path, [
    ...chatPages,
    channelDetailsPage,
    { path: '/admin/meeting-tools', component: MeetingToolsAdminPage },
    { path: '/meetings/callback', component: MeetingCallbackPage },
  ]);
}

/** The panel its heading names. */
const panel = async (name: string) => within(await screen.findByRole('region', { name }));

/** Starts connecting #engineering to Zoom and returns where Zoom sends the
 * browser back. */
async function signInAtZoom() {
  resetIdentityMock(true);
  const started = await api.POST('/meeting-feeds/sign-in', {
    body: { channelId: engineering, tool: 'zoom' },
  });
  const back = new URL(started.data?.url ?? '');
  return `${back.pathname}${back.search}`;
}

/** Connects #engineering to Zoom as Ada and returns the feed. */
async function connectedFeed() {
  const back = new URL(`http://x${await signInAtZoom()}`);
  await api.POST('/meeting-feeds/sign-in/finish', {
    body: {
      state: back.searchParams.get('state') ?? '',
      code: 'c',
      iss: back.searchParams.get('iss') ?? '',
    },
  });
  const [feed] = meetings.feeds;
  if (!feed) throw new Error('no feed');
  return feed;
}

test('connecting a channel asks for the tool, the summarizing assistant and a meeting in a side dialog', async () => {
  renderAt(`/channels/${engineering}/details/meetings`);
  const feeds = await panel('Meeting transcripts');
  expect(await feeds.findByText('No meeting tool connected')).toBeInTheDocument();
  await userEvent.click(feeds.getByRole('button', { name: 'Connect a meeting tool' }));
  const dialog = await screen.findByRole('dialog', { name: 'Connect a meeting tool' });
  expect(within(dialog).getByLabelText('Meeting tool')).toHaveValue('zoom');
  expect(within(dialog).getByLabelText('Agent that summarizes')).toHaveValue('');
  expect(within(dialog).getByLabelText(/^Meeting ID/)).toHaveValue('');
  expect(within(dialog).getByRole('button', { name: 'Sign in and connect' })).toBeEnabled();
});

test('coming back from Zoom connects the channel once, and an imported meeting is logged with its transcript', async () => {
  renderAt(await signInAtZoom());
  expect(await screen.findByText('The channel is connected to Zoom.')).toBeInTheDocument();
  // The code does not stay in the address.
  expect(window.location.search).toBe('');
  expect(meetings.feeds).toHaveLength(1);

  await userEvent.click(screen.getByRole('link', { name: 'Back to the channel’s meetings' }));
  const feeds = await panel('Meeting transcripts');
  expect(await feeds.findByText('Every meeting')).toBeInTheDocument();
  await userEvent.click(await feeds.findByRole('button', { name: 'Import a meeting' }));
  const dialog = await screen.findByRole('dialog', { name: 'Import a meeting' });
  await userEvent.type(within(dialog).getByLabelText(/^Meeting ID/), '85746352411');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Import' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Import a meeting' })).not.toBeInTheDocument();
  });

  await userEvent.click(feeds.getByText('Imports of Zoom'));
  const log = await feeds.findByRole('list', { name: 'Imports of Zoom' });
  expect(await within(log).findByText('imported')).toBeInTheDocument();
  expect(within(log).getByRole('link', { name: 'Meeting 85746352411' })).toBeInTheDocument();
});

test("the callback passes the tool's issuer on, and a load without an answer sends nothing", async () => {
  const back = new URL(`http://x${await signInAtZoom()}`);
  const finish = vi.spyOn(api, 'POST');
  renderAt(`${back.pathname}${back.search}`);
  expect(await screen.findByText('The channel is connected to Zoom.')).toBeInTheDocument();
  expect(finish).toHaveBeenCalledWith('/meeting-feeds/sign-in/finish', {
    body: { state: back.searchParams.get('state'), code: 'mock', iss: 'https://zoom.us' },
  });
  cleanup();

  finish.mockClear();
  renderAt('/meetings/callback');
  expect(
    await screen.findByText(
      'There is nothing to finish here. A channel’s meeting transcripts are in its details under Meetings.',
    ),
  ).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Go to the channels' })).toHaveAttribute(
    'href',
    '/channels',
  );
  expect(finish).not.toHaveBeenCalled();
  finish.mockRestore();
});

test("an answer without the tool's issuer connects nothing", async () => {
  const back = new URL(`http://x${await signInAtZoom()}`);
  back.searchParams.delete('iss');
  renderAt(`${back.pathname}${back.search}`);
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The sign-in at the meeting tool failed or expired. Start it again.',
  );
  expect(meetings.feeds).toHaveLength(0);
});

test('an answer the sign-in does not know is refused with the reason', async () => {
  renderAt('/meetings/callback?state=forged&code=x');
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The sign-in at the meeting tool failed or expired. Start it again.',
  );
  expect(meetings.feeds).toHaveLength(0);
});

test('an admin sets up Zoom in a side dialog and cannot remove it while a channel is connected', async () => {
  await connectedFeed();
  renderAt('/admin/meeting-tools');
  // The status stands at the row's end, not on a line under it.
  const [ready] = await screen.findAllByText('Set up');
  expect(ready?.closest('.di-record-head')).toHaveTextContent('Zoom');
  const tools = await openRecord('Zoom');
  expect(tools.getByText('Set up')).toBeInTheDocument();
  await userEvent.click(tools.getByRole('button', { name: 'Change Zoom' }));
  const dialog = tools;
  const clientId = dialog.getByLabelText('Client ID');
  await userEvent.clear(clientId);
  await userEvent.type(clientId, 'new-client');
  await userEvent.type(dialog.getByLabelText('Client secret'), 's1');
  await userEvent.type(dialog.getByLabelText('Webhook secret token'), 's2');
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  expect(await tools.findByText('new-client')).toBeInTheDocument();
  expect(meetings.apps.get('zoom')?.clientId).toBe('new-client');

  await userEvent.click(tools.getByRole('button', { name: 'Remove Zoom' }));
  const confirm = await screen.findByRole('dialog', { name: 'Remove Zoom' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Remove' }));
  expect(
    await tools.findByText('Zoom cannot be removed while a channel is connected to it.'),
  ).toBeInTheDocument();
  expect(meetings.apps.has('zoom')).toBe(true);
});

test('a feed someone else connected offers no import, and widening it is refused with the reason', async () => {
  const feed = await connectedFeed();
  meetings.feeds = [
    { ...feed, connectedBy: '0193a5d0-0000-7000-c000-0000000000ff', meetingId: '111' },
  ];
  renderAt(`/channels/${engineering}/details/meetings`);
  const feeds = await panel('Meeting transcripts');
  expect(await feeds.findByText('Only meeting 111')).toBeInTheDocument();
  await userEvent.click(feeds.getByRole('button', { name: 'Change Zoom' }));
  const dialog = await screen.findByRole('dialog', { name: 'Change the meeting feed' });
  await userEvent.clear(within(dialog).getByLabelText(/^Meeting ID/));
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'Only the person who connected the meeting tool chooses its agent or widens its meetings.',
  );
  // By now the signed-in person is known: the feed is not theirs to import into.
  expect(feeds.queryByRole('button', { name: 'Import a meeting' })).not.toBeInTheDocument();
});

test('a feed whose sign-in Zoom refused asks to connect the channel again', async () => {
  const feed = await connectedFeed();
  meetings.feeds = [{ ...feed, refusedAt: new Date().toISOString() }];
  renderAt(`/channels/${engineering}/details/meetings`);
  const feeds = await panel('Meeting transcripts');
  expect(await feeds.findByText('Connect again')).toBeInTheDocument();
  expect(
    feeds.getByText(
      'Zoom refused to renew the sign-in, so no transcripts arrive. Disconnect Zoom and connect the channel again.',
    ),
  ).toBeInTheDocument();
});
