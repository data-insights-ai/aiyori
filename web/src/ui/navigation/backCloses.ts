// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RouterHistory, useRouter } from '@tanstack/react-router';
import { useEffect, useEffectEvent } from 'react';

import { usePhoneLayout } from '../media';

/** On a phone, where a dialog covers the screen, Back (its button or
 * gesture) closes it and the page behind stays, as in the phone's apps. */
export function useBackCloses(close: () => void) {
  // Outside a router (a component's test) nothing goes back.
  const router = useRouter({ warn: false }) as { history: RouterHistory } | null;
  const phone = usePhoneLayout();
  const back = useEffectEvent(close);
  useEffect(() => {
    if (!router || !phone) return;
    return router.history.block({
      enableBeforeUnload: false,
      blockerFn: ({ action }) => {
        if (action !== 'BACK') return false;
        back();
        return true;
      },
    });
  }, [router, phone]);
}
