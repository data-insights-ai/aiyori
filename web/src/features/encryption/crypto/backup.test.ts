// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { newRecoveryCode, recoveryBytes, unwrapWithCode, wrapWithCode } from './backup';
import { openFile, sealFile } from './payload';

test('a recovery code reads back however it is typed', async () => {
  const code = newRecoveryCode();
  expect(code).toMatch(/^([0-9A-HJKMNP-TV-Z]{4}-){7}[0-9A-HJKMNP-TV-Z]{4}$/);
  const key = crypto.getRandomValues(new Uint8Array(32));
  const wrapped = await wrapWithCode(key, code);
  const typed = code.toLowerCase().replace(/-/g, ' ').replace(/1/g, 'l').replace(/0/g, 'o');
  expect(Array.from(await unwrapWithCode(wrapped, typed))).toEqual(Array.from(key));
  expect(recoveryBytes('too short')).toBeUndefined();
  expect(recoveryBytes('U'.repeat(32))).toBeUndefined();
});

test('a file opens only with its key', async () => {
  const plain = new TextEncoder().encode('quarterly numbers');
  const sealed = await sealFile(plain);
  expect(Array.from(await openFile(sealed.bytes, sealed.key))).toEqual(Array.from(plain));
  const other = await sealFile(plain);
  await expect(openFile(sealed.bytes, other.key)).rejects.toThrow();
});
