// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The versions of a sealed document: the texts members' devices sealed
// whole, of those this device took and the server still lists.
import { useQuery } from '@tanstack/react-query';

import { api, everyPage } from '../../../api/client';
import { fail } from '../../../api/problem';
import { type OpenDocument, useSealedChange } from '../encrypted';
import { documentKeys } from '../queries';
import { readText, type Text } from '../sealed';
import type { Version } from './parts';

export interface SealedVersion extends Version {
  text: Text;
}

const listed = (documentId: string) =>
  everyPage(async (at) => {
    const { data, error, response } = await api.GET('/channel-documents/{documentId}/versions', {
      params: { path: { documentId }, query: { limit: 200, ...at } },
    });
    if (error) fail(error, response);
    return data;
  });

/** The newest first, each with its text and by whom it was sealed; what
 * the server no longer lists goes from this device too. */
export function useSealedVersions({ of, engine, state }: OpenDocument) {
  const newest = state().shown.stood?.held.snapshot.version ?? 0;
  return useQuery({
    queryKey: [...documentKeys.versions(of.id), 'sealed', newest],
    staleTime: 0,
    queryFn: async (): Promise<SealedVersion[]> => {
      const versions = await listed(of.id);
      const numbers = versions.map((v) => v.version);
      const kept = await engine.snapshots(of.channelId, of.id, numbers);
      return versions.flatMap(({ version, createdAt }) => {
        const own = kept.find((k) => k.version === version);
        const read = own && readText(own.plain);
        return own && read
          ? [
              {
                version,
                createdAt,
                authors: [own.sender.userId],
                text: { title: read.title, doc: read.doc },
              },
            ]
          : [];
      });
    },
  });
}

/** Makes the text that of a version, as an edit of this person's. */
export const useRestoreSealed = (open: OpenDocument) =>
  useSealedChange((doc: Text['doc']) => open.text.restore(doc));
