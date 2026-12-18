// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The engine tells the page when its backup stops taking what this device
// opens: the backup is full, or another device renewed the backup key and
// this one must open the backup again. As it starts, it erases the ballot
// secrets superseded longer than the grace window, of every channel.
import * as account from './account';
import { toBase64 } from './bytes';
import { Engine } from './engine';
import { ballotGraceMs } from './groups';
import { serialized } from './rpc';
import { MemoryStore, putJson } from './store';
import { World, prfOf, text } from './testing';

const channel = crypto.randomUUID();

async function engine(w: World) {
  const userId = crypto.randomUUID();
  const server = w.as(userId);
  const e = new Engine(server, new MemoryStore(), userId);
  const prf = prfOf();
  const code = await e.setUp(prf, 'laptop');
  w.members.set(channel, new Set([userId]));
  return { e, server, prf, code, userId };
}

test('a full backup shows, and the device writes on', async () => {
  const w = new World();
  const { e } = await engine(w);
  // The identity key, the channel's people and one message fill it.
  w.maxEntries = 3;
  await e.send(channel, text('one'), {});
  expect((await e.status()).backup).toBe('ok');
  await e.send(channel, text('two'), {});
  expect((await e.status()).backup).toBe('full');
  await e.send(channel, text('three'), {});
  expect(w.messages).toHaveLength(3);
});

test('a backup key another device renewed shows until the backup is opened again', async () => {
  const w = new World();
  const { e, server, prf, code } = await engine(w);
  const opened = await account.recover(server, { code });
  const renewed = await account.rotate(server, opened.backup, prf);
  await e.send(channel, text('one'), {});
  expect((await e.status()).backup).toBe('stale');
  await e.recover({ code: renewed.code }, 'laptop');
  expect((await e.status()).backup).toBe('ok');
  await e.send(channel, text('two'), {});
  const again = await account.recover(server, { code: renewed.code });
  expect(again.messages.map((m) => m.payload.text)).toEqual(['two']);
});

test('a renewal that breaks off before the switch leaves the backup opening with the old code', async () => {
  const w = new World();
  const { e, server, prf, code } = await engine(w);
  await e.send(channel, text('kept'), {});
  const opened = await account.recover(server, { code });
  // The entries are stored under the next generation; then the tab closes.
  const cut = Object.create(server) as typeof server;
  cut.rotate = () => Promise.reject(new Error('the tab closed'));
  await expect(account.rotate(cut, opened.backup, prf)).rejects.toThrow('the tab closed');
  const still = await account.recover(server, { code });
  expect(still.identity.publicKey).toEqual(opened.identity.publicKey);
  expect(still.messages.map((m) => m.payload.text)).toEqual(['kept']);
  // A renewal later skips what the broken one left under its generation.
  const renewed = await account.rotate(server, opened.backup, prf);
  const after = await account.recover(server, { code: renewed.code });
  expect(after.identity.publicKey).toEqual(opened.identity.publicKey);
  expect(after.messages.map((m) => m.payload.text)).toEqual(['kept']);
});

test('of two devices renewing at once, the second is refused and the first one’s code opens all', async () => {
  const w = new World();
  const { server, prf, code } = await engine(w);
  const opened = await account.recover(server, { code });
  const first = await account.rotate(server, opened.backup, prf);
  await expect(account.rotate(server, opened.backup, prf)).rejects.toThrow();
  const after = await account.recover(server, { code: first.code });
  expect(after.identity.publicKey).toEqual(opened.identity.publicKey);
});

/** What the server lists of the channel, as the page hands it over. */
const listedOf = (w: World) =>
  w.messages
    .filter((m) => m.channelId === channel)
    .map((m) => ({ id: m.id, ciphertext: toBase64(m.ciphertext) }));

test('channel and read asked while a send makes the group wait for it, and the group holds the device once', async () => {
  const w = new World();
  const userId = crypto.randomUUID();
  const server = w.as(userId);
  const store = new MemoryStore();
  const one = serialized(new Engine(server, store, userId));
  await one.setUp(prfOf(), 'laptop');
  w.members.set(channel, new Set([userId]));
  // The page asks for the channel and its messages just as the first send
  // made the group and keeps its people, before it saved the group's state.
  let meanwhile: Promise<unknown> | undefined;
  const put = store.put.bind(store);
  store.put = async (key, value) => {
    await put(key, value);
    if (key === `people:${channel}` && !meanwhile)
      meanwhile = Promise.all([one.channel(channel), one.read(channel, listedOf(w))]);
  };
  const id = await one.send(channel, text('first'), {});
  await meanwhile;
  expect([...(w.groups.get(channel)?.seats ?? [])]).toHaveLength(1);
  expect(w.messages.map((m) => m.id)).toEqual([id]);
  const opened = await one.read(channel, listedOf(w));
  expect(opened[id]).toMatchObject({ state: 'open', payload: { text: 'first' } });
});

test('two sends at once both go out, each readable', async () => {
  const w = new World();
  const { e } = await engine(w);
  const one = serialized(e);
  const ids = await Promise.all([
    one.send(channel, text('one'), {}),
    one.send(channel, text('two'), {}),
  ]);
  const opened = await one.read(channel, listedOf(w));
  expect(ids.map((id) => opened[id])).toMatchObject([
    { state: 'open', payload: { text: 'one' } },
    { state: 'open', payload: { text: 'two' } },
  ]);
});

