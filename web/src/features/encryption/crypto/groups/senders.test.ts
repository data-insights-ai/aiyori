// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Holding a leaf to its device's certified key costs no honest device its
// messages: one whose certificate comes late, one added and gone again
// while the reader was away, a person who left or reset their keys, a
// revoked device, and an epoch kept before leaves were kept with keys.
import * as account from '../account';
import { toBase64 } from '../bytes';
import * as mls from '../mls';
import { getJson, putJson } from '../store';
import { World, enroll, listed, person, prfOf, text } from '../testing';
import { newDevice } from '../testing/devices';
import { anyone, impostor, postAs } from '../testing/impostor';
import { revoke } from '../trust';
import { fingerprint } from '../trust/identity';

const c = crypto.randomUUID();
type Someone = Awaited<ReturnType<typeof person>>;

async function three() {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  const carol = await person(w, 'carol');
  w.members.set(c, new Set([alice.userId, bob.userId, carol.userId]));
  await alice.device.send(c, text('opening'));
  await alice.device.invite(c, bob.userId);
  await alice.device.invite(c, carol.userId);
  for (const p of [alice, bob, carol]) await p.device.read(c, listed(w, c));
  return { w, alice, bob, carol };
}

const secondDevice = async (p: Someone) =>
  newDevice(p, await account.recover(p.server, { prf: p.prf }));

const remove = async (p: Someone, d: { deviceId: string; publicKey: Uint8Array }) =>
  p.server.removeDevice(d.deviceId, await revoke(p.keys.identity.signKey, p.userId, d.publicKey));

const shown = async (p: Someone, w: World, id: string) =>
  (await p.device.read(c, listed(w, c))).get(id);

const open = (t: string, verified: boolean) => ({
  state: 'open',
  payload: { text: t },
  sender: { verified },
});

test('messages and ballots of a device whose certificate comes late count once it is here', async () => {
  const { w, alice, bob } = await three();
  const pollId = await alice.device.send(
    c,
    { text: 'Lunch?', files: [], poll: { options: ['Pizza', 'Sushi'], multiple: false } },
    { sealedPoll: { votes: 'final' } },
  );
  const phone = await secondDevice(bob);
  const one = await phone.send(c, text('one'));
  const two = await phone.send(c, text('two'));
  await phone.ballots.cast(c, pollId, ['1'], false);
  const old = await bob.device.send(c, text('from the laptop'));
  w.hidden.add(phone.device.deviceId);
  const poll = w.messages.find((m) => m.id === pollId)?.ciphertext ?? new Uint8Array();
  const votes = () =>
    alice.device.ballots.open(
      c,
      { id: pollId, ciphertext: toBase64(poll), options: 2, multiple: false },
      (w.ballots.get(pollId) ?? []).map((b) => ({ ...b, ciphertext: toBase64(b.ciphertext) })),
    );
  expect(await shown(alice, w, one)).toEqual({ state: 'notYet' });
  expect(await shown(alice, w, old)).toMatchObject(open('from the laptop', true));
  expect(await votes()).toMatchObject([{ state: 'dropped' }]);
  w.hidden.clear();
  expect(await shown(alice, w, one)).toMatchObject(open('one', true));
  expect(await shown(alice, w, two)).toMatchObject(open('two', true));
  expect(await votes()).toMatchObject([{ state: 'counted', choice: ['1'] }]);
});

test('a device revoked while the reader was away still shows, trusted where they knew it', async () => {
  const { w, alice, bob } = await three();
  const known = await bob.device.send(c, text('laptop'));
  const phone = await secondDevice(bob);
  const never = await phone.send(c, text('phone'));
  await remove(bob, phone.device);
  await remove(bob, bob.device.device);
  expect(await shown(alice, w, known)).toMatchObject(open('laptop', true));
  // Alice never saw the phone certified, but Bob's own key revoked it.
  expect(await shown(alice, w, never)).toMatchObject(open('phone', false));
});

test('a person who came and left while the reader was away still shows', async () => {
  const { w, alice, bob } = await three();
  const dave = await person(w, 'dave');
  w.members.get(c)?.add(dave.userId);
  await bob.device.invite(c, dave.userId);
  const id = await dave.device.send(c, text('hello'));
  w.members.get(c)?.delete(dave.userId);
  expect(await shown(alice, w, id)).toMatchObject(open('hello', false));
});

test('a person who reset their keys shows unverified until their new key is accepted', async () => {
  const { w, alice, bob, carol } = await three();
  const before = await bob.device.send(c, text('before'));
  const keys = await account.setUp(bob.server, prfOf(), true);
  const renewed = await enroll(bob.server, {
    userId: bob.userId,
    identitySignKey: keys.identity.signKey,
    backup: keys.backup,
    name: 'renewed',
  });
  await renewed.trust.pinSelf(bob.userId, keys.identity.publicKey);
  // Carol compared the new key already; her device brings Bob's in.
  const shownKey = await fingerprint(keys.identity.publicKey);
  await carol.device.read(c, listed(w, c));
  await carol.device.trust.accept(bob.userId, shownKey);
  await carol.device.send(c, text('bob is back'));
  const first = await renewed.send(c, text('first'));
  expect(await shown(alice, w, before)).toMatchObject(open('before', true));
  expect(await shown(alice, w, first)).toMatchObject(open('first', false));
  await alice.device.trust.accept(bob.userId, shownKey);
  const second = await renewed.send(c, text('second'));
  expect(await shown(alice, w, second)).toMatchObject(open('second', true));
});

