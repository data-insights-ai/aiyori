// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Three people in an encrypted channel on the server in memory: a member
// adds each new person, they write and read, a removed member cannot read
// on, a person's new device gets the history from the backup by passkey
// and by recovery code, and a renewed code retires the old factors.
import * as account from './account';
import type { Client } from './client';
import { Refused } from './server';
import { World, enroll, listed, person, prfOf, text } from './testing';

const channel = crypto.randomUUID();

async function texts(c: Client, w: World) {
  const opened = await c.read(channel, listed(w, channel));
  return listed(w, channel).map((m) => {
    const o = opened.get(m.id);
    return o?.state === 'open' ? o.payload.text : o?.state;
  });
}

test('a member adds each person; they write and read; a removed member reads nothing after', async () => {
  const w = new World();
  const alice = await person(w, 'alice laptop');
  const bob = await person(w, 'bob phone');
  w.members.set(channel, new Set([alice.userId, bob.userId]));

  await alice.device.send(channel, text('hello'));
  // Being a member of the channel lets nobody into its group: Alice adds
  // Bob, on her explicit action.
  expect(await bob.device.channel(channel)).toMatchObject({ ready: false });
  expect((await alice.device.channel(channel))?.waiting).toEqual([bob.userId]);
  await alice.device.invite(channel, bob.userId);
  await alice.device.send(channel, text('hello bob'));
  expect(await texts(bob.device, w)).toEqual(['beforeJoined', 'hello bob']);
  await bob.device.send(channel, text('hi alice'));
  expect(await texts(alice.device, w)).toEqual(['hello', 'hello bob', 'hi alice']);
  const carol = await person(w, 'carol');
  w.members.get(channel)?.add(carol.userId);
  await bob.device.invite(channel, carol.userId);
  await bob.device.send(channel, text('welcome carol'));
  expect((await texts(carol.device, w)).at(-1)).toBe('welcome carol');
  // Alice sees who added whom from the commits themselves.
  expect((await alice.device.channel(channel))?.log).toEqual([
    expect.objectContaining({ by: alice.userId, kind: 'added', userId: bob.userId, allowed: true }),
    expect.objectContaining({ by: bob.userId, kind: 'added', userId: carol.userId, allowed: true }),
  ]);

  w.members.get(channel)?.delete(bob.userId);
  await expect(bob.device.send(channel, text('still here?'))).rejects.toThrow();
  await alice.device.send(channel, text('bob is gone'));
  expect(w.strays(channel)).toEqual([]);
  w.members.get(channel)?.add(bob.userId);
  // Back in the channel, Bob is not back in its group until a member adds
  // him again; what was said meanwhile stays shut to his device.
  expect(await bob.device.channel(channel)).toMatchObject({ ready: false });
  await alice.device.invite(channel, bob.userId);
  await alice.device.send(channel, text('welcome back'));
  const seen = await texts(bob.device, w);
  expect(seen.slice(1, 4)).toEqual(['hello bob', 'hi alice', 'welcome carol']);
  expect(seen[4]).not.toBe('bob is gone');
  expect(seen[5]).toBe('welcome back');
});

test('a new device of a person reads the history from the backup', async () => {
  const w = new World();
  const alice = await person(w, 'alice laptop');
  const bob = await person(w, 'bob');
  w.members.set(channel, new Set([alice.userId, bob.userId]));
  await alice.device.send(channel, text('one'));
  await alice.device.invite(channel, bob.userId);
  await bob.device.send(channel, text('two'));
  expect(await texts(alice.device, w)).toEqual(['one', 'two']);

  const said = ['one', 'two'];
  for (const by of [{ code: alice.keys.code }, { prf: alice.prf }]) {
    await expect(
      account.recover(alice.server, { code: 'AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA' }),
    ).rejects.toThrow();
    const opened = await account.recover(alice.server, by);
    const phone = await enroll(alice.server, {
      userId: alice.userId,
      identitySignKey: opened.identity.signKey,
      backup: opened.backup,
      name: 'alice phone',
    });
    await phone.trust.restore(opened.pins);
    await phone.restore(opened.messages);
    // A further device of someone in the group joins it by itself.
    expect(await texts(phone, w)).toEqual(said);
    said.push(`after ${String(said.length)}`);
    await bob.device.send(channel, text(said.at(-1) ?? ''));
    expect(await texts(phone, w)).toEqual(said);
  }
  expect(w.recovered).toEqual([`${alice.userId}:recoveryCode`, `${alice.userId}:passkey`]);
  // Every device stored the messages it opened; the backup keeps each once.
  const entries = w.entries.get(alice.userId) ?? [];
  expect(new Set(entries.map((e) => e.dedupe)).size).toBe(entries.length);
});

