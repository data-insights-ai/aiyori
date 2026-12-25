// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A leaf that names a member's device and signs with a key of its own
// (encryption's impostor.test.ts): what it seals into a document is nobody's.
// Each device stops there, answers with the text from before, and once the
// leaf is out of the group the document goes on.
import { toBase64 } from '../../encryption/crypto/bytes';
import { type EntryHead, boundTo, placed } from '../../encryption/crypto/documents/entry';
import { placeOf } from '../../encryption/crypto/groups';
import * as mls from '../../encryption/crypto/mls';
import { listed } from '../../encryption/crypto/testing';
import { type Impostor, anyone, impostor, slip } from '../../encryption/crypto/testing/impostor';
import { schemaNumber } from '../schemaNumber';
import type { Held } from './chain';
import { writeEdit } from './text';
import { Channel, type Person, reads, type } from './testing';

const leafOf = (i: Impostor, state = i.state) => {
  const own = toBase64(i.keys.publicKey);
  const found = mls.leaves(state).find((l) => toBase64(l.signatureKey) === own);
  if (!found) throw new Error('no leaf');
  return found.leaf;
};

/** The server lists an edit the impostor's leaf seals on what a device holds,
 * as sent by whom it names. */
async function editAs(channel: Channel, i: Impostor, { version, hash: previous, base }: Held) {
  const { channelId, documentId, listed: list } = channel;
  const ref = crypto.randomUUID();
  const entry = { kind: 'commit' as const, ref, schema: schemaNumber };
  const head: EntryHead = { ...entry, documentId, version, previous, others: [] };
  const place = placed(head, { ...placeOf(i.state), l: leafOf(i) });
  const plain = new TextEncoder().encode(writeEdit({ base, steps: [], title: 'Forged' }));
  const secret = await mls.epochSecret(i.state, 'document');
  const seal = await mls.sealUnder(secret, i.keys.signKey, boundTo(channelId, place), plain);
  const sealed = JSON.stringify({ ...place, ...seal });
  list.entries.push({ ...entry, version: version + 1, by: i.keys.userId, at: '', sealed });
}

/** A member's device takes the leaf out of the group. */
async function takesOut({ world, channelId }: Channel, by: Person, i: Impostor) {
  await by.device.read(channelId, listed(world, channelId));
  const kept = await by.store.get(`group:${channelId}`);
  if (!kept) throw new Error('not in the group');
  const state = mls.decodeState(kept);
  // Alice's own device may have taken out the leaf that named it.
  if (!mls.leaves(state).some((l) => toBase64(l.signatureKey) === toBase64(i.keys.publicKey)))
    return;
  const out = await mls.commit(await anyone(), state, [], [leafOf(i, state)]);
  const { deviceId } = by.device.device;
  slip(world, channelId, out.commit, { deviceId, groupInfo: out.groupInfo });
}

test.each(['Alice’s device', 'a device nobody certified'])(
  'an edit of a leaf that names %s with another key is nobody’s, and the document goes on',
  async (names) => {
    const { channel, people } = await Channel.with(['alice', 'bob', 'carol']);
    const [alice, bob, carol] = people as [Person, Person, Person];
    const a = channel.on(alice);
    const b = channel.on(bob);
    for (const d of [a, b]) await d.load();
    const held = b.shown().stood?.held;
    if (!held) throw new Error('no text');
    const named =
      names === 'Alice’s device'
        ? alice.device.device
        : { userId: carol.userId, deviceId: crypto.randomUUID() };
    const i = await impostor(channel.world, channel.channelId, named);
    await editAs(channel, i, held);
    // While the server keeps the leaf in the group nobody writes at all.
    await expect(b.heard()).rejects.toThrow();
    expect(b.shown().stop?.why).toBe('forged');
    expect(reads(b)).toEqual(['Plan', 'one']);
    await takesOut(channel, carol, i);
    for (const d of [b, a, b]) await d.heard(true);
    for (const d of [a, b]) {
      expect(d.shown().phase).toBe('following');
      expect(reads(d)).toEqual(['Plan', 'one']);
    }
    await type(a, ' and on').catch(() => type(a, ' and on'));
    await b.heard();
    expect(reads(b)).toEqual(['Plan', 'one and on']);
  },
);
