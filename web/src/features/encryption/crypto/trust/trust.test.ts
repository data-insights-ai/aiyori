// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a device trusts ends only on its owner's word: a revocation signed
// by their identity key, their leaving the channel, or their key changing.
// A server that merely leaves a device out of the roster, or claims it
// revoked, ends nothing. Then the device counts only for the epochs it was
// trusted in, and never for adding devices now.

import type { MlsContext } from 'ts-mls';

import { certify, revoke } from './identity';
import { ciphersuite, credentialOf } from '../mls/mls';
import type { Roster } from '../server';
import { MemoryStore } from '../store';
import { type PinBackup, type PinRecords, mergePins } from './pins';
import { IdentityMoved, Trust, fingerprint } from './trust';

const channel = crypto.randomUUID();
const userId = crypto.randomUUID();

async function setting() {
  const sig = (await ciphersuite()).signature;
  const identity = await sig.keygen();
  const device = await sig.keygen();
  const id = crypto.randomUUID();
  const certificate = await certify(identity.signKey, userId, device.publicKey);
  const shown = { id, userId, signatureKey: device.publicKey, certificate };
  const roster = (
    epoch: number,
    o: {
      devices?: boolean;
      identityKey?: Uint8Array;
      member?: boolean;
      revocation?: Uint8Array;
    } = {},
  ): Roster => ({
    generation: 0,
    skipped: [],
    reported: false,
    epoch,
    groupInfo: new Uint8Array(),
    strays: [],
    revoked: o.revocation ? [{ ...shown, revocation: o.revocation }] : [],
    members:
      o.member === false
        ? []
        : [
            {
              userId,
              identityKey: o.identityKey ?? identity.publicKey,
              devices: o.devices === false ? [] : [shown],
            },
          ],
  });
  const item = { credential: credentialOf(userId, id), signaturePublicKey: device.publicKey };
  const leaf = { userId, deviceId: id, signatureKey: device.publicKey };
  return { sig, identity, device, id, roster, item, leaf };
}

const check = async (ctx: MlsContext, item: Awaited<ReturnType<typeof setting>>['item']) =>
  (await ctx.authService.validateCredentialBatch([[item]])).kind;

test('a device the roster leaves out or the server calls revoked stays trusted', async () => {
  const { sig, id, roster, item } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(1));
  const hidden = await trust.of(channel, roster(2, { devices: false }));
  expect(hidden.current.has(id)).toBe(true);
  const forged = await revoke((await sig.keygen()).signKey, userId, item.signaturePublicKey);
  const claimed = await trust.of(channel, roster(3, { devices: false, revocation: forged }));
  expect(claimed.current.has(id)).toBe(true);
  expect(await check(claimed.now, item)).toBe('ok');
});

test('a revocation signed by the identity key ends the trust from its epoch', async () => {
  const { identity, device, roster, item, leaf } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(1));
  const revocation = await revoke(identity.signKey, userId, device.publicKey);
  const later = await trust.of(channel, roster(3, { devices: false, revocation }));
  expect(later.current.size).toBe(0);
  // Revoked at epoch 3, it counts through epoch 2.
  expect(later.leaf(leaf, 2)).toBe('trusted');
  expect(later.leaf(leaf, 3)).toBe('untrusted');
  expect(later.leaf({ ...leaf, userId: 'someone else' }, 2)).toBe('none');
  expect(later.leaf({ ...leaf, signatureKey: identity.publicKey }, 2)).toBe('none');
  // Adding it now is refused.
  expect(await check(later.now, item)).toBe('error');
});

test('a revocation seen once holds when the server serves the device again, also on the person’s other devices', async () => {
  const { identity, device, id, roster } = await setting();
  let entries: PinRecords[] = [];
  const backup: PinBackup = {
    read: () => Promise.resolve(entries),
    write: (p) => {
      entries = [...entries, p];
      return Promise.resolve();
    },
  };
  const trust = new Trust(new MemoryStore(), backup);
  await trust.of(channel, roster(1));
  const revocation = await revoke(identity.signKey, userId, device.publicKey);
  await trust.of(channel, roster(2, { devices: false, revocation }));
  // The server lists the device again, its revocation left out.
  expect((await trust.of(channel, roster(3))).current.has(id)).toBe(false);
  const other = new Trust(new MemoryStore(), backup);
  expect((await other.of(channel, roster(3))).current.has(id)).toBe(false);
});

test('a person who leaves the channel takes their devices out of its trust', async () => {
  const { id, roster, leaf } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(4));
  const gone = await trust.of(channel, roster(4, { member: false }));
  // What it sealed before the group moved on stays theirs.
  expect(gone.leaf(leaf, 4)).toBe('trusted');
  expect(gone.leaf(leaf, 5)).toBe('untrusted');
  expect(gone.current.has(id)).toBe(false);
});

