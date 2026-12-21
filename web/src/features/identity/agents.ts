// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

type Agent = components['schemas']['Agent'];

/** Every agent the caller sees (listAgents), all pages at once, for the
 * parts that pick from them by runtime: hosted agents' settings, one's
 * own outside agents. */
export async function everyAgent(): Promise<Agent[]> {
  const out: Agent[] = [];
  let cursor: string | undefined;
  do {
    const { data, error, response } = await api.GET('/agents', {
      params: { query: { limit: 200, ...(cursor ? { cursor } : {}) } },
    });
    if (error) fail(error, response);
    out.push(...data.items);
    cursor = data.nextCursor;
  } while (cursor);
  return out;
}
