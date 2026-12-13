// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Why a device cannot write in, or follow, a channel's group
// (membership.ts).

/** The group holds a device this client does not trust, and the server
 * refuses to let it be removed: the client writes nothing there. */
export class Untrusted extends Error {
  constructor(channelId: string, deviceIds: string[]) {
    super(
      `the group of ${channelId} holds devices this device does not trust: ${deviceIds.join(', ')}`,
    );
    this.name = 'Untrusted';
  }
}

/** The server does not hand out the commit that leads on from the
 * device's epoch: the device cannot follow the group. */
export class Stuck extends Error {
  constructor(channelId: string, epoch: number) {
    super(`the group of ${channelId} does not go on from epoch ${String(epoch)}`);
    this.name = 'Stuck';
  }
}
