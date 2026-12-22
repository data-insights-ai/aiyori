// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { endAccount, sameAccount } from './accountTime';

test('what one account began gives nothing once it ended, failed or not', async () => {
  const done = sameAccount(Promise.resolve('done'));
  const failed = sameAccount(Promise.reject(new Error('refused')));
  endAccount();
  await expect(done).rejects.toThrow(/abort/i);
  await expect(failed).rejects.toThrow(/abort/i);
  await expect(sameAccount(Promise.resolve('next'))).resolves.toBe('next');
});
