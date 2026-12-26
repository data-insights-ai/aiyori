// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page's side of end-to-end encryption on the mock server: setting up
// keys shows the recovery code once, and an encrypted channel's composer
// waits until this device may write, saying why.
import { QueryClientProvider } from '@tanstack/react-query';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HttpResponse, delay, http as mswHttp } from 'msw';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../app/queryClient';
import { problem } from '../../mocks/problem';
import { server } from '../../mocks/server';
import { authorRights } from '../chat/actions';
import { state } from '../chat/mocks/chatState';
import { general, renderChat } from '../chat/testing';
import { MessageAttachments } from '../files/AttachmentList';
import { prfCeremonies } from '../identity';
import { resetIdentityMock } from '../identity/mocks/identity';
import { apiServer, engineRequestTimeout } from './apiServer';
import { EncryptionTab } from './channel/EncryptionTab';
import { SealedGate } from './channel/SealedGate';
import { Conflict, Engine } from './crypto';
import { MemoryStore } from './crypto/store';
import { prfOf } from './crypto/testing';
import { forgetEngines } from './engineClient';
import { EncryptionSettings } from './settings/EncryptionSettings';

beforeEach(() => {
  resetIdentityMock(true);
});

afterEach(() => {
  forgetEngines();
});

function renderPage(page: () => ReactNode) {
  const root = createRootRoute();
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/'] }),
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/', component: page }),
      createRoute({
        getParentRoute: () => root,
        path: '/settings/encryption',
        component: () => <p>settings</p>,
      }),
    ]),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

test('setting up shows the recovery code once, then the backup’s factors', async () => {
  const prf = prfOf();
  vi.spyOn(prfCeremonies, 'createPrfPasskey').mockResolvedValue(prf);
  renderPage(EncryptionSettings);
  const name = await screen.findByLabelText('Name of the passkey', { exact: false });
  expect(name).not.toHaveValue('');
  await userEvent.clear(name);
  await userEvent.type(name, 'Work laptop');
  await userEvent.click(await screen.findByRole('button', { name: 'Set up with a passkey' }));
  const code = (await screen.findByLabelText('Recovery code')).textContent;
  expect(code).toMatch(/\w{4}-/);
  const confirm = screen.getByLabelText('Type the last group of the code', { exact: false });
  await userEvent.type(confirm, 'XXXX');
  await userEvent.click(screen.getByRole('button', { name: 'I saved the code' }));
  expect(screen.getByLabelText('Recovery code')).toBeVisible();
  await userEvent.clear(confirm);
  await userEvent.type(confirm, code.split('-').at(-1) ?? '');
  await userEvent.click(screen.getByRole('button', { name: 'I saved the code' }));
  expect(await screen.findByRole('button', { name: 'Renew the recovery code' })).toBeVisible();
  expect(screen.queryByLabelText('Recovery code')).not.toBeInTheDocument();
  expect(await screen.findByText('Work laptop')).toBeVisible();

  // A reset, once confirmed, gives a new identity key and a new code.
  await userEvent.click(screen.getByRole('button', { name: 'Reset the keys' }));
  const dialog = await screen.findByRole('dialog', { name: 'Reset your encryption keys?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reset the keys' }));
  const renewed = (await screen.findByLabelText('Recovery code')).textContent;
  expect(renewed).toMatch(/\w{4}-/);
  expect(renewed).not.toBe(code);
});

/** Answers the reads of the person's keys with a 503 while `on`. */
function keysUnread() {
  const reads = { fail: true };
  server.use(
    mswHttp.get('/api/v1/encryption/keys', () =>
      reads.fail
        ? HttpResponse.json(
            { type: 'about:blank', title: 'restarting', status: 503 },
            { status: 503 },
          )
        : undefined,
    ),
  );
  return reads;
}

test('keys that cannot be read are never offered to be set up anew', async () => {
  const reads = keysUnread();
  renderPage(() => (
    <>
      <EncryptionSettings />
      <SealedGate channelId={general}>
        <p>composer</p>
      </SealedGate>
    </>
  ));
  // The section says so and offers to try again, as does the composer.
  await waitFor(() => {
    expect(screen.getAllByRole('button', { name: 'Try again' })).toHaveLength(2);
  });
  expect(screen.queryByRole('button', { name: 'Set up with a passkey' })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /Set up/ })).not.toBeInTheDocument();
  reads.fail = false;
  for (const again of screen.getAllByRole('button', { name: 'Try again' }))
    await userEvent.click(again);
  expect(await screen.findByRole('button', { name: 'Set up with a passkey' })).toBeVisible();
});

test('a set-up where another device was first replaces nothing', async () => {
  vi.spyOn(prfCeremonies, 'createPrfPasskey').mockImplementation(() => Promise.resolve(prfOf()));
  renderPage(EncryptionSettings);
  const setUp = await screen.findByRole('button', { name: 'Set up with a passkey' });
  await new Engine(apiServer, new MemoryStore(), crypto.randomUUID()).setUp(prfOf(), 'phone');
  const before = await apiServer.keys();
  await userEvent.click(setUp);
  expect(await screen.findByText(/^You already have keys/)).toBeVisible();
  expect((await apiServer.keys())?.identityKey).toEqual(before?.identityKey);
  expect(await screen.findByRole('button', { name: 'Reset the keys' })).toBeVisible();
});

