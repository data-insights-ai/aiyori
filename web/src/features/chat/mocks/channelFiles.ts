// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { state } from './chatState';
import { pageInOrder } from '../../../mocks/keyset';

// A channel's files, as the server lists them: of messages that are not
// deleted, newest first, by the kind of their type.

type Kind = components['schemas']['ChannelFileKind'];

function kindOf(contentType: string): Kind {
  for (const k of ['image', 'video', 'audio'] as const)
    if (contentType.startsWith(`${k}/`)) return k;
  if (contentType === 'application/pdf' || contentType.startsWith('text/')) return 'document';
  return 'other';
}

export const channelFileHandlers = [
  http.get('/channels/{channelId}/files', ({ params, query, response }) => {
    if (!state.channels.some((c) => c.id === params.channelId))
      return response('default').json(
        { type: 'about:blank', title: 'Not Found', status: 404 },
        { status: 404 },
      );
    const kind = query.get('type');
    const text = (query.get('q') ?? '').toLowerCase();
    const sort = query.get('sort') ?? 'newest';
    const items = state.messages
      .filter((m) => m.channelId === params.channelId && !m.deleted)
      .flatMap((m) =>
        m.attachments.map((attachment) => ({
          attachment: { ...attachment, messageId: m.id },
          uploaderId: m.authorId,
        })),
      )
      .filter((f) => kind === null || kindOf(f.attachment.contentType) === kind)
      .filter((f) => f.attachment.name.toLowerCase().includes(text))
      .reverse();
    // The server's orders.
    if (sort === 'name') items.sort((a, b) => (a.attachment.name < b.attachment.name ? -1 : 1));
    if (sort === 'size') items.sort((a, b) => b.attachment.size - a.attachment.size);
    return response(200).json(pageInOrder(items, (file) => file.attachment.id, query));
  }),
];
