// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Node } from '@tiptap/pm/model';

import { Explained } from '../../../api/problem';
import { useKnownGroups } from '../../chat';
import { groupToken, isBroadcast, isGroup } from '../../chat/markdown';
import { useEntriesRead } from '../../people/directory';
import { mentionedIn, type NameOf } from '../together';

/** Reads the names of everyone a text mentions, disabled accounts too, to
 * write them into a text for good; fails, in words, when one cannot be
 * read now, rather than give the stand-in the screen shows meanwhile. */
export function useMentionedNames(): (text: Node) => Promise<NameOf> {
  const read = useEntriesRead();
  const groups = useKnownGroups();
  return async (text) => {
    const ids = mentionedIn(text);
    if (!groups && ids.some(isGroup)) throw new Explained('documents.standing.asNewNames');
    const people = await read(ids).catch(() => {
      throw new Explained('documents.standing.asNewNames');
    });
    return (id) => {
      if (isBroadcast(id)) return id;
      if (isGroup(id)) return groups?.find((g) => groupToken(g.id) === id)?.handle;
      return people.get(id)?.displayName;
    };
  };
}
