// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { emit, future, id, member, notFound, notPoster, refused, state } from './laterState';
import { problem } from '../../../mocks/problem';

type Scheduled = components['schemas']['ScheduledMessage'];

export const scheduledHandlers = [
  http.get('/scheduled-messages', ({ query, response }) => {
    const page = keysetPage(state.scheduled, (m) => m.sendAt, query, { list: 'scheduled' });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
  http.get('/schedule-summary', ({ response }) =>
    response(200).json({
      drafts: state.drafts.length,
      scheduled: state.scheduled.length,
      failed: state.scheduled.filter((m) => m.state === 'failed').length,
      dueReminders: state.reminders.filter((r) => r.due).length,
      draftChannelIds: [...new Set(state.drafts.map((d) => d.channelId))],
    }),
  ),
  http.post('/scheduled-messages', async ({ request, response }) => {
    const body = await request.json();
    if (
      !member(body.channelId) ||
      refused(body.channelId, body.markdown) ||
      notPoster(body.channelId, body.threadRootId, body.alsoInChannel)
    )
      return response('default').json(problem(403), { status: 403 });
    if (!future(body.sendAt)) return response('default').json(problem(422), { status: 422 });
    if (body.threadRootId !== undefined && body.priority)
      return response('default').json(problem(400), { status: 400 });
    const now = new Date().toISOString();
    const m: Scheduled = {
      id: id(),
      channelId: body.channelId,
      ...(body.threadRootId === undefined
        ? {}
        : { threadRootId: body.threadRootId, alsoInChannel: body.alsoInChannel ?? false }),
      ...(body.priority ? { priority: body.priority } : {}),
      ...(body.attachmentIds?.length ? { attachmentIds: body.attachmentIds } : {}),
      markdown: body.markdown.trimEnd(),
      sendAt: body.sendAt,
      state: 'scheduled',
      createdAt: now,
      updatedAt: now,
    };
    state.scheduled.push(m);
    emit('scheduled-messages.changed', { scheduledMessageId: m.id });
    return response(201).json(m);
  }),
  http.get('/scheduled-messages/{scheduledMessageId}', ({ params, response }) => {
    const m = state.scheduled.find((x) => x.id === params.scheduledMessageId);
    return m ? response(200).json(m) : response('default').json(problem(404), notFound);
  }),
  http.patch('/scheduled-messages/{scheduledMessageId}', async ({ params, request, response }) => {
    const m = state.scheduled.find((x) => x.id === params.scheduledMessageId);
    if (!m) return response('default').json(problem(404), notFound);
    const body = await request.json();
    if (body.sendAt !== undefined && !future(body.sendAt))
      return response('default').json(problem(422), { status: 422 });
    if (
      refused(m.channelId, body.markdown ?? m.markdown) ||
      notPoster(m.channelId, m.threadRootId, m.alsoInChannel)
    )
      return response('default').json(problem(403), { status: 403 });
    if (body.markdown !== undefined) m.markdown = body.markdown.trimEnd();
    if (body.sendAt !== undefined) {
      m.sendAt = body.sendAt;
      m.state = 'scheduled';
      delete m.failure;
    }
    m.updatedAt = new Date().toISOString();
    emit('scheduled-messages.changed', { scheduledMessageId: m.id });
    return response(200).json(m);
  }),
  http.delete('/scheduled-messages/{scheduledMessageId}', ({ params, response }) => {
    const m = state.scheduled.find((x) => x.id === params.scheduledMessageId);
    if (!m) return response('default').json(problem(404), notFound);
    state.scheduled = state.scheduled.filter((x) => x !== m);
    emit('scheduled-messages.changed', { scheduledMessageId: m.id });
    return response(204).empty();
  }),
];
