// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { endAccount } from '../identity';
import { post, upload } from './sealing';

test('the key of a file uploaded as its person signed out is not kept', async () => {
  const uploading = upload('channel', new File(['plan'], 'plan.txt'), () => {
    endAccount();
    return Promise.resolve({ id: 'file' });
  });
  await expect(uploading).rejects.toThrow();
  await expect(post('channel', { markdown: '', attachmentIds: ['file'] })).rejects.toThrow(
    'encryption.message.plainFile',
  );
});