test('a renewed recovery code makes a new backup key: old factors open nothing', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  w.members.set(channel, new Set([alice.userId]));
  await alice.device.send(channel, text('kept'));
  const lost = prfOf();
  await account.addPasskey(alice.server, alice.keys.backup, lost);
  const renewed = await account.rotate(alice.server, alice.keys.backup, alice.prf);
  await expect(account.recover(alice.server, { code: alice.keys.code })).rejects.toThrow();
  await expect(account.recover(alice.server, { prf: lost })).rejects.toThrow();
  const opened = await account.recover(alice.server, { code: renewed.code });
  expect(opened.identity.publicKey).toEqual(alice.keys.identity.publicKey);
  expect(opened.messages.map((m) => m.payload.text)).toEqual(['kept']);
  // Only the new generation's entries are left; the old key's are gone.
  expect(new Set((w.entries.get(alice.userId) ?? []).map((e) => e.generation))).toEqual(
    new Set([renewed.backup.generation]),
  );
  // A removed passkey is retired the same way, confirmed with another one.
  const other = prfOf();
  await account.addPasskey(alice.server, renewed.backup, other);
  const again = await account.removePasskey(
    alice.server,
    renewed.backup,
    alice.prf.credentialId,
    other,
  );
  await expect(account.recover(alice.server, { prf: alice.prf })).rejects.toThrow();
  await expect(account.recover(alice.server, { code: renewed.code })).rejects.toThrow();
  expect((await account.recover(alice.server, { code: again.code })).messages).toHaveLength(1);
});

test('a device without its owner’s certificate is never admitted', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  w.members.set(channel, new Set([alice.userId, bob.userId]));
  // The server (or whoever holds it) registers a device for Bob with a key
  // Bob's identity key never signed.
  const forged = await bob.server.registerDevice({
    name: 'ghost',
    signatureKey: crypto.getRandomValues(new Uint8Array(32)),
    certificate: new Uint8Array(64),
  });
  await alice.device.send(channel, text('first'));
  await alice.device.invite(channel, bob.userId);
  expect([...(w.groups.get(channel)?.seats ?? [])]).not.toContain(forged.id);
  expect([...(w.groups.get(channel)?.seats ?? [])]).toContain(bob.device.device.deviceId);
});

test('a message whose answer was lost reads here, and sent again posts once', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  w.members.set(channel, new Set([alice.userId]));
  await alice.device.send(channel, text('one'));
  const postSealed = alice.server.postSealed.bind(alice.server);
  const lost = vi.spyOn(alice.server, 'postSealed').mockImplementationOnce(async (id, m) => {
    await postSealed(id, m);
    throw new Error('timed out');
  });
  await expect(alice.device.send(channel, text('two'))).rejects.toThrow('timed out');
  const read = async () =>
    [...(await alice.device.read(channel, listed(w, channel))).values()].map((o) =>
      o.state === 'open' ? [o.payload.text, o.sender.verified] : o.state,
    );
  // Before anything read it, the same message again is the one posted.
  const id = await alice.device.send(channel, text('two'));
  expect(w.messages.map((m) => m.id)).toContain(id);
  expect(w.messages).toHaveLength(2);
  expect(await read()).toEqual([
    ['one', true],
    ['two', true],
  ]);

  // Listed without another try, it reads too; the same words sent after
  // that are a message of their own.
  lost.mockImplementationOnce(async (channelId, m) => {
    await postSealed.call(alice.server, channelId, m);
    throw new Error('timed out');
  });
  await expect(alice.device.send(channel, text('three'))).rejects.toThrow('timed out');
  expect((await read()).at(-1)).toEqual(['three', true]);
  await alice.device.send(channel, text('three'));
  expect((await read()).slice(-2)).toEqual([
    ['three', true],
    ['three', true],
  ]);
});

test('a message that never arrived goes under a new id once its own is too old', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  w.members.set(channel, new Set([alice.userId]));
  const post = vi.spyOn(alice.server, 'postSealed');
  post.mockRejectedValueOnce(new Error('timed out'));
  await expect(alice.device.send(channel, text('one'))).rejects.toThrow('timed out');
  const old = post.mock.lastCall?.[1].id;
  post.mockRejectedValueOnce(new Refused(400, 'id: a UUIDv7 of now'));
  const id = await alice.device.send(channel, text('one'));
  expect(post.mock.calls.at(-2)?.[1].id).toBe(old);
  expect(id).not.toBe(old);
  expect(w.messages.map((m) => m.id)).toEqual([id]);
});

test('the first message makes the group; an outsider writes nothing', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const mallory = await person(w, 'mallory');
  w.members.set(channel, new Set([alice.userId]));
  await expect(mallory.device.send(channel, text('let me in'))).rejects.toThrow();
  await alice.device.send(channel, text('first'));
  expect(w.groups.get(channel)?.epoch).toBe(0);
  expect(w.messages.map((m) => m.channelId)).toEqual([channel]);
});

test('a device whose KeyPackages ran out is added by its last resort, again and again', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  w.packages.set(bob.device.device.deviceId, []);
  for (const c of [crypto.randomUUID(), crypto.randomUUID()]) {
    w.members.set(c, new Set([alice.userId, bob.userId]));
    await alice.device.send(c, text('opening'));
    await alice.device.invite(c, bob.userId);
    await alice.device.send(c, text(`for bob in ${c}`));
    const opened = await bob.device.read(c, listed(w, c));
    expect(opened.get(listed(w, c).at(-1)?.id ?? '')).toMatchObject({ state: 'open' });
  }
});
