// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockDocuments } from '../../documents/mocks/documents';
import { state as memory } from '../../memory/mocks/memory';

type SearchText = components['schemas']['SearchText'];
type Node = { type?: unknown; text?: unknown; content?: unknown };

/** What the search finds outside messages, before it is matched: the
 * blocks of the documents and the entries in effect. */
export type Kept = Omit<SearchText, 'rank' | 'snippet' | 'block'> & { blocks: string[] };

const textOf = (n: Node): string =>
  typeof n.text === 'string' ? n.text : ((n.content ?? []) as Node[]).map(textOf).join('');

/** The texts of the blocks of text, empty ones too, as the server counts them. */
const blocksOf = (n: Node): string[] =>
  n.type === 'paragraph' || n.type === 'heading' || n.type === 'codeBlock'
    ? [textOf(n)]
    : ((n.content ?? []) as Node[]).flatMap(blocksOf);

export const keptTexts = (): Kept[] => [
  ...mockDocuments().map(({ document: d, content }) => ({
    kind: 'document' as const,
    id: d.id,
    channelId: d.channelId,
    messageId: d.messageId,
    title: d.title,
    at: d.updatedAt,
    blocks: blocksOf(content),
  })),
  ...memory.entries
    .filter((e) => e.inEffect)
    .map((e) => ({
      kind: 'entry' as const,
      id: e.id,
      channelId: e.channelId,
      ...(e.messageId ? { messageId: e.messageId } : {}),
      entryKind: e.kind,
      at: e.updatedAt,
      blocks: [e.text],
    })),
];
