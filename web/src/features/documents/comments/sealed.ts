// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Comments of a sealed document: replies whose sealed part names the words
// they are about, which this device moves with the text.
import { useQuery } from '@tanstack/react-query';
import { useEffect, useMemo } from 'react';

import { everyPage } from '../../../api/client';
import { type Message, replyPage } from '../../chat';
import type { OpenDocument, OpenState } from '../encrypted';
import { documentKeys } from '../queries';
import { wordsBetween } from '../schema';
import { within } from '../sealed';
import type { DocumentCommentList } from './queries';

/** The most words shown of a comment's place, as the server's for a plain
 * document. */
const quoted = 200;

interface Written {
  id: string;
  version: number;
  range: [from: number, to: number];
  by: string;
  createdAt: string;
}

/** The replies of a document's thread that are comments on its text, by
 * what their senders sealed. */
async function written({ engine, of }: OpenDocument): Promise<Written[]> {
  const replies = await everyPage((at) =>
    replyPage(of.messageId, at.cursor === undefined ? undefined : { cursor: at.cursor }),
  );
  const sealed = replies.filter(
    (m): m is Message & { ciphertext: string } => m.ciphertext !== undefined && !m.deleted,
  );
  // Each device's messages open in the order it sent them.
  sealed.sort((a, b) => (a.id < b.id ? -1 : 1));
  const opened = await engine.read(
    of.channelId,
    sealed.map((m) => ({ id: m.id, threadRootId: of.messageId, ciphertext: m.ciphertext })),
  );
  return sealed.flatMap(({ id, createdAt }) => {
    const o = opened[id];
    if (o?.state !== 'open' || o.misplaced || !o.sender.verified) return [];
    const { comment } = o.payload;
    if (comment?.documentId !== of.id) return [];
    const { version, range } = comment;
    return [{ id, version, range, by: o.sender.userId, createdAt }];
  });
}

/** The comments on a sealed document with their words as they read now. */
export function useSealedComments(
  opened: { open: OpenDocument; state: OpenState } | undefined,
): DocumentCommentList | undefined {
  const { data } = useQuery({
    queryKey: [...documentKeys.sealedComments(opened?.open.of.channelId ?? ''), opened?.open.of.id],
    enabled: opened !== undefined,
    staleTime: 0,
    queryFn: () => (opened ? written(opened.open) : []),
  });
  const stood = opened?.state.shown.stood;
  const text = opened?.open.text;
  const version = stood?.held.version;
  useEffect(() => {
    // One written on a later version than this device has waits for it.
    if (text && data && version !== undefined) void text.place(data);
  }, [text, data, version]);
  return useMemo(() => {
    if (!data || !stood) return undefined;
    const { doc } = stood.held.text;
    const items = data.map(({ id, by, createdAt }) => {
      const range = stood.placed.ranges[id];
      const now = { messageId: id, version: stood.held.version, by, createdAt };
      if (!within(range, doc.content.size) || range[0] === range[1]) return now;
      const [from, to] = range;
      const quote = wordsBetween(doc, from, to).slice(0, quoted);
      return { ...now, range: { from, to }, quote };
    });
    return { version: stood.held.version, items };
  }, [data, stood]);
}
