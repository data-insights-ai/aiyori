// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useSettled } from '../../../ui/settled';
import { useDirectorySearch } from '../../identity';

/** The shortest search the directory takes (identity.MinSearchLength). */
const minLength = 2;

/** The longest one the directory takes (listDirectory's q). */
export const maxPeopleSearch = 100;

/** Searches the directory for what is typed, once typing pauses and it
 * has at least two characters. */
export function usePeopleSearch(query: string, limit = 20) {
  const trimmed = query.trim().slice(0, maxPeopleSearch);
  const typed = trimmed.length < minLength ? '' : trimmed;
  const settled = useSettled(typed);
  const search = useDirectorySearch(settled, limit);
  return {
    people: settled === '' ? [] : (search.data ?? []),
    loading: typed !== '' && (typed !== settled || search.isFetching),
    error: search.error,
  };
}
