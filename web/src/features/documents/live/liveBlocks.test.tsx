// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Toasts } from '@data-insights-ai/ui';
import { render, screen, waitFor, within } from '@testing-library/react';
import { Editor } from '@tiptap/core';
import { Fragment, Slice } from '@tiptap/pm/model';
import { userEvent } from '@testing-library/user-event';
import { afterEach, beforeEach, expect, test } from 'vitest';

import { mockAccounts } from '../../identity/mocks/identity';
import { state } from '../../chat/mocks/chatState';
import { general, renderChat, renderPage } from '../../chat/testing';
import { type FeatureManifest, installedFeatures, installFeatures } from '../../slots';
import { mockCommitFrom, mockContentOf, mockDocument } from '../mocks/documents';
import { mockLiveBlock } from '../mocks/liveBlocks';
import { acceptedSlice } from '../accepted';
import { documentNodes } from '../schema';
import { documentPage, seenBlock } from '../testing';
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
  expect(await (await seenBlock('Document')).findByText('Open in sales: 3')).toBeInTheDocument();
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

test('what comes after a new block does not replace it', async () => {
  const { document, field } = await opened();
  for (let i = 0; i < 2; i++) {
    await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Document' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Choose' }));
    // The focus goes back to the text a frame later, and closes a menu.
    await waitFor(() => {
      expect(field).toHaveFocus();
    });
  }
  await waitFor(() => {
    expect(mockContentOf(document.id)).toMatchObject({
      content: [{ type: 'liveBlock' }, { type: 'liveBlock' }, { type: 'paragraph' }],
    });
  });
});

test('a block put into a text splits it, without empty lines', async () => {
  const { document, field } = await opened();
  await userEvent.click(field);
  await userEvent.keyboard('abcd{ArrowLeft}{ArrowLeft}');
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Document' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Choose' }));
  const text = (words: string) => ({ type: 'paragraph', content: [{ type: 'text', text: words }] });
  await waitFor(() => {
    expect(mockContentOf(document.id)).toMatchObject({
      content: [text('ab'), { type: 'liveBlock' }, text('cd')],
    });
  });
});

test('a block of a module that is off, or unknown here, says so', async () => {
  mockLiveBlock('tickets', false);
  await opened(block('tickets', { queue: 'sales' }), block('charts', {}));
  expect(await screen.findByText(/This part of Aiyori is switched off/)).toBeInTheDocument();
  expect(screen.getByText(/This version of Aiyori cannot show this block/)).toBeInTheDocument();
  expect(screen.queryByText('Open in sales: 3')).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Insert live data' }));
  expect(await screen.findByRole('menuitem', { name: 'Poll' })).toBeInTheDocument();
  expect(screen.queryByRole('menuitem', { name: 'Document' })).not.toBeInTheDocument();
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
  expect(await (await seenBlock('Document')).findByText('Open in sales: 3')).toBeInTheDocument();
});

test('a block further down loads nothing until it comes into view', async () => {
  await opened(block('tickets', { queue: 'sales' }));
  await screen.findByRole('region', { name: 'Document' });
  expect(screen.queryByText('Open in sales: 3')).not.toBeInTheDocument();
  await seenBlock('Document');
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

test('the mouse and the arrow keys work in the dialog of a new block', async () => {
  await opened();
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Answers from messages' }));
  const question = await screen.findByRole('textbox', { name: /Question/ });
  let prevented: boolean | undefined;
  window.addEventListener(
    'mousedown',
    (event) => {
      prevented = event.defaultPrevented;
    },
    { once: true },
  );
  await userEvent.click(question);
  expect(prevented).toBe(false);
  await userEvent.type(question, 'abc{ArrowLeft}');
  expect(question).toHaveFocus();
});

test('a full document takes no more blocks of the kind and says so', async () => {
  const ask = block('query', { q: 'why' });
  await opened(...Array.from({ length: 10 }, () => ask));
  render(<Toasts dismissLabel="Dismiss" />);
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Answers from messages' }));
  expect(await screen.findByText(/holds no more blocks of this kind/)).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('what is pasted keeps the blocks the server takes', () => {
  const { schema } = new Editor({ extensions: documentNodes });
  const pasted = (params: unknown) => {
    const node = schema.nodeFromJSON({ type: 'liveBlock', attrs: { kind: 'poll', params } });
    return acceptedSlice(new Slice(Fragment.from(node), 0, 0)).content.childCount;
  };
  const messageId = '0193a5d0-0000-7000-9000-000000000007';
  expect(pasted({ messageId })).toBe(1);
  expect(pasted({ messageId: 'x' })).toBe(0);
  expect(pasted({ messageId, more: 1 })).toBe(0);
  expect(pasted([messageId])).toBe(0);
});
