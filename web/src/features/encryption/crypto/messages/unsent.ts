// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Messages on their way: MLS gives no sender its own message back, so a
// device keeps what it seals before it posts it. When the server's answer
// is lost the message may be posted all the same: listed, it shows from
// here, and sent again, it goes under the id it had, under which the
// server takes a message once.
import type { Payload } from '../payload';
import { ClockOff, Refused } from '../server';
import { type Store, getJson, putJson } from '../store';

interface Unsent<Extra> {
  payload: Payload;
  extra: Extra;
}

const key = (channelId: string, id = '') => `unsent:${channelId}:${id}`;

/** What a message says, without the id and count its device gave it. */
const said = ({ payload, extra }: Unsent<unknown>) =>
  JSON.stringify([{ ...payload, id: '', seq: 0 }, extra]);

export class UnsentMessages<Extra> {
  constructor(private readonly store: Store) {}

  keep(payload: Payload, extra: Extra) {
    return putJson(this.store, key(payload.channelId, payload.id), { payload, extra });
  }

  drop(channelId: string, id: string) {
    return this.store.delete(key(channelId, id));
  }

  /** Posts the message kept that says the same as this one again, under
   * the id it had; undefined when there is none, or its id is too old to
   * post now and it never was (sealed.go). */
  async again(payload: Payload, extra: Extra, post: (before: Payload) => Promise<string>) {
    const before = await this.like(payload, extra);
    if (!before) return undefined;
    try {
      return await post(before);
    } catch (e) {
      if (!(e instanceof Refused || e instanceof ClockOff)) throw e;
      await this.drop(before.channelId, before.id);
      return undefined;
    }
  }

  private async like(payload: Payload, extra: Extra): Promise<Payload | undefined> {
    const wanted = said({ payload, extra });
    for (const k of await this.store.keys(key(payload.channelId))) {
      const had = await getJson<Unsent<Extra>>(this.store, k);
      if (had && said(had) === wanted) return had.payload;
    }
    return undefined;
  }

  /** The payloads kept of a channel, by message id. */
  async of(channelId: string): Promise<Map<string, Payload>> {
    const out = new Map<string, Payload>();
    for (const k of await this.store.keys(key(channelId))) {
      const had = await getJson<Unsent<Extra>>(this.store, k);
      if (had) out.set(had.payload.id, had.payload);
    }
    return out;
  }
}
