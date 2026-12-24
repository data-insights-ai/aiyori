// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An encrypted channel of two on the mock server, for what two people do
// there: the server lives in the page, so Bob's device does as well, with
// its own keys and store, and acts while the page asks for nothing.
import type { Page } from '@playwright/test';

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
  state: () => { shown: { stood?: { held: { version: number } } } };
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

/** Gives Ada, who is signed in, and Bob keys and creates the encrypted
 * channel name with both in it; it answers its id. */
export function vaultOfTwo(page: Page, name: string): Promise<string> {
  return page.evaluate(
    async (given) => {
      const load = async <T>(path: string) => (await import(/* @vite-ignore */ path)) as T;
      const { engineOf } = await load<Mocks['engines']>('/src/features/encryption/engineClient.ts');
      const { prfOf } = await load<Mocks['keys']>(
        '/src/features/encryption/crypto/testing/index.ts',
      );
      const { mockSignInAs } = await load<Mocks['identity']>(
        '/src/features/identity/mocks/identity.ts',
      );
      const { state } = await load<Mocks['chat']>('/src/features/chat/mocks/chatState.ts');
      for (const who of [given.bob, given.ada]) {
        mockSignInAs(who);
        await engineOf(who).setUp(prfOf(), 'laptop');
      }
      const created = await fetch('/api/v1/channels', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: given.name, kind: 'private', encrypted: true }),
      });
      const { id } = (await created.json()) as { id: string };
      state.members.get(id)?.add(given.bob);
      await engineOf(given.ada).send(id, { text: 'Hello', files: [] }, {});
      await engineOf(given.ada).invite(id, given.bob);
      return id;
    },
    { ada, bob, name },
  );
}

/** Bob's device writes text at the start of the newest document of a
 * channel, sealed. */
export function bobWritesSealed(page: Page, channelId: string, text: string): Promise<void> {
  return page.evaluate(
    async (given) => {
      const load = async <T>(path: string) => (await import(/* @vite-ignore */ path)) as T;
      const { engineOf } = await load<Mocks['engines']>('/src/features/encryption/engineClient.ts');
      const { mockSignInAs } = await load<Mocks['identity']>(
        '/src/features/identity/mocks/identity.ts',
      );
      const { openDocumentOf } = await load<Mocks['open']>(
        '/src/features/documents/encrypted/openDocument.ts',
      );
      const listed = await fetch(`/api/v1/channels/${given.channelId}/documents`);
      const of = ((await listed.json()) as { items: Of[] }).items[0];
      if (!of) throw new Error('no document there');
      mockSignInAs(given.bob);
      try {
        const his = openDocumentOf(engineOf(given.bob), of);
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
        mockSignInAs(given.ada);
      }
    },
    { ada, bob, channelId, text },
  );
}
