// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { state as chat } from '../../chat/mocks/chatState';
import {
  emit,
  future,
  id,
  notFound,
  settle,
  state,
} from '../../scheduledmessages/mocks/laterState';
import { problem } from '../../../mocks/problem';

type Reminder = components['schemas']['Reminder'];

export const reminderHandlers = [
  http.get('/reminders', ({ query, response }) => {
    const due = query.get('due');
    const asked =
      due === null ? state.reminders : state.reminders.filter((r) => r.due === (due === 'true'));
    const page = keysetPage(asked, (r) => r.remindAt, query, { list: `reminders:${due ?? ''}` });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
  http.post('/reminders', async ({ request, response }) => {
    const body = await request.json();
    const text = body.text?.trim() ?? '';
    const message = chat.messages.find((m) => m.id === body.messageId);
    if (
      (body.messageId !== undefined && !message) ||
      (!message && text === '') ||
      !future(body.remindAt)
    )
      return response('default').json(problem(422), { status: 422 });
    const r: Reminder = {
      id: id(),
      ...(message ? { channelId: message.channelId, messageId: message.id } : {}),
      text,
      remindAt: body.remindAt,
      due: false,
      createdAt: new Date().toISOString(),
    };
    state.reminders.push(r);
    emit('reminders.changed', { reminderId: r.id });
    return response(201).json(r);
  }),
  http.get('/reminders/{reminderId}', ({ params, response }) => {
    const r = state.reminders.find((x) => x.id === params.reminderId);
    return r ? response(200).json(r) : response('default').json(problem(404), notFound);
  }),
  http.patch('/reminders/{reminderId}', async ({ params, request, response }) => {
    const r = state.reminders.find((x) => x.id === params.reminderId);
    if (!r) return response('default').json(problem(404), notFound);
    const body = await request.json();
    if (body.remindAt !== undefined && !future(body.remindAt))
      return response('default').json(problem(422), { status: 422 });
    if (body.text !== undefined) r.text = body.text.trim();
    if (body.remindAt !== undefined) {
      settle(r.id);
      r.remindAt = body.remindAt;
      r.due = false;
      delete r.dueAt;
    }
    emit('reminders.changed', { reminderId: r.id });
    return response(200).json(r);
  }),
  http.delete('/reminders/{reminderId}', ({ params, response }) => {
    const r = state.reminders.find((x) => x.id === params.reminderId);
    if (!r) return response('default').json(problem(404), notFound);
    state.reminders = state.reminders.filter((x) => x !== r);
    settle(r.id);
    emit('reminders.changed', { reminderId: r.id });
    return response(204).empty();
  }),
];
