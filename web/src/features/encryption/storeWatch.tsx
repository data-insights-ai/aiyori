// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';

import { useMe } from '../identity';
import { lostEngines, signedInAgain } from './engineClient';
import { encryptionKeys } from './keys';

/** Kept mounted by the signed-in frame: when the device's store vanished
 * while open, every encryption query reads again from the new engine,
 * which finds the device not set up, so the settings and an encrypted
 * channel offer to restore it from the key backup. So it does once the
 * server says the person is signed in after they forgot this device (a
 * sign-on back on a new page, a sign-out that failed: signedInAgain). */
export function StoreWatch() {
  const queryClient = useQueryClient();
  useEffect(
    () =>
      lostEngines.subscribe(() => {
        void queryClient.invalidateQueries({ queryKey: encryptionKeys.all });
      }),
    [queryClient],
  );
  const { data: me, dataUpdatedAt } = useMe();
  const userId = me?.id;
  useEffect(() => {
    if (userId !== undefined) signedInAgain(userId, dataUpdatedAt);
  }, [userId, dataUpdatedAt]);
  return null;
}
