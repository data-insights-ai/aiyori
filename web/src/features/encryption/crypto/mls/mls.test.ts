// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// joinByWelcome names the device that made the welcome by the key ts-mls
// verifies the welcome's GroupInfo with (welcomes.peopleOf trusts the
// tree on it); a ts-mls upgrade that verifies differently fails here.
import { unsafeTestingAuthenticationService } from 'ts-mls';

import * as mls from './mls';

async function device(): Promise<mls.DeviceKeys> {
  const pair = await (await mls.ciphersuite()).signature.keygen();
  return { userId: crypto.randomUUID(), deviceId: crypto.randomUUID(), ...pair };
}

async function welcomed(
  ctx: Awaited<ReturnType<typeof mls.contextOf>>,
  state: mls.Made['state'],
  to: mls.DeviceKeys,
) {
  const [kp] = await mls.keyPackages(to, 1);
  if (!kp) throw new Error('no KeyPackage');
  const { welcome } = await mls.commit(ctx, state, [kp.public], []);
  if (!welcome) throw new Error('no welcome');
  return mls.joinByWelcome(ctx, welcome, kp);
}

test('a welcome names the device that made it, not the group’s first', async () => {
  const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
  const [ada, bob, cyd] = [await device(), await device(), await device()];
  const { state } = await mls.newGroup(ctx, ada, crypto.randomUUID());
  const byAda = await welcomed(ctx, state, bob);
  expect(byAda.signer).toEqual(ada.publicKey);
  const byBob = await welcomed(ctx, byAda.state, cyd);
  expect(byBob.signer).toEqual(bob.publicKey);
  expect(byBob.signer).not.toEqual(ada.publicKey);
});
