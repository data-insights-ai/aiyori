// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import { state as chat } from '../chat/mocks/chatState';
import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { chatPages, fieldText, general, send, renderChat } from '../chat/testing';
import { LaterLayout, composer, laterPages } from '../scheduledmessages/testing';

const renderLater = (path: string) => {
  renderChat(path, [...chatPages, ...laterPages], LaterLayout);
};
import { draftTiming } from './useSavedDraft';

const design = () => chat.channels.find((c) => c.name === 'design')?.id ?? '';
const drafts = async () => (await api.GET('/drafts')).data?.items ?? [];

/** Saves the draft at every change, not only as the composer goes (the
 * tests' pause, test/setup.ts), until the test ends. */
function saveAtOnce() {
  draftTiming.delay = 0;
  onTestFinished(() => {
    draftTiming.delay = 60_000;
  });
}

test('the composer brings back the draft and keeps what is typed', async () => {
  saveAtOnce();
  renderLater(`/channels/${design()}`);
  const box = await composer();
  await waitFor(() => {
    expect(fieldText(box)).toBe('Feedback on the sidebar: ');
  });
  await userEvent.type(box, 'it moves to Monday');
  await waitFor(async () => {
    expect((await drafts())[0]?.snippet).toBe('Feedback on the sidebar: it moves to Monday');
  });
  await userEvent.type(box, '{Enter}');
  await waitFor(async () => {
    expect(await drafts()).toEqual([]);
  });
});

test('drafts are listed with their place', async () => {
  renderLater('/drafts');
  expect(await screen.findByText('#design')).toBeInTheDocument();
  expect(screen.getByRole('heading', { name: 'Feedback on the sidebar:' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Delete' }));
  await userEvent.click(
    within(await screen.findByRole('dialog')).getByRole('button', { name: 'Delete' }),
  );
  expect(await screen.findByText('No drafts')).toBeInTheDocument();
});

test('a draft cleared before its pause is not saved when the composer goes', async () => {
  renderLater(`/channels/${general}`);
  const box = await composer();
  await send(box, '/remind me to stretch in 5 min');
  expect(await screen.findByText(/^Reminder set for/)).toBeInTheDocument();
  cleanup();
  expect(await drafts()).toHaveLength(1);
});

test('a draft still pending when the page goes away is saved', async () => {
  renderLater(`/channels/${general}`);
  await userEvent.click(await composer());
  await userEvent.paste('before closing the tab');
  window.dispatchEvent(new Event('pagehide'));
  await waitFor(async () => {
    expect((await drafts()).map((d) => d.snippet)).toContain('before closing the tab');
  });
});

interface PutInit {
  keepalive?: boolean;
  body: { markdown: string };
}

test('a draft too large for keepalive is saved as the page is hidden', async () => {
  const put = vi.spyOn(api, 'PUT');
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
  onTestFinished(() => {
    put.mockRestore();
    visibility.mockRestore();
  });
  renderLater(`/channels/${general}`);
  await userEvent.click(await composer());
  // 35,000 two-byte characters: 70 KB, more than keepalive carries.
  await userEvent.paste('ü'.repeat(35_000));
  document.dispatchEvent(new Event('visibilitychange'));
  window.dispatchEvent(new Event('pagehide'));
  await waitFor(async () => {
    expect((await drafts()).map((d) => d.snippet.slice(0, 3))).toContain('üüü');
  });
  // PUT's overloads leave its calls untyped; the page names whom it
  // shows with a PUT too (watchPresence), which is no draft.
  const calls = put.mock.calls as unknown as [string, PutInit][];
  const sent = calls
    .filter(([path]) => path === '/drafts')
    .map(([, init]) => ({
      keepalive: init.keepalive ?? false,
      length: init.body.markdown.length,
    }));
  expect(sent).toEqual([{ keepalive: false, length: 35_000 }]);
});

test('draft saves go one at a time, the newest text last', async () => {
  saveAtOnce();
  const arrived: string[] = [];
  let open = 0;
  let most = 0;
  let release: () => void = () => undefined;
  const first = new Promise<void>((resolve) => {
    release = resolve;
  });
  server.use(
    http.put('/drafts', async ({ request, response }) => {
      const body = await request.json();
      arrived.push(body.markdown);
      open++;
      most = Math.max(most, open);
      if (arrived.length === 1) await first;
      open--;
      return response(204).empty();
    }),
  );
  renderLater(`/channels/${general}`);
  const box = await composer();
  await userEvent.type(box, 'a');
  await waitFor(() => {
    expect(arrived).toEqual(['a']);
  });
  await userEvent.type(box, 'bc');
  release();
  // Whether "ab" goes out between them depends on when the editor hands
  // over the "c"; one save at a time and the newest last is the promise.
  await waitFor(() => {
    expect(arrived.at(-1)).toBe('abc');
  });
  expect(arrived[0]).toBe('a');
  expect(most).toBe(1);
});