test('a read and two sends at once leave the ratchet where the sends took it', async () => {
  const w = new World();
  const alice = await engine(w);
  const bob = await engine(w);
  w.members.set(channel, new Set([alice.userId, bob.userId]));
  const a = serialized(alice.e);
  const b = serialized(bob.e);
  await a.send(channel, text('hello'), {});
  await a.invite(channel, bob.userId);
  const hi = await b.send(channel, text('hi'), {});
  const opened = (ids: string[]) =>
    b.read(channel, listedOf(w)).then((all) => ids.map((id) => all[id]));
  // Alice opens Bob's message while she sends twice.
  const [, one, two] = await Promise.all([
    a.read(channel, listedOf(w)),
    a.send(channel, text('one'), {}),
    a.send(channel, text('two'), {}),
  ]);
  expect((await a.read(channel, listedOf(w)))[hi]).toMatchObject({ state: 'open' });
  const three = await a.send(channel, text('three'), {});
  expect(await opened([one, two, three])).toMatchObject([
    { state: 'open', payload: { text: 'one' } },
    { state: 'open', payload: { text: 'two' } },
    { state: 'open', payload: { text: 'three' } },
  ]);
});

/** Web Locks as a browser grants them: one holder of a name at a time,
 * in the order asked; the names asked for are kept. */
function webLocks() {
  const tails = new Map<string, Promise<unknown>>();
  const asked: string[] = [];
  const request = (name: string, held: () => unknown) => {
    asked.push(name);
    const run = (tails.get(name) ?? Promise.resolve()).then(held);
    tails.set(
      name,
      run.catch(() => undefined),
    );
    return run;
  };
  return { asked, request };
}

test('two tabs of a person on one device take turns through the person’s Web Lock', async () => {
  const w = new World();
  const userId = crypto.randomUUID();
  const store = new MemoryStore();
  const lock = `aiyori-crypto:${userId}`;
  const locks = webLocks();
  vi.stubGlobal('navigator', { locks });
  try {
    const tab = () => serialized(new Engine(w.as(userId), store, userId), lock);
    const one = tab();
    await one.setUp(prfOf(), 'laptop');
    const bob = await engine(w);
    w.members.set(channel, new Set([userId, bob.userId]));
    await one.send(channel, text('hello'), {});
    await one.invite(channel, bob.userId);
    const hi = await bob.e.send(channel, text('hi'), {});
    // One tab opens Bob's message and sends while the other sends too.
    const two = tab();
    const [, first, second] = await Promise.all([
      one.read(channel, listedOf(w)),
      one.send(channel, text('one'), {}),
      two.send(channel, text('two'), {}),
    ]);
    expect((await two.read(channel, listedOf(w)))[hi]).toMatchObject({ state: 'open' });
    const opened = await bob.e.read(channel, listedOf(w));
    expect([opened[first], opened[second]]).toMatchObject([
      { state: 'open', payload: { text: 'one' } },
      { state: 'open', payload: { text: 'two' } },
    ]);
    expect(new Set(locks.asked)).toEqual(new Set([lock]));
  } finally {
    vi.unstubAllGlobals();
  }
});

const revoked = (w: World) => [...w.devices.values()].filter((d) => d.revoked).length;

test('forgetting revokes the device only while its backup holds all it opened', async () => {
  const w = new World();
  const { e } = await engine(w);
  w.maxEntries = 3;
  await e.send(channel, text('one'), {});
  await e.send(channel, text('two'), {});
  expect((await e.status()).backup).toBe('full');
  expect(await e.removeThisDevice()).toBe('notRevoked');
  expect(revoked(w)).toBe(0);
  const other = new World();
  const fresh = await engine(other);
  expect(await fresh.e.removeThisDevice()).toBe('revoked');
  expect(revoked(other)).toBe(1);
});

test('forgetting does not revoke a device whose backup key another device renewed', async () => {
  const w = new World();
  const { e, server, prf, code } = await engine(w);
  const opened = await account.recover(server, { code });
  await account.rotate(server, opened.backup, prf);
  await e.send(channel, text('one'), {});
  expect((await e.status()).backup).toBe('stale');
  expect(await e.removeThisDevice()).toBe('notRevoked');
  expect(revoked(w)).toBe(0);
});

test('forgetting does not revoke a device that keeps no backup key', async () => {
  const w = new World();
  const userId = crypto.randomUUID();
  const server = w.as(userId);
  const store = new MemoryStore();
  await new Engine(server, store, userId).setUp(prfOf(), 'laptop');
  await store.delete('backup');
  // The page loads again, on what the device kept.
  expect(await new Engine(server, store, userId).removeThisDevice()).toBe('notRevoked');
  expect(revoked(w)).toBe(0);
});

test('forgetting does not revoke a device whose backup holds no identity', async () => {
  const w = new World();
  const userId = crypto.randomUUID();
  const server = Object.create(w.as(userId)) as ReturnType<World['as']>;
  const e = new Engine(server, new MemoryStore(), userId);
  await e.setUp(prfOf(), 'laptop');
  server.entries = () => Promise.resolve({ items: [] });
  expect(await e.removeThisDevice()).toBe('notRevoked');
  expect(revoked(w)).toBe(0);
});

test('a quiet channel’s superseded ballot secret is erased when the engine starts after the grace window', async () => {
  const w = new World();
  const userId = crypto.randomUUID();
  const store = new MemoryStore();
  const secret = { secret: 'c2VjcmV0' };
  await putJson(store, `ballotKey:${channel}:0`, { ...secret, supersededAt: Date.now() });
  await putJson(store, `ballotKey:${channel}:1`, secret);
  vi.setSystemTime(Date.now() + ballotGraceMs + 60_000);
  const e = new Engine(w.as(userId), store, userId);
  await e.status();
  expect(await store.keys(`ballotKey:${channel}`)).toEqual([`ballotKey:${channel}:1`]);
});