test('an epoch kept without its leaves’ keys takes them from the group', async () => {
  const { w, alice, bob, carol } = await three();
  const honest = await bob.device.send(c, text('honest'));
  const i = await impostor(w, c, bob.device.device);
  const forged = await postAs(w, c, i.state, { authorId: bob.userId, text: 'forged' });
  await alice.device.channel(c);
  for (const key of await alice.store.keys(`leaves:${c}:`)) {
    const kept = (await getJson<{ signatureKey?: string }[]>(alice.store, key)) ?? [];
    for (const l of kept) delete l.signatureKey;
    await putJson(alice.store, key, kept);
  }
  expect(await shown(alice, w, honest)).toMatchObject(open('honest', true));
  expect(await shown(alice, w, forged.id)).toEqual({ state: 'notYet' });
  expect(await shown(carol, w, honest)).toMatchObject(open('honest', true));
});

test('a message of an earlier generation is held to the key as well', async () => {
  const { w, alice, bob, carol } = await three();
  const i = await impostor(w, c, bob.device.device);
  const forged = await postAs(w, c, i.state, { authorId: bob.userId, text: 'forged' });
  await restarted(w, alice);
  const after = await alice.device.send(c, text('after the reset'));
  expect(await shown(carol, w, after)).toMatchObject(open('after the reset', true));
  expect(await shown(carol, w, forged.id)).toEqual({ state: 'notYet' });
});

/** Carol is no member any more, as only Alice's roster tells. */
function leftFor(alice: Someone, carol: Someone, claims: { epoch?: number }) {
  const honest = alice.server.group.bind(alice.server);
  alice.server.group = async (channelId) => {
    const roster = await honest(channelId);
    return (
      roster && {
        ...roster,
        ...claims,
        members: roster.members.filter((m) => m.userId !== carol.userId),
      }
    );
  };
}

test('an epoch the server once claims for a leave makes no later epoch the person’s', async () => {
  const { w, alice, bob, carol } = await three();
  const claims: { epoch?: number } = { epoch: 1000 };
  leftFor(alice, carol, claims);
  await alice.device.read(c, listed(w, c)).catch(() => undefined);
  delete claims.epoch;
  const last = await carol.device.send(c, text('last'));
  expect(await shown(alice, w, last)).toMatchObject(open('last', true));
  for (const name of ['dave', 'erin']) {
    const p = await person(w, name);
    w.members.get(c)?.add(p.userId);
    await bob.device.invite(c, p.userId);
    const later = await carol.device.send(c, text(name));
    expect(await shown(alice, w, later)).toMatchObject(open(name, false));
  }
});

/** Alice starts the channel's next group. */
async function restarted(w: World, alice: Someone) {
  const at = (w.groups.get(c)?.epoch ?? 0) - 1;
  await alice.server.skipCommit(c, at, alice.device.device.deviceId);
  await alice.device.restart(c);
}

test('what a person wrote before they left stays theirs in the next group, unless their key revokes it', async () => {
  const { w, alice, bob, carol } = await three();
  const one = await carol.device.send(c, text('one'));
  const two = await carol.device.send(c, text('two'));
  w.members.get(c)?.delete(carol.userId);
  await restarted(w, alice);
  expect(
    (
      await alice.device.read(
        c,
        listed(w, c).filter((m) => m.id === one),
      )
    ).get(one),
  ).toMatchObject(open('one', true));
  await remove(carol, carol.device.device);
  // The server tells the revocations of a channel's members.
  w.members.get(c)?.add(carol.userId);
  expect(await shown(bob, w, two)).toMatchObject(open('two', false));
});

test('who left and moves the old group on by themselves after a reset is not in it there', async () => {
  const { w, alice, carol } = await three();
  const state = mls.decodeState((await carol.store.get(`group:${c}`)) ?? new Uint8Array());
  const epoch = Number(mls.epoch(state));
  w.members.get(c)?.delete(carol.userId);
  await restarted(w, alice);
  const { deviceId } = carol.device.device;
  const made = await mls.commit(await anyone(), state, [], []);
  const { commit, groupInfo } = made;
  const who = { deviceId, userId: carol.userId, added: [], removed: [], welcomes: [] };
  w.groups.get(c)?.left?.push({ epoch, commit, groupInfo, ...who });
  const m = await postAs(w, c, made.state, { authorId: carol.userId, text: 'still here' });
  expect(await shown(alice, w, m.id)).toMatchObject(open('still here', false));
});
