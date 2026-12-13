// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A device's KeyPackages (docs/adr/0006): the public halves wait on the
// server for members to add the device by, the private halves here until a
// welcome uses one. Each is used once, but the last-resort one, which the
// server hands out when no other is left and which the device keeps.
import { fromBase64, toBase64 } from '../bytes';
import * as mls from './mls';
import type { Server } from '../server';
import { type Store, getJson, putJson } from '../store';

/** KeyPackages a device keeps on the server, besides its last resort. */
export const packagesKept = 10;

type Stored = { public: string; private: string; lastResort?: boolean };

export class Packages {
  constructor(
    private readonly server: Server,
    private readonly store: Store,
    private readonly device: mls.DeviceKeys,
  ) {}

  /** Uploads KeyPackages until the server keeps packagesKept, and a
   * last-resort one when the device has none. */
  async refill(kept: number) {
    const made = kept < packagesKept ? await mls.keyPackages(this.device, packagesKept - kept) : [];
    const hasLast = await getJson<boolean>(this.store, 'lastResort');
    const [last] = hasLast ? [] : await mls.keyPackages(this.device, 1, true);
    if (made.length === 0 && !last) return;
    for (const kp of [...made, ...(last ? [last] : [])])
      await putJson(this.store, `kp:${kp.ref}`, {
        public: toBase64(kp.public),
        private: toBase64(kp.private),
        ...(kp === last ? { lastResort: true } : {}),
      } satisfies Stored);
    await this.server.addKeyPackages(
      this.device.deviceId,
      made.map((kp) => kp.public),
      last?.public,
    );
    if (last) await putJson(this.store, 'lastResort', true);
  }

  /** The device's KeyPackage of one of the refs a welcome names. */
  async find(refs: string[]) {
    for (const ref of refs) {
      const kp = await getJson<Stored>(this.store, `kp:${ref}`);
      if (kp)
        return {
          ref,
          public: fromBase64(kp.public),
          private: fromBase64(kp.private),
          lastResort: kp.lastResort === true,
        };
    }
    return undefined;
  }

  /** A KeyPackage a welcome used: gone, and another made in its place; a
   * last-resort one stays, as the server hands it out again. */
  async used(kp: { ref: string; lastResort: boolean }) {
    if (kp.lastResort) return;
    await this.store.delete(`kp:${kp.ref}`);
    await this.refill(packagesKept - 1);
  }
}
