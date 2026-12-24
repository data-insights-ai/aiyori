// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { afterEach, beforeEach, expect, test } from 'vitest';

import { mockAccounts } from '../../identity/mocks/identity';
import { state } from '../../chat/mocks/chatState';
import { general, renderChat, renderPage } from '../../chat/testing';
import { type FeatureManifest, installedFeatures, installFeatures } from '../../slots';
import { mockCommitFrom, mockContentOf, mockDocument } from '../mocks/documents';
import { mockLiveBlock } from '../mocks/liveBlocks';
import { documentPage } from '../testing';
import { VersionText } from '../versions';

/** A module's live block that shows the queue it is given. */
const tickets = {
  liveBlocks: [
    {
      kind: 'tickets',
      label: 'documents.kind',
      accepts: (p) => typeof p.queue === 'string',
      Block: ({ params }) => <p>Open in {String(params.queue)}: 3</p>,
      Settings: ({ params, onDone }) => (
        <button
          type="button"
          onClick={() => {
            onDone({ queue: params ? 'support' : 'sales' });
          }}
        >
          Choose
        </button>
      ),
    },
  ],
} satisfies FeatureManifest;

let before: readonly FeatureManifest[];
beforeEach(() => {
  before = installedFeatures();
  installFeatures([...before, tickets]);
});
afterEach(() => {
  installFeatures(before);
});

const block = (kind: string, params: object) => ({ type: 'liveBlock', attrs: { kind, params } });

async function opened(...content: object[]) {
  const bob = mockAccounts()[1]?.id ?? '';
  const document = mockDocument(general, 'Plan', bob, {
    type: 'doc',
    content: [{ type: 'paragraph' }, ...content],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  return { document, field, bob };
}

test('a block is inserted, changed and removed; the document keeps its parameters alone', async () => {
  const { document } = await opened();
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Document' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Choose' }));
  expect(await screen.findByText('Open in sales: 3')).toBeInTheDocument();
  const stored = () => JSON.stringify(mockContentOf(document.id));
  await waitFor(() => {
    expect(stored()).toContain(JSON.stringify(block('tickets', { queue: 'sales' })));
  });
  const shown = screen.getByRole('region', { name: 'Document' });
  await userEvent.click(within(shown).getByRole('button', { name: 'Change Document' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Choose' }));
  expect(await screen.findByText('Open in support: 3')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Remove Document' }));
  await waitFor(() => {
    expect(stored()).not.toContain('tickets');
  });
});

test('a block of a module that is off, or unknown here, says so', async () => {
  mockLiveBlock('tickets', false);
  await opened(block('tickets', { queue: 'sales' }), block('charts', {}));
  expect(await screen.findByText(/This part of Aiyori is switched off/)).toBeInTheDocument();
  expect(screen.getByText(/This version of Aiyori cannot show this block/)).toBeInTheDocument();
  expect(screen.queryByText('Open in sales: 3')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Insert live data' })).not.toBeInTheDocument();
});

test('a block someone else adds shows as it comes in', async () => {
  const { document, bob } = await opened();
  await mockCommitFrom(bob, document.id, [
    {
      stepType: 'replace',
      from: 0,
      to: 0,
      slice: { content: [block('tickets', { queue: 'sales' })] },
    },
  ]);
  expect(await screen.findByText('Open in sales: 3')).toBeInTheDocument();
});

test('a block that needs the server says so in an encrypted conversation', async () => {
  const channel = state.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  channel.encrypted = true;
  const content = { type: 'doc', content: [block('tickets', { queue: 'sales' })] };
  renderPage(() => <VersionText channelId={general} content={content} label="Plan" />);
  expect(
    await screen.findByText('Not available in an end-to-end encrypted conversation.'),
  ).toBeInTheDocument();
  expect(screen.queryByText('Open in sales: 3')).not.toBeInTheDocument();
  channel.encrypted = false;
});