test('an encrypted channel’s composer waits for a device with keys and says why', async () => {
  renderPage(() => (
    <SealedGate channelId={crypto.randomUUID()}>
      <p>composer</p>
    </SealedGate>
  ));
  expect(
    await screen.findByText('This device can’t write in this channel yet.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('link', { name: /Set up end-to-end encryption/ })).toBeVisible();
  expect(screen.queryByText('composer')).not.toBeInTheDocument();
});

/** Sets up this device's keys, then runs `then` with #general marked
 * end-to-end encrypted, which no encrypted group holds yet. */
async function inEncryptedGeneral(then: () => Promise<void>) {
  vi.spyOn(prfCeremonies, 'createPrfPasskey').mockResolvedValue(prfOf());
  renderPage(EncryptionSettings);
  await userEvent.click(await screen.findByRole('button', { name: 'Set up with a passkey' }));
  await screen.findByLabelText('Recovery code');
  cleanup();
  const channel = state.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  channel.encrypted = true;
  try {
    await then();
  } finally {
    channel.encrypted = false;
  }
}

test('in a new encrypted channel a device with keys may write the first message', async () => {
  await inEncryptedGeneral(async () => {
    renderPage(() => (
      <SealedGate channelId={general}>
        <p>composer</p>
      </SealedGate>
    ));
    expect(await screen.findByText('composer')).toBeVisible();
  });
});

test('an encrypted channel’s composer adds files, polls and documents only: no GIF, time, priority, dictation or draft help', async () => {
  // A browser that recognises speech, where the workspace dictates in the
  // browser: still no microphone, as the words would leave the device.
  vi.stubGlobal('webkitSpeechRecognition', vi.fn());
  await inEncryptedGeneral(async () => {
    renderChat(`/channels/${general}`);
    await screen.findByRole('textbox', { name: 'Message #general' });
    expect(screen.queryByRole('button', { name: 'Dictate' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send' })).toHaveAttribute('aria-disabled', 'true');
    // The header's lock says it, also where the header shows only the lock.
    expect(screen.getByRole('img', { name: 'End-to-end encrypted' })).toHaveAttribute(
      'title',
      'End-to-end encrypted',
    );
    expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Insert an emoji' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Add' }));
    const sheet = within(await screen.findByRole('dialog', { name: 'Add' }));
    expect(
      sheet.getAllByRole('button').map((b) => b.getAttribute('aria-label') ?? b.textContent),
    ).toEqual(['Attach files', 'Poll…', 'Document…']);
  });
  vi.unstubAllGlobals();
});

test('an empty encrypted channel asks nobody to write the first message', async () => {
  await inEncryptedGeneral(async () => {
    const all = state.messages;
    state.messages = all.filter((m) => m.channelId !== general);
    try {
      renderChat(`/channels/${general}`);
      expect(await screen.findByText('No messages yet')).toBeInTheDocument();
      expect(screen.queryByText('Write the first one.')).not.toBeInTheDocument();
    } finally {
      state.messages = all;
    }
  });
});

test('a message the server refuses for the device’s clock says to set the clock, not to write one', async () => {
  await inEncryptedGeneral(async () => {
    const all = state.messages;
    state.messages = all.filter((m) => m.channelId !== general);
    try {
      server.use(
        mswHttp.post('*/channels/:channelId/messages', () =>
          HttpResponse.json(problem(400), {
            status: 400,
            headers: { Date: new Date(Date.now() - 3_600_000).toUTCString() },
          }),
        ),
      );
      renderChat(`/channels/${general}`);
      const field = await screen.findByRole('textbox', { name: 'Message #general' });
      await userEvent.type(field, 'hello{Enter}');
      expect(
        await screen.findByText(/This device’s clock is more than 5 minutes off/),
      ).toBeInTheDocument();
      expect(screen.queryByText('No messages yet')).not.toBeInTheDocument();
    } finally {
      state.messages = all;
    }
  });
});

test('an encrypted message offers no edit and no server file list', () => {
  const at = new Date().toISOString();
  const sealed = { ciphertext: 'AAAA', createdAt: at, attachments: [] } as unknown as Parameters<
    typeof authorRights
  >[0];
  expect(authorRights(sealed, { editWindowMinutes: 0, deleteWindowMinutes: 0 }, false).edit).toBe(
    false,
  );
  const files = [{ id: 'x', name: 'file', inline: false }] as unknown as Parameters<
    typeof MessageAttachments
  >[0]['message']['attachments'];
  render(<MessageAttachments message={{ attachments: files, ciphertext: 'AAAA' }} />);
  expect(screen.queryByRole('list')).not.toBeInTheDocument();
});

test('a request of the crypto engine that hangs gives up, freeing the engine’s queue', async () => {
  server.use(
    mswHttp.get('*/encryption/keys', async () => {
      await delay('infinite');
      return HttpResponse.json({});
    }),
  );
  const ms = engineRequestTimeout.ms;
  engineRequestTimeout.ms = 20;
  try {
    await expect(apiServer.keys()).rejects.toMatchObject({ name: 'TimeoutError' });
  } finally {
    engineRequestTimeout.ms = ms;
  }
});

/** Runs then with the engine telling where the device stands in a channel. */
async function withChannelState(
  stands: Partial<Awaited<ReturnType<Engine['channel']>>>,
  then: () => Promise<void>,
) {
  const channel = vi.spyOn(Engine.prototype, 'channel').mockResolvedValue({
    ready: false,
    stuck: false,
    resettable: false,
    people: [],
    waiting: [],
    log: [],
    skipped: [],
    ...stands,
  });
  try {
    await then();
  } finally {
    channel.mockRestore();
  }
}

/** Shows the gate and starts a new group through its dialog. */
async function confirmReset() {
  renderPage(() => (
    <SealedGate channelId={general}>
      <p>composer</p>
    </SealedGate>
  ));
  await userEvent.click(await screen.findByRole('button', { name: 'Start a new group' }));
  const dialog = within(
    await screen.findByRole('dialog', { name: 'Start a new encrypted group?' }),
  );
  await userEvent.click(dialog.getByRole('button', { name: 'Start a new group' }));
}

test('a device that cannot follow the channel’s group offers to start a new one', async () => {
  await inEncryptedGeneral(() =>
    withChannelState({ stuck: true, resettable: true }, async () => {
      const reset = vi.spyOn(Engine.prototype, 'resetChannel').mockResolvedValue();
      try {
        await confirmReset();
        await waitFor(() => {
          expect(reset).toHaveBeenCalledWith(general);
        });
      } finally {
        reset.mockRestore();
      }
    }),
  );
});

test('a device that cannot follow the group with no reported commit says why, offering no new group', async () => {
  await inEncryptedGeneral(() =>
    withChannelState({ stuck: true, resettable: false }, async () => {
      renderPage(() => (
        <SealedGate channelId={general}>
          <p>composer</p>
        </SealedGate>
      ));
      expect(
        await screen.findByText(
          /This device isn’t getting the changes of the channel’s encrypted group/,
        ),
      ).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: 'Start a new group' })).not.toBeInTheDocument();
    }),
  );
});

