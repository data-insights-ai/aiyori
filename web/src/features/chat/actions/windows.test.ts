// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Message } from '../queries';
import { authorRights, withinWindow } from './windows';

test('the edit and delete windows count from posting', () => {
  const message = { createdAt: '2026-11-27T09:00:00Z' } as Message;
  const at = (iso: string) => new Date(iso).getTime();
  expect(withinWindow(message, 0, at('2030-01-01T00:00:00Z'))).toBe(true);
  expect(withinWindow(message, 10, at('2026-11-27T09:10:00Z'))).toBe(true);
  expect(withinWindow(message, 10, at('2026-11-27T09:10:01Z'))).toBe(false);
});

test('owners and admins delete their own message after the delete window', () => {
  const message = { createdAt: '2026-11-27T09:00:00Z' } as Message;
  const settings = { editWindowMinutes: 10, deleteWindowMinutes: 10 };
  const late = new Date('2026-11-27T09:30:00Z').getTime();
  expect(authorRights(message, settings, false, late)).toEqual({ edit: false, remove: false });
  expect(authorRights(message, settings, true, late)).toEqual({ edit: false, remove: true });
});
