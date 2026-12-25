// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useRef } from 'react';

import { explained, useEngine, uuidV7 } from '../../encryption';
import { documentKeys } from '../queries';
import { documentSchema } from '../schema';
import { schemaNumber } from '../schemaNumber';
import { type Text, writeText } from '../sealed';

/** An empty text with a title. */
export const emptyText = (title: string): Text => ({
  title,
  doc: documentSchema.node('doc', null, [documentSchema.node('paragraph')]),
});

/** Creates a document in an encrypted conversation: its message and its
 * first text, both sealed on this device. */
export function useCreateSealed(channelId: string) {
  const engine = useEngine();
  const client = useQueryClient();
  // Tried again with the same text, it is the same document: the answer to
  // the first try may have been lost.
  const last = useRef({ plain: '', documentId: '', ref: '' });
  return useMutation({
    mutationFn: async (text: Text) => {
      if (!engine) throw new Error('nobody is signed in');
      const plain = writeText(text);
      if (last.current.plain !== plain)
        last.current = { plain, documentId: uuidV7(), ref: crypto.randomUUID() };
      const { documentId } = last.current;
      const content = { text: text.title, files: [], document: { id: documentId } };
      const document = { ...last.current, schema: schemaNumber };
      await engine.send(channelId, content, { document }).catch((e: unknown) => {
        throw explained(channelId, e);
      });
      return { id: documentId, channelId };
    },
    onSuccess: () => client.invalidateQueries({ queryKey: documentKeys.list(channelId) }),
  });
}