/** A device trusted at epoch 4, and its revocation, not served yet. */
async function toRevoke() {
  const s = await setting();
  const revokes = new Trust(new MemoryStore());
  await revokes.of(channel, s.roster(4));
  const revocation = await revoke(s.identity.signKey, userId, s.device.publicKey);
  return { ...s, revokes, revocation };
}

test('a device revoked or under a changed key ends an epoch earlier, also when its owner left', async () => {
  const { sig, roster, leaf, revokes, revocation } = await toRevoke();
  const revoked = await revokes.of(channel, roster(4, { member: false, revocation }));
  expect(revoked.leaf(leaf, 4)).toBe('untrusted');
  const changes = new Trust(new MemoryStore());
  await changes.of(channel, roster(4));
  await changes.of(channel, roster(4, { identityKey: (await sig.keygen()).publicKey }));
  const changed = await changes.of(channel, roster(4, { member: false }));
  expect(changed.leaf(leaf, 4)).toBe('untrusted');
});

test.each([4, 6])(
  'a device revoked or under a changed key at epoch %i, after its owner left at 4, loses that epoch too',
  async (later) => {
    const { sig, roster, leaf, revokes, revocation } = await toRevoke();
    const left = await revokes.of(channel, roster(4, { member: false }));
    expect(left.leaf(leaf, 4)).toBe('trusted');
    const revoked = await revokes.of(channel, roster(later, { member: false, revocation }));
    expect(revoked.leaf(leaf, 3)).toBe('trusted');
    expect(revoked.leaf(leaf, 4)).toBe('untrusted');
    // The person's other device accepted their new key.
    const { entries, laptop, phone } = twoDevices();
    const identityKey = (await sig.keygen()).publicKey;
    await laptop.of(channel, roster(4));
    await phone.of(channel, roster(4));
    await phone.of(channel, roster(4, { member: false }));
    await laptop.of(channel, roster(4, { identityKey }));
    await laptop.accept(userId, await fingerprint(identityKey));
    await phone.restore(entries);
    const changed = await phone.of(channel, roster(later, { member: false }));
    expect(changed.leaf(leaf, 3)).toBe('trusted');
    expect(changed.leaf(leaf, 4)).toBe('untrusted');
  },
);

test('a device that has yet to follow the group trusts who left no further than it was followed', async () => {
  const { identity, device, id, roster, leaf } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(2));
  const gone = await trust.of(channel, roster(4, { member: false }), 2);
  expect(gone.leaf(leaf, 3)).toBe('untrusted');
  expect(gone.leaving).toMatchObject([{ deviceId: id, through: 2, until: 4 }]);
  await gone.leaving[0]?.stayed(3);
  expect(gone.leaf(leaf, 3)).toBe('trusted');
  expect(gone.leaf(leaf, 4)).toBe('untrusted');
  const revocation = await revoke(identity.signKey, userId, device.publicKey);
  const revoked = await trust.of(channel, roster(4, { member: false, revocation }), 3);
  expect(revoked.leaving).toEqual([]);
});

test('a changed identity key ends the trust in every device of the person', async () => {
  const { sig, roster, leaf } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(1));
  const swapped = await sig.keygen();
  const after = await trust.of(channel, roster(2, { identityKey: swapped.publicKey }));
  expect(after.current.size).toBe(0);
  expect(after.leaf(leaf, 2)).toBe('untrusted');
  expect(await trust.changed()).toEqual([
    { userId, fingerprint: await fingerprint(swapped.publicKey) },
  ]);
  await expect(trust.accept(userId, '00000 00000')).rejects.toThrow(IdentityMoved);
  await trust.accept(userId, await fingerprint(swapped.publicKey));
  expect(await trust.changed()).toEqual([]);
});

/** A key backup the person's devices share. */
function shared() {
  const entries: PinRecords[] = [];
  const backup: PinBackup = {
    read: () => Promise.resolve([...entries]),
    write: (p) => {
      entries.push(p);
      return Promise.resolve();
    },
  };
  return { entries, backup };
}

/** Two devices of the reader sharing a key backup. */
function twoDevices() {
  const { entries, backup } = shared();
  return {
    entries,
    laptop: new Trust(new MemoryStore(), backup),
    phone: new Trust(new MemoryStore(), backup),
  };
}

