// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useEntryLookup, useRemovedLookup } from './entries';

/** An account as everyone signed in sees it: name, initials, title, avatar. */
export type Person = components['schemas']['DirectoryEntry'];

/** Account id to its directory entry, looked up by id (`entries.ts`):
 * undefined while it loads, null for an id of no account. A disabled
 * account has one, marked `disabled`. */
export function usePersonLookup(): (id: string) => Person | null | undefined {
  return useEntryLookup();
}

/** Account id to its directory entry; "Removed account" for a deleted one,
 * "Someone" for one it does not list otherwise (a disabled account). */
export function usePeople() {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  const removed = useRemovedLookup();
  return (id: string): Person =>
    lookup(id) ?? {
      id,
      kind: 'person',
      displayName: t(removed(id) ? 'profile.removedAccount' : 'profile.unknownPerson'),
      addable: false,
      directable: false,
    };
}

/** Whether an account was deleted. */
export function useIsRemoved(): (id: string) => boolean {
  return useRemovedLookup();
}

/** Account id to the name of an enabled account; undefined for a disabled
 * or unknown one, which a mention or a notice does not reach. */
export function useNameLookup(): (id: string) => string | undefined {
  const lookup = usePersonLookup();
  return (id) => {
    const person = lookup(id);
    return person && !person.disabled ? person.displayName : undefined;
  };
}

/** Account id to display name, as usePeople names it. */
export function useNames() {
  const people = usePeople();
  return (id: string) => people(id).displayName;
}

/** What Avatar needs of a person. */
export function avatarOf(p: Person) {
  return { name: p.displayName, initials: p.initials, userId: p.id, version: p.avatarVersion };
}
