// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../../app/queryClient';
import { mockConnectionId, mockRealtime } from '../../../mocks/realtime';
import { server } from '../../../mocks/server';
import { connectionTopic } from '../../../realtime/contract';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockAway } from '../../notify/mocks/notify';
import { mockStateChanged, organizing } from '../mocks/organizing';
import { usePerson } from './peopleQueries';
import { maxWatched } from './watching';

interface Watch {
  connectionId: string;
  userIds: string[];
}

/** The watch lists the page names (watchPresence), in order. */
function watches() {
  const sent: Watch[] = [];
  const record = ({ request }: { request: Request }) => {
    if (!new URL(request.url).pathname.endsWith('/presence/watched')) return;
    void request
      .clone()
      .json()
      .then((body: Watch) => sent.push(body));
  };
  server.events.on('request:start', record);
  return {
    sent,
    stop: () => {
      server.events.removeListener('request:start', record);
    },
  };
}

/** A person as a row shows them. */
function Shown({ id }: { id: string }) {
  const p = usePerson(id);
  const said = [p?.state ?? 'unknown', p?.status?.text, p?.doNotDisturb ? 'dnd' : undefined];
  return <li data-testid={id}>{said.filter(Boolean).join(' ')}</li>;
}

function renderShown(ids: readonly string[]) {
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const list = (shown: readonly string[]) => (
    <ul>
      {shown.map((id) => (
        <Shown key={id} id={id} />
      ))}
    </ul>
  );
  const view = render(list(ids), { wrapper });
  return {
    show: (shown: readonly string[]) => {
      view.rerender(list(shown));
    },
  };
}

const someone = (i: number) => `00000000-0000-7000-8000-${String(i).padStart(12, '0')}`;

test('a page names whom it shows for its connection, at most the 200 shown last', async () => {
  const w = watches();
  const ids = Array.from({ length: 250 }, (_, i) => someone(i));
  const page = renderShown(ids.slice(0, 100));
  await waitFor(() => {
    expect(w.sent.at(-1)).toEqual({
      connectionId: mockConnectionId,
      userIds: ids.slice(0, 100).sort(),
    });
  });

  // 150 more come into view: the newest 200 are named, the first 50 shown drop out.
  page.show(ids);
  await waitFor(() => {
    expect(w.sent.at(-1)?.userIds).toEqual(ids.slice(50).sort());
  });
  expect(w.sent.every((s) => s.userIds.length <= maxWatched)).toBe(true);

  // Fewer shown names nobody new: nothing is asked.
  const asked = w.sent.length;
  page.show(ids.slice(100));
  await act(async () => {
    await Promise.resolve();
  });
  expect(w.sent).toHaveLength(asked);

  // A new connection knows nobody: the list is named for it.
  act(() => {
    mockRealtime.emit(connectionTopic, { type: 'connection.opened', connectionId: 'second' });
  });
  await waitFor(() => {
    expect(w.sent.at(-1)).toEqual({ connectionId: 'second', userIds: ids.slice(100).sort() });
  });
  w.stop();
});

test('the connection tells the page how the people it watches stand, whole', async () => {
  const [, bob, carla, devika] = mockAccounts();
  if (!bob || !carla || !devika) throw new Error('no demo people');
  renderShown([bob.id, devika.id]);
  // The demo: bob is online and on holiday, devika offline.
  await waitFor(() => {
    expect(screen.getByTestId(bob.id)).toHaveTextContent(/^online On holiday$/);
  });
  expect(organizing.watched.has(devika.id)).toBe(true);

  organizing.presence.set(bob.id, 'away');
  act(() => {
    mockStateChanged(bob.id);
  });
  await waitFor(() => {
    expect(screen.getByTestId(bob.id)).toHaveTextContent(/^away On holiday$/);
  });
  act(() => {
    mockAway(devika.id, true);
  });
  await waitFor(() => {
    expect(screen.getByTestId(devika.id)).toHaveTextContent(/dnd$/);
  });
  // Carla is shown nowhere: a change of hers is not sent.
  const emitted = vi.spyOn(mockRealtime, 'emit');
  mockStateChanged(carla.id);
  expect(emitted).not.toHaveBeenCalled();
  emitted.mockRestore();
});
