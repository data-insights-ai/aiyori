// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A mock that answers a paged list whole hides a page that never asks for
// the next one: every paged list of the contract pages here as the server
// does, by limit and nextCursor.
import contract from '../../../api/openapi.yaml?raw';
import { everyPage } from '../api/client';
import { me, state as chat } from '../features/chat/mocks/chatState';
import { mockDataSet } from '../features/datasets/mocks/state';
import { mockCommitFrom, mockDocument } from '../features/documents/mocks/documents';
import { mockSealedDocument } from '../features/documents/mocks/sealed';
import { mockReadImport, resetImportsMock } from '../features/imports/mocks/imports';

/** The paths whose GET takes a limit, as the contract has them. */
function pagedPaths(): string[] {
  const paths = contract.slice(contract.indexOf('\npaths:\n'), contract.indexOf('\ncomponents:\n'));
  return paths.split(/\n {2}(?=\/)/).flatMap((block) => {
    const get = /\n {4}get:\n([\s\S]*?)(?=\n {4}\S|$)/.exec(block)?.[1] ?? '';
    return get.includes('parameters/Limit"') && get.includes('parameters/Cursor"')
      ? [block.slice(0, block.indexOf(':'))]
      : [];
  });
}

interface Page {
  items: { id?: string }[];
  nextCursor?: string;
}

async function read(path: string, query: Record<string, string>): Promise<Page> {
  const url = new URL(`/api/v1${path}`, window.location.origin);
  for (const [k, v] of Object.entries(query)) url.searchParams.set(k, v);
  const response = await fetch(url);
  expect(response.status, path).toBe(200);
  return (await response.json()) as Page;
}

/** The first of a list, for the paths under it. */
const firstOf = async (path: string) => (await read(path, {})).items[0]?.id ?? '';

/** The queries a list needs besides its page. */
const needed: Record<string, Record<string, string>> = {
  '/search/messages': { q: 'e' },
  '/channel-documents/{documentId}/commits': { after: '0' },
  '/channel-documents/{documentId}/sealed-entries': { after: '0' },
};

/** A reply of the demo's, whose thread and channel have several messages. */
function thread() {
  const reply = chat.messages.find((m) => m.threadRootId !== undefined);
  if (!reply) throw new Error('the demo has no thread');
  return reply;
}

/** A document with two commits: the demo starts without one. */
async function writtenDocument() {
  const { id } = mockDocument(thread().channelId, 'Plan');
  for (const text of ['a', 'b'])
    await mockCommitFrom(me(), id, [
      { stepType: 'replace', from: 1, to: 1, slice: { content: [{ type: 'text', text }] } },
    ]);
  return id;
}

/** What stands for a path's parameters: the demo's own. */
const ids: Record<string, (before: string) => string | Promise<string>> = {
  channelId: () => thread().channelId,
  messageId: () => thread().threadRootId ?? '',
  userId: () => firstOf('/users'),
  agentId: () => firstOf('/agents'),
  importId: () => firstOf('/imports'),
  workflowId: () => firstOf('/workflows'),
  documentId: (path) =>
    path.endsWith('/sealed-entries')
      ? mockSealedDocument(thread().channelId, 2)
      : writtenDocument(),
  dataSetId: () =>
    mockDataSet(
      thread().channelId,
      { name: 'Tickets', columns: [{ name: 'open', type: 'number' }] },
      [{ open: 1 }, { open: 2 }],
    ).dataSet.id,
};

/** Lists the demo's admin has none of, or may not read. */
const without = new Set([
  '/agents/{agentId}/webhook/deliveries',
  '/holds',
  '/meeting-feeds/{feedId}/imports',
  '/messages/{messageId}/ballot-tokens',
  '/messages/{messageId}/ballots',
  '/messages/{messageId}/interaction/answers',
]);

beforeEach(() => {
  resetImportsMock([mockReadImport()]);
});

test.each(pagedPaths().filter((path) => !without.has(path)))('%s', async (template) => {
  let path = template;
  for (const [, name = ''] of template.matchAll(/\{(\w+)\}/g))
    path = path.replace(`{${name}}`, (await ids[name]?.(path)) ?? '');
  const more = needed[template] ?? {};
  const all = await read(path, { ...more, limit: '200' });
  const first = await read(path, { ...more, limit: '1' });
  expect(first.items.length).toBeLessThanOrEqual(1);
  const paged = await everyPage((at) => read(path, { ...more, limit: '1', ...at }));
  expect(paged).toEqual(all.items);
});
