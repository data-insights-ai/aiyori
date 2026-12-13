// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test, vi } from 'vitest';

// Mock mode imports the lists' state for its scheduler (browser.ts) before
// the features' mocks load; their demo still belongs to chat's channels.
test('the lists for later start with their demo, whoever imports their state first', async () => {
  vi.resetModules();
  const later = await import('../features/scheduledmessages/mocks/laterState');
  const { mockHandlers } = await import('./handlers');
  await mockHandlers();
  expect(later.state.drafts.map((d) => d.snippet)).toEqual(['Feedback on the sidebar: ']);
  expect(later.state.scheduled.some((m) => m.failure === 'access_lost')).toBe(true);
  expect(later.state.reminders.some((r) => r.due)).toBe(true);
});
