// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type * as account from '../account';
import { World, enroll, person, text } from '.';

/** Alice and Bob in the channels' groups, which Alice made. */
export async function two(...channels: string[]) {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  for (const c of channels) {
    w.members.set(c, new Set([alice.userId, bob.userId]));
    await alice.device.send(c, text('opening'));
    await alice.device.invite(c, bob.userId);
  }
  return { w, alice, bob };
}

/** A further device of the person, from the backup they opened, as the
 * engine enrolls it. */
export async function newDevice(
  p: Awaited<ReturnType<typeof person>>,
  opened: Awaited<ReturnType<typeof account.recover>>,
) {
  const device = await enroll(p.server, {
    userId: p.userId,
    identitySignKey: opened.identity.signKey,
    backup: opened.backup,
    name: 'phone',
  });
  await device.trust.pinSelf(p.userId, opened.identity.publicKey);
  await device.trust.restore(opened.pins);
  return device;
}
