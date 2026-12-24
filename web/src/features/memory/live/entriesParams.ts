// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isId, type LiveBlockParams, only } from '../../slots';
import type { ChannelEntry } from '../queries';

export const kinds = ['decision', 'question', 'actionItem'] as const;
export const states = ['proposed', 'confirmed'] as const;

/** What an `entries` block shows, as the server's schema has it: the
 * entries of a kind, or all, in a state, or those in effect. `open` leaves
 * out what is answered or done. */
export interface EntriesParams {
  channelId: string;
  kind?: (typeof kinds)[number];
  state?: (typeof states)[number];
  open?: boolean;
}

const optional = (value: unknown, of: readonly string[]) =>
  value === undefined || (typeof value === 'string' && of.includes(value));

export function isEntriesParams(p: LiveBlockParams): p is LiveBlockParams & EntriesParams {
  return (
    only(p, ['channelId', 'kind', 'state', 'open']) &&
    isId(p.channelId) &&
    optional(p.kind, kinds) &&
    optional(p.state, states) &&
    (p.open === undefined || typeof p.open === 'boolean')
  );
}

export function shows(p: EntriesParams, e: ChannelEntry): boolean {
  return (
    (p.kind === undefined || e.kind === p.kind) &&
    (p.state === undefined ? e.inEffect : e.state === p.state) &&
    !(p.open === true && e.closed)
  );
}
