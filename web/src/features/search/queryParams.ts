// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type LiveBlockParams, only } from '../slots';

/** The parameters of the live block `query`: a question and how many
 * messages answer it, as searchWorkspace takes them. */
export interface QueryParams {
  q: string;
  limit?: number;
}

export const longestQuestion = 500;
export const mostHits = 20;

export function isQueryParams(p: LiveBlockParams): p is LiveBlockParams & QueryParams {
  const { q, limit } = p;
  return (
    only(p, ['q', 'limit']) &&
    typeof q === 'string' &&
    q.trim() !== '' &&
    q.length <= longestQuestion &&
    (limit === undefined ||
      (typeof limit === 'number' && Number.isInteger(limit) && limit >= 1 && limit <= mostHits))
  );
}