test('a reset the server refuses for no reported commit says so', async () => {
  await inEncryptedGeneral(() =>
    withChannelState({ stuck: true, resettable: true }, async () => {
      const reset = vi
        .spyOn(Engine.prototype, 'resetChannel')
        .mockRejectedValue(new Conflict('no reported commit'));
      try {
        await confirmReset();
        expect(
          await screen.findByText(/A new group can only be started while a change/),
        ).toBeInTheDocument();
      } finally {
        reset.mockRestore();
      }
    }),
  );
});

test('a channel state that cannot be read offers to try again, not a new group', async () => {
  await inEncryptedGeneral(async () => {
    const channel = vi
      .spyOn(Engine.prototype, 'channel')
      .mockRejectedValue(new TypeError('Failed to fetch'));
    try {
      renderPage(() => (
        <SealedGate channelId={general}>
          <p>composer</p>
        </SealedGate>
      ));
      expect(
        await screen.findByText(/The channel’s encryption couldn’t be loaded/),
      ).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: 'Start a new group' })).not.toBeInTheDocument();
    } finally {
      channel.mockRestore();
    }
  });
});

test('a send the group refuses reads the channel’s state again and offers a new group', async () => {
  await inEncryptedGeneral(async () => {
    let stuck = false;
    const channel = vi.spyOn(Engine.prototype, 'channel').mockImplementation(() =>
      Promise.resolve({
        ready: !stuck,
        stuck,
        resettable: stuck,
        people: [],
        waiting: [],
        log: [],
        skipped: [],
      }),
    );
    const send = vi.spyOn(Engine.prototype, 'send').mockImplementation(() => {
      stuck = true;
      return Promise.reject(
        Object.assign(new Error('the group does not go on'), { name: 'Stuck' }),
      );
    });
    try {
      renderChat(`/channels/${general}`);
      const field = await screen.findByRole('textbox', { name: 'Message #general' });
      await userEvent.type(field, 'hello{Enter}');
      expect(await screen.findByRole('button', { name: 'Start a new group' })).toBeInTheDocument();
    } finally {
      send.mockRestore();
      channel.mockRestore();
    }
  });
});

test('the Encryption tab says whose change was skipped and who started the group', async () => {
  const channel = state.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  const by = channel.createdBy;
  await inEncryptedGeneral(() =>
    withChannelState(
      {
        ready: true,
        skipped: [
          { epoch: 3, userId: by, deviceId: crypto.randomUUID(), at: new Date().toISOString() },
        ],
        started: { by, at: new Date().toISOString() },
      },
      async () => {
        renderPage(() => <EncryptionTab channel={channel} />);
        expect(await screen.findByText(/could not be applied and was skipped/)).toBeInTheDocument();
        expect(screen.getByText(/started a new encrypted group/)).toBeInTheDocument();
      },
    ),
  );
});