test('a person is unverified until compared, and a new device starts from the backup', async () => {
  const { identity, roster } = await setting();
  const { entries, backup } = shared();
  const trust = new Trust(new MemoryStore(), backup);
  await trust.of(channel, roster(1));
  const shown = await fingerprint(identity.publicKey);
  expect(await trust.people('me')).toEqual([{ userId, fingerprint: shown, verified: false }]);
  await expect(trust.verify(userId, '00000')).rejects.toThrow(IdentityMoved);
  await trust.verify(userId, shown);
  expect((await trust.people('me'))[0]?.verified).toBe(true);
  // A server that shows the new device another key for the person gets
  // the warning, not a new pin.
  const fresh = new Trust(new MemoryStore());
  await fresh.restore(entries);
  expect((await fresh.people('me'))[0]?.verified).toBe(true);
  const other = (await (await ciphersuite()).signature.keygen()).publicKey;
  const t = await fresh.of(channel, roster(1, { identityKey: other }));
  expect(t.current.size).toBe(0);
  expect((await fresh.changed()).map((c) => c.userId)).toEqual([userId]);
});

test('two devices accepting key changes in turn keep the newest, whatever the server replays', async () => {
  const { sig, identity, roster } = await setting();
  const { entries, laptop, phone } = twoDevices();
  await laptop.of(channel, roster(1));
  await phone.of(channel, roster(1));
  const accept = async (t: Trust, epoch: number, key: Uint8Array) => {
    await t.of(channel, roster(epoch, { identityKey: key }));
    await t.accept(userId, await fingerprint(key));
  };
  // The laptop accepts the person's second key; the phone, which has not
  // seen it, can no longer mark the first one compared.
  const second = (await sig.keygen()).publicKey;
  await accept(laptop, 2, second);
  await expect(phone.verify(userId, await fingerprint(identity.publicKey))).rejects.toThrow(
    IdentityMoved,
  );
  // Then the phone accepts a third, and the laptop learns it before it
  // writes again.
  const third = (await sig.keygen()).publicKey;
  await accept(phone, 3, third);
  await expect(laptop.verify(userId, await fingerprint(second))).rejects.toThrow(IdentityMoved);
  const newest = [{ userId, fingerprint: await fingerprint(third), verified: true }];
  expect(await laptop.people('me')).toEqual(newest);
  // A new device that gets the entries reversed, the oldest replayed last,
  // trusts the third key, with no warning.
  const fresh = new Trust(new MemoryStore());
  await fresh.restore([...entries].reverse().concat(entries.slice(0, 1)));
  expect(await fresh.people('me')).toEqual(newest);
  expect(await fresh.changed()).toEqual([]);
});

test('two devices that pinned different keys for a person show the warning', async () => {
  const { sig, roster } = await setting();
  const { laptop, phone } = twoDevices();
  await laptop.of(channel, roster(1));
  // The server shows the phone another key for the person.
  const other = (await sig.keygen()).publicKey;
  const t = await phone.of(channel, roster(1, { identityKey: other }));
  expect(t.current.size).toBe(0);
  expect(await phone.changed()).toEqual([{ userId, fingerprint: await fingerprint(other) }]);
});

test('merging keeps a comparison and takes a key only on a higher count', () => {
  const a = { key: 'a', verified: true, accepted: 1 };
  expect(mergePins({ u: a }, { u: { ...a, verified: false } }).pins.u).toEqual(a);
  expect(mergePins({ u: a }, { u: { key: 'old', verified: true, accepted: 0 } }).pins.u).toEqual(a);
  expect(mergePins({ u: a }, { u: { key: 'b', verified: false, accepted: 1 } })).toEqual({
    pins: { u: a },
    conflicts: { u: 'b' },
  });
});

test('a key another device accepted ends the trust in the devices of the old one', async () => {
  const { sig, id, roster, leaf } = await setting();
  const { entries, laptop, phone } = twoDevices();
  await laptop.of(channel, roster(1));
  expect((await phone.of(channel, roster(1))).current.has(id)).toBe(true);
  // The laptop accepts the person's new key.
  const renewed = (await sig.keygen()).publicKey;
  await laptop.of(channel, roster(2, { identityKey: renewed }));
  await laptop.accept(userId, await fingerprint(renewed));
  // The phone takes it from the backup; the server lists the new key with
  // the device certified under the old one.
  await phone.restore(entries);
  const after = await phone.of(channel, roster(3, { identityKey: renewed }));
  expect(after.current.has(id)).toBe(false);
  expect(after.leaf(leaf, 2)).toBe('trusted');
  expect(after.leaf(leaf, 3)).toBe('untrusted');
});

test('a revocation counts from the epoch this device reached, not one the server claims', async () => {
  const { identity, device, roster, leaf } = await setting();
  const trust = new Trust(new MemoryStore());
  await trust.of(channel, roster(1));
  const revocation = await revoke(identity.signKey, userId, device.publicKey);
  // The server claims epoch 100 while this device processed epoch 3.
  const later = await trust.of(channel, roster(100, { devices: false, revocation }), 3);
  expect(later.leaf(leaf, 3)).toBe('trusted');
  expect(later.leaf(leaf, 4)).toBe('untrusted');
  expect(later.leaf(leaf, 99)).toBe('untrusted');
});
