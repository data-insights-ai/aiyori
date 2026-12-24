// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { slot } from '../../slots';

const off = new Set<string>();

/** Switches the module that brings a kind of live block off, or on. */
export function mockLiveBlock(kind: string, on: boolean) {
  if (on) off.delete(kind);
  else off.add(kind);
}

export const resetLiveBlocks = () => {
  off.clear();
};

/** The kinds the installed features bring, so a feature that adds one
 * changes nothing here; the page reads only which are on. */
export const liveBlockHandlers = [
  http.get('/live-blocks', ({ response }) =>
    response(200).json({
      items: slot('liveBlocks').map(({ kind, most }) => ({
        kind,
        operation: kind,
        description: kind,
        params: { type: 'object' },
        most: most ?? 40,
        on: !off.has(kind),
      })),
    }),
  ),
];
