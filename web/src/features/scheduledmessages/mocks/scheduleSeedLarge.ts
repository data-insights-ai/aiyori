// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { sampleTexts } from '../../../mocks/scale';

type Draft = components['schemas']['Draft'];
type Scheduled = components['schemas']['ScheduledMessage'];
type Reminder = components['schemas']['Reminder'];
/** Where a draft is kept: a channel, or a thread in it. */
type Place = { channelId: string; threadRootId?: string };

/** What the server keeps of each at most (schedule.MaxDrafts,
 * MaxScheduled, MaxReminders). */
const caps = { drafts: 500, scheduled: 100, reminders: 200 };

/** The places a draft can be kept for in `channels` (the reader's, open to
 * posts): each channel, then each thread in them, none twice and none the
 * demo drafted already, as the server keeps one draft per place. */
function draftPlaces(channels: string[], drafted: Draft[]) {
  const key = (p: Place) => `${p.channelId}/${p.threadRootId ?? ''}`;
  const taken = new Set(drafted.map(key));
  const threads: Place[] = chat.messages
    .filter((m) => !m.threadRootId && !m.deleted && channels.includes(m.channelId))
    .map((m) => ({ channelId: m.channelId, threadRootId: m.id }));
  const all: Place[] = [...channels.map((channelId) => ({ channelId })), ...threads];
  return all.filter((p) => !taken.has(key(p)));
}

/** The large seed (scale.ts): drafts, scheduled messages and reminders (a
 * quarter due) up to what the server keeps, the demo's included, in the
 * reader's channels, so the lists show they page. */
export function seedLargeSchedule(
  into: { drafts: Draft[]; scheduled: Scheduled[]; reminders: Reminder[] },
  channels: string[],
  id: () => string,
  at: (minutes: number) => string,
) {
  const text = (n: number) => sampleTexts[n % sampleTexts.length] ?? '';
  const places = draftPlaces(channels, into.drafts).slice(0, caps.drafts - into.drafts.length);
  places.forEach((p, n) => {
    into.drafts.push({
      id: id(),
      ...p,
      markdown: text(n),
      snippet: text(n),
      updatedAt: at(-n * 13),
    });
  });
  for (let n = 0; into.scheduled.length < caps.scheduled; n += 1)
    into.scheduled.push({
      id: id(),
      channelId: channels[(n + 3) % channels.length] ?? '',
      markdown: text(n + 1),
      sendAt: at(60 * 24 + n * 90),
      state: 'scheduled',
      createdAt: at(-60),
      updatedAt: at(-60),
    });
  for (let n = 0; into.reminders.length < caps.reminders; n += 1) {
    const due = n % 4 === 0;
    into.reminders.push({
      id: id(),
      text: text(n + 2),
      remindAt: at(due ? -n : 60 * n),
      due,
      ...(due ? { dueAt: at(-n) } : {}),
      createdAt: at(-200),
    });
  }
}
