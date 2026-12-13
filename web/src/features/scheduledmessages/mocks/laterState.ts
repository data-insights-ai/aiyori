// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { gone, notifyMe } from '../../notify/mocks/notifyState';
import { mockRealtime } from '../../../mocks/realtime';
import { addMessage, mayNotifyAll, me, state as chat } from '../../chat/mocks/chatState';
import { postingRefusal } from '../../chat/mocks/channelSettings';
import { seededLarge } from '../../../mocks/scale';
import { seedLargeSchedule } from './scheduleSeedLarge';

type Draft = components['schemas']['Draft'];
type Scheduled = components['schemas']['ScheduledMessage'];
type Reminder = components['schemas']['Reminder'];
type Proposal = components['schemas']['MessageProposal'];

// The later lists' state of the mock server: drafts, scheduled messages
// and reminders of the signed-in person, which those features' handlers
// share, and a scheduler that `pnpm dev:mock` runs every few seconds
// (browser.ts) and tests call as mockSchedulerTick.

export const state = {
  drafts: [] as Draft[],
  scheduled: [] as Scheduled[],
  reminders: [] as Reminder[],
  // Proposals of the person's service accounts; the demo starts with none.
  proposals: [] as Proposal[],
  next: 0,
};

export function id(): string {
  state.next += 1;
  return `0193a5d0-0000-7000-a000-${state.next.toString().padStart(12, '0')}`;
}

export const notFound = { status: 404 as const };
export const emit = (type: string, ids: Record<string, string>) => {
  mockRealtime.emit(`user:${me()}`, { type, ...ids });
};
export const member = (channelId: string) => chat.members.get(channelId)?.has(me()) === true;
const channel = (channelId: string) => chat.channels.find((c) => c.id === channelId);
export const future = (at: string) => new Date(at).getTime() > Date.now();
// As chat: @channel and @here only for whom the channel lets notify it.
export const refused = (channelId: string, markdown: string) => {
  const c = channel(channelId);
  return c !== undefined && /<@(channel|here)>/.test(markdown) && !mayNotifyAll(c);
};

// As chat: an announcement channel's reader posts nothing there but a
// reply that stays in its thread, while its readers reply.
export const notPoster = (channelId: string, threadRootId?: string, alsoInChannel?: boolean) => {
  const c = channel(channelId);
  const act = threadRootId === undefined || alsoInChannel === true ? 'post' : 'reply';
  return c !== undefined && postingRefusal(c, act) !== undefined;
};

/** Why chat would refuse to post m now, if it would. */
function failureOf(m: Scheduled): Scheduled['failure'] {
  const c = channel(m.channelId);
  if (!c || !member(c.id)) return 'access_lost';
  if (c.archived) return 'channel_archived';
  if (c.deactivated) return 'recipient_deactivated';
  if (notPoster(c.id, m.threadRootId, m.alsoInChannel)) return 'not_poster';
  return refused(c.id, m.markdown) ? 'notify_all_refused' : undefined;
}

/** Sends the due messages and delivers the due reminders, as the api's
 * scheduler does: refused messages fail with their reason. */
export function mockSchedulerTick(now = new Date()) {
  for (const m of state.scheduled.filter(
    (s) => s.state === 'scheduled' && new Date(s.sendAt) <= now,
  )) {
    const failure = failureOf(m);
    if (failure) {
      Object.assign(m, { state: 'failed', failure, updatedAt: now.toISOString() });
    } else {
      state.scheduled = state.scheduled.filter((s) => s !== m);
      const posted = addMessage(m.channelId, me(), m.markdown, {
        ...(m.threadRootId
          ? { threadRootId: m.threadRootId, alsoInChannel: m.alsoInChannel ?? false }
          : {}),
        ...(m.priority ? { priority: m.priority } : {}),
      });
      mockRealtime.emit(`channel:${m.channelId}`, {
        type: 'message.posted',
        channelId: m.channelId,
        messageId: posted.id,
        ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
      });
    }
    emit('scheduled-messages.changed', { scheduledMessageId: m.id });
  }
  for (const r of state.reminders.filter((x) => !x.due && new Date(x.remindAt) <= now)) {
    Object.assign(r, { due: true, dueAt: now.toISOString() });
    emit('reminder.due', { reminderId: r.id });
    // As the scheduler asks notify: the bell, the inbox and the alerts show it.
    const n = notifyMe('reminder', {
      ...(r.channelId ? { channelId: r.channelId } : {}),
      ...(r.messageId ? { messageId: r.messageId } : {}),
    });
    notified.set(r.id, n.id);
  }
}

// Each due reminder's notification, which done, dropped or snoozed reads.
const notified = new Map<string, string>();

export function settle(reminderId: string) {
  const n = notified.get(reminderId);
  if (n) gone(n);
  notified.delete(reminderId);
}

/** The demo's reminders: one due of a message in #engineering, one
 * waiting that an assistant set. */
function seedReminders(
  at: (minutes: number) => string,
  channelId: string | undefined,
  messageId: string | undefined,
) {
  state.reminders = [];
  if (messageId && channelId)
    state.reminders.push({
      id: id(),
      channelId,
      messageId,
      text: '',
      remindAt: at(-10),
      due: true,
      dueAt: at(-10),
      createdAt: at(-70),
    });
  state.reminders.push({
    id: id(),
    text: 'Prepare the retro',
    remindAt: at(20 * 60),
    due: false,
    createdAt: at(-5),
    setBy: '0193a5d0-0000-7000-8000-0000000000e1',
  });
}

/** Starts the schedule mock over with its demo; tests call it. */
export function resetScheduleMock() {
  notified.clear();
  state.next = 0;
  state.proposals = [];
  const now = Date.now();
  const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString();
  const named = (name: string) => chat.channels.find((c) => c.name === name);
  const general = named('general');
  const engineering = named('engineering');
  const design = named('design');
  const random = named('random');
  const first = chat.messages.find((m) => m.channelId === engineering?.id);
  state.drafts = design
    ? [
        {
          id: id(),
          channelId: design.id,
          markdown: 'Feedback on the sidebar: ',
          snippet: 'Feedback on the sidebar: ',
          updatedAt: at(-5),
        },
      ]
    : [];
  state.scheduled = [];
  if (general)
    state.scheduled.push({
      id: id(),
      channelId: general.id,
      markdown: 'Reminder: the **retro** starts at 10:00 in room 3.',
      sendAt: at(18 * 60),
      state: 'scheduled',
      createdAt: at(-60),
      updatedAt: at(-60),
    });
  if (random)
    state.scheduled.push({
      id: id(),
      channelId: random.id,
      markdown: 'Who is in for lunch?',
      sendAt: at(-30),
      state: 'failed',
      failure: 'access_lost',
      createdAt: at(-120),
      updatedAt: at(-30),
    });
  if (general)
    state.scheduled.push({
      id: id(),
      channelId: general.id,
      markdown: '<@channel> the office is closed on Friday.',
      sendAt: at(-45),
      state: 'failed',
      failure: 'notify_all_refused',
      createdAt: at(-180),
      updatedAt: at(-45),
    });
  seedReminders(at, engineering?.id, first?.id);
  if (seededLarge) {
    const mine = chat.channels.filter((c) => member(c.id) && !c.archived).map((c) => c.id);
    seedLargeSchedule(state, mine, id, at);
  }
}
