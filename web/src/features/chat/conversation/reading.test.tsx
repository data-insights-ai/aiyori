// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What arrives while the person looks elsewhere is not read: it alerts them
// and stays marked until they are back at the window.
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';

import { api } from '../../../api/client';
import { mockMessageFromBob } from '../mocks/fromBob';
import { server } from '../../../mocks/server';
import { engineering, general, releaseThread, renderChat } from '../testing';

/** The read positions sent from now on. */
function reads() {
  const sent: string[] = [];
  const note = ({ request }: { request: Request }) => {
    if (request.method === 'POST' && request.url.endsWith('/read'))
      sent.push(new URL(request.url).pathname);
  };
  server.events.on('request:start', note);
  onTestFinished(() => {
    server.events.removeListener('request:start', note);
  });
  return sent;
}

/** A call and its answer: a read sent when a message showed went before. */
const roundTrip = () => act(() => api.GET('/channels'));

/** The window behind others, or its tab in the background. */
function away(how: 'behind' | 'hidden') {
  const spy =
    how === 'behind'
      ? vi.spyOn(document, 'hasFocus').mockReturnValue(false)
      : vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
  act(() => {
    fireEvent.blur(window);
  });
  const back = () => {
    spy.mockRestore();
    act(() => {
      fireEvent.focus(window);
    });
  };
  onTestFinished(back);
  return back;
}

test.each(['behind', 'hidden'] as const)(
  'a message that comes while the window is %s is read once the person is back',
  async (how) => {
    const sent = reads();
    renderChat(`/channels/${general}`);
    const feed = await screen.findByRole('feed', { name: 'Messages' });
    await waitFor(() => {
      expect(sent).toHaveLength(1);
    });
    const back = away(how);
    mockMessageFromBob(general, 'are you there?');
    expect(await within(feed).findByText('are you there?')).toBeInTheDocument();
    await roundTrip();
    expect(sent).toHaveLength(1);
    back();
    await waitFor(() => {
      expect(sent).toHaveLength(2);
    });
  },
);

test('a reply that comes while the window is behind others is read once the person is back', async () => {
  const sent = reads();
  const ofThread = () => sent.filter((path) => path.includes(releaseThread));
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const replies = await screen.findByRole('feed', { name: 'Replies' });
  await waitFor(() => {
    expect(ofThread()).toHaveLength(1);
  });
  const back = away('behind');
  mockMessageFromBob(engineering, 'signed off', { threadRootId: releaseThread });
  expect(await within(replies).findByText('signed off')).toBeInTheDocument();
  await roundTrip();
  expect(ofThread()).toHaveLength(1);
  back();
  await waitFor(() => {
    expect(ofThread()).toHaveLength(2);
  });
});
