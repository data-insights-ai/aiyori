// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type * as account from '../account';
import { enroll, type person } from '.';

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
