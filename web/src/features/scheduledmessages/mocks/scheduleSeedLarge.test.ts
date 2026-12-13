// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { seedLargeSchedule } from './scheduleSeedLarge';

type Draft = components['schemas']['Draft'];

const at = (minutes: number) => new Date(Date.UTC(2026, 10, 1) + minutes * 60_000).toISOString();

test('the large seed keeps one draft per channel or thread, within the server cap', () => {
  const channels = chat.channels.slice(0, 2).map((c) => c.id);
  const [first] = channels;
  if (!first) throw new Error('no channels');
  // More threads than the cap leaves room for, so it fills to the cap.
  const roots = Array.from({ length: 600 }, (_, n) => ({
    ...(chat.messages[0] as components['schemas']['Message']),
    id: `00000000-0000-7000-8000-${String(n).padStart(12, '0')}`,
    channelId: first,
  }));
  const kept = chat.messages;
  chat.messages = [...kept.filter((m) => m.threadRootId === undefined), ...roots];
  try {
    const demo: Draft = { id: 'demo', channelId: first, snippet: 'x', updatedAt: at(0) };
    const into = { drafts: [demo], scheduled: [], reminders: [] };
    let n = 0;
    seedLargeSchedule(into, channels, () => `id-${String((n += 1))}`, at);
    expect(into.drafts).toHaveLength(500);
    const places = into.drafts.map((d) => `${d.channelId}/${d.threadRootId ?? ''}`);
    expect(new Set(places).size).toBe(places.length);
    const rootIds = new Set(chat.messages.filter((m) => !m.threadRootId).map((m) => m.id));
    for (const d of into.drafts) {
      expect(channels).toContain(d.channelId);
      if (d.threadRootId !== undefined) expect(rootIds.has(d.threadRootId)).toBe(true);
    }
  } finally {
    chat.messages = kept;
  }
});
