// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import type { Editor } from '@tiptap/core';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { Explained } from '../../../api/problem';
import { useCreateDocument } from '../queries';
import { bringTo } from '../together';
import { useMentionedNames } from './useMentionedNames';

/** The most characters of a title. */
const titleLength = 200;

/** Saves the text on screen as a new document of the same conversation and
 * opens it: for edits so old that the server can no longer move them
 * (docs/explanation/documents-and-polls.md, "How long a device may be away"). */
export function useAsNew(
  editor: Editor,
  {
    document,
    title,
    me,
  }: {
    document: { channelId: string };
    title: string;
    me: string;
  },
  /** The text is on its way, so the old document keeps none of it. */
  onSaved: () => void,
) {
  const { channelId } = document;
  const { t } = useTranslation();
  const navigate = useNavigate();
  const create = useCreateDocument(channelId);
  const namesIn = useMentionedNames();
  const named = (of: string) => t('documents.standing.asNewTitle', { title: of });
  // A second try writes into the document the first one made.
  const made = useRef<{ id: string }>(undefined);
  return useMutation({
    mutationFn: async () => {
      // Before anything is made: the names stay in the text for good.
      const nameOf = await namesIn(editor.state.doc);
      const short = Array.from(title).slice(0, titleLength - named('').length);
      made.current ??= await create.mutateAsync(named(short.join('')));
      // Read only now, with what was typed meanwhile.
      if (!(await bringTo(me, made.current.id, editor.state.doc, nameOf))) {
        throw new Explained('documents.standing.asNewFull');
      }
      return made.current;
    },
    onSuccess: ({ id }) => {
      onSaved();
      void navigate({
        to: '/channels/$channelId/documents/$documentId',
        params: { channelId, documentId: id },
        replace: true,
      });
    },
  });
}
