// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Link previews' part of the mock server: the author removing one. The
// previews themselves come with chat's seed.
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { me, state as chat } from '../../chat/mocks/chatState';
import { problem } from '../../../mocks/problem';

export const handlers = [
  http.delete('/messages/{messageId}/previews/{position}', ({ params, response }) => {
    const m = chat.messages.find((x) => x.id === params.messageId);
    if (!m) return response('default').json(problem(404), { status: 404 });
    if (m.authorId !== me()) return response('default').json(problem(403), { status: 403 });
    const position = Number(params.position);
    const previews = (m.previews ?? []).filter((p) => p.position !== position);
    if (previews.length === 0) delete m.previews;
    else m.previews = previews;
    mockRealtime.emit(`channel:${m.channelId}`, {
      type: 'message.previewed',
      channelId: m.channelId,
      messageId: m.id,
    });
    return response(204).empty();
  }),
];
