// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeIcon, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { onlineManager } from '@tanstack/react-query';
import { RefreshCwOff } from 'lucide-react';
import { useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { realtimeDown } from './status';

/** "Live updates paused" while realtime cannot reach the server but the
 * browser is online (offline, the offline notice says enough), in a
 * status region of its own. */
export function RealtimeNotice() {
  const { t } = useTranslation();
  const down = useSyncExternalStore(realtimeDown.subscribe, realtimeDown.get);
  const online = useSyncExternalStore(
    (listener) => onlineManager.subscribe(listener),
    () => onlineManager.isOnline(),
  );
  return (
    <div className="worker-notices" role="status">
      {down && online && (
        <Notice tone="warn">
          <NoticeIcon>
            <RefreshCwOff />
          </NoticeIcon>
          <NoticeText>
            <NoticeTitle>{t('app.realtimeDown.title')}</NoticeTitle>
            <NoticeBody>{t('app.realtimeDown.body')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
    </div>
  );
}
