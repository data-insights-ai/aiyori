// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { emit, id, notFound, member, state } from '../../scheduledmessages/mocks/laterState';
import { problem } from '../../../mocks/problem';

type Draft = components['schemas']['Draft'];

// Drafts of the mock server: the signed-in person's, in the later lists' state.

// A draft in a list: its snippet, not its text.
const listed = ({ id, channelId, threadRootId, snippet, updatedAt }: Draft): Draft => ({
  id,
  channelId,
  ...(threadRootId === undefined ? {} : { threadRootId }),
  snippet,
  updatedAt,
});

export const draftHandlers = [
  // As the server: a list of snippets, or the draft of one place in full.
  http.get('/drafts', ({ query, response }) => {
    const channelId = query.get('channelId');
    const threadRootId = query.get('threadRootId') ?? undefined;
    if (channelId === null) {
      const page = keysetPage(state.drafts.map(listed), (d) => d.updatedAt, query, {
        list: 'drafts',
        desc: true,
      });
      return page
        ? response(200).json(page)
        : response('default').json(problem(422), { status: 422 });
    }
    const items = state.drafts.filter(
      (d) => d.channelId === channelId && d.threadRootId === threadRootId,
    );
    return response(200).json({ items });
  }),
  http.put('/drafts', async ({ request, response }) => {
    const body = await request.json();
    const at = (d: Draft) => d.channelId === body.channelId && d.threadRootId === body.threadRootId;
    emit('drafts.changed', { channelId: body.channelId });
    if (body.markdown.trim() === '') {
      state.drafts = state.drafts.filter((d) => !at(d));
      return response(204).empty();
    }
    if (!member(body.channelId)) return response('default').json(problem(403), { status: 403 });
    const old = state.drafts.find(at);
    const draft: Draft = {
      id: old?.id ?? id(),
      channelId: body.channelId,
      ...(body.threadRootId === undefined ? {} : { threadRootId: body.threadRootId }),
      markdown: body.markdown.trimEnd(),
      snippet: Array.from(body.markdown.trimEnd()).slice(0, 200).join(''),
      updatedAt: new Date().toISOString(),
    };
    state.drafts = [...state.drafts.filter((d) => !at(d)), draft];
    return response(200).json(draft);
  }),
  http.delete('/drafts/{draftId}', ({ params, response }) => {
    const d = state.drafts.find((x) => x.id === params.draftId);
    if (!d) return response('default').json(problem(404), notFound);
    state.drafts = state.drafts.filter((x) => x !== d);
    emit('drafts.changed', { channelId: d.channelId });
    return response(204).empty();
  }),
];
