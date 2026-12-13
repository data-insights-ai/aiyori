// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { parseInvites } from './inviteRows';

test('pasted lines and CSV rows become invitations', () => {
  expect(
    parseInvites(
      'email,role\nada@example.org, admin\n\n"bob@example.org";member\ncarol@example.org',
      'member',
    ),
  ).toEqual([
    { email: 'ada@example.org', role: 'admin' },
    { email: 'bob@example.org', role: 'member' },
    { email: 'carol@example.org', role: 'member' },
  ]);
});
