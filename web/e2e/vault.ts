// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An encrypted channel of two on the mock server, for what two people do
// there: the server lives in the page, so Bob's device does as well, with
// its own keys and store, and acts while the page asks for nothing.
import { expect, type Page } from '@playwright/test';

const ada = '0193a5d0-0000-7000-8000-000000000001';
const bob = '0193a5d0-0000-7000-8000-000000000002';

interface Engine {
  setUp: (prf: unknown, device: string) => Promise<unknown>;
  send: (channelId: string, content: { text: string; files: [] }, more: object) => Promise<unknown>;
  invite: (channelId: string, userId: string) => Promise<unknown>;
}
interface Of {
  id: string;
  channelId: string;
  messageId: string;
}
interface Open {
  start: () => Promise<void>;
  state: () => {
    shown: { stood?: { held: { version: number; text: { doc: { textContent: string } } } } };
  };
  text: {
    heard: (moved: boolean) => Promise<void>;
    wire: { send: (commit: object) => Promise<unknown> };
  };
}
interface Mocks {
  engines: { engineOf: (userId: string) => Engine };
  keys: { prfOf: () => unknown };
  identity: { mockSignInAs: (userId: string) => void };
  chat: {
    state: { members: Map<string, Set<string>> };
  };
  open: {
    openDocumentOf: (engine: Engine, of: Of) => Open;
  };
}

/** The app's own modules, as the page runs them. */
const modulesOf = (page: Page) =>
  page.evaluateHandle(async (): Promise<Mocks> => {
    const load = async <T>(path: string) => (await import(/* @vite-ignore */ path)) as T;
    return {
      engines: await load('/src/features/encryption/engineClient.ts'),
      keys: await load('/src/features/encryption/crypto/testing/index.ts'),
      identity: await load('/src/features/identity/mocks/identity.ts'),
      chat: await load('/src/features/chat/mocks/chatState.ts'),
      open: await load('/src/features/documents/encrypted/openDocument.ts'),
    };
  });

/** Gives Ada, who is signed in, and Bob keys and creates the encrypted
 * channel name with both in it; it answers its id. */
export async function vaultOfTwo(page: Page, name: string): Promise<string> {
  const modules = await modulesOf(page);
  return modules.evaluate(
    async ({ engines, keys, identity, chat }, given) => {
      const { engineOf } = engines;
      for (const who of [given.bob, given.ada]) {
        identity.mockSignInAs(who);
        await engineOf(who).setUp(keys.prfOf(), 'laptop');
      }
      const created = await fetch('/api/v1/channels', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: given.name, kind: 'private', encrypted: true }),
      });
      const { id } = (await created.json()) as { id: string };
      chat.state.members.get(id)?.add(given.bob);
      await engineOf(given.ada).send(id, { text: 'Hello', files: [] }, {});
      await engineOf(given.ada).invite(id, given.bob);
      return id;
    },
    { ada, bob, name },
  );
}

/** Bob's device writes text at the start of the newest document of a
 * channel, sealed, once the server has what Ada wrote (`after`): the mock
 * server takes who is signed in as the sender, and an edit of hers it got
 * while that is Bob would be refused as forged. */
export async function bobWritesSealed(
  page: Page,
  channelId: string,
  { text, after }: { text: string; after: string },
): Promise<void> {
  const modules = await modulesOf(page);
  const stored = () =>
    modules.evaluate(
      async ({ engines, open }, given) => {
        const listed = await fetch(`/api/v1/channels/${given.channelId}/documents`);
        const of = ((await listed.json()) as { items: Of[] }).items[0];
        const hers = of && open.openDocumentOf(engines.engineOf(given.ada), of);
        return hers?.state().shown.stood?.held.text.doc.textContent;
      },
      { ada, channelId },
    );
  await expect.poll(stored).toBe(after);
  await modules.evaluate(
    async ({ engines, identity, open }, given) => {
      const listed = await fetch(`/api/v1/channels/${given.channelId}/documents`);
      const of = ((await listed.json()) as { items: Of[] }).items[0];
      if (!of) throw new Error('no document there');
      identity.mockSignInAs(given.bob);
      try {
        const his = open.openDocumentOf(engines.engineOf(given.bob), of);
        await his.start();
        // His page would hear of what she wrote by an event.
        await his.text.heard(false);
        const slice = { content: [{ type: 'text', text: given.text }] };
        await his.text.wire.send({
          version: his.state().shown.stood?.held.version,
          ref: crypto.randomUUID(),
          steps: [{ stepType: 'replace', from: 1, to: 1, slice }],
        });
      } finally {
        identity.mockSignInAs(given.ada);
      }
    },
    { ada, bob, channelId, text },
  );
}
