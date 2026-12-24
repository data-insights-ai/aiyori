// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { invitationCount } from './invitations';

test('one invitation for two channels counts once', () => {
  const parts = [{ invitationIds: ['i1', 'i2'] }, { invitationIds: ['i1'] }, {}];
  expect(invitationCount(parts)).toBe(2);
});
