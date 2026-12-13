// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Dialog,
  DialogFooter,
  Notice,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { onlineManager } from '@tanstack/react-query';
import { WifiOff } from 'lucide-react';
import { useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { reloadInto, requiredStore, updateStore } from './register';

/** Whether the browser is online, as the query client sees it: queries
 * pause while it is not and go on when it is back. */
function useOnline(): boolean {
  return useSyncExternalStore(
    (listener) => onlineManager.subscribe(listener),
    () => onlineManager.isOnline(),
  );
}

/** "You are offline" while the connection is gone. Queries wait meanwhile
 * and realtime reconnects and refetches when it returns. */
export function OfflineNotice() {
  const { t } = useTranslation();
  if (useOnline()) return null;
  return (
    <Notice tone="warn">
      <NoticeIcon>
        <WifiOff />
      </NoticeIcon>
      <NoticeText>
        <NoticeTitle>{t('app.offline.title')}</NoticeTitle>
        <NoticeBody>{t('app.offline.body')}</NoticeBody>
      </NoticeText>
    </Notice>
  );
}

/** A new version asks once, in a dialog, so nobody has to find it: reload
 * now, or later from beside the version at the sidebar's foot or on the
 * You tab (AppVersion). No notice takes room above the page meanwhile.
 * While the server runs a release this page cannot work with, the
 * required update's dialog asks instead (RequiredUpdate). App.tsx mounts
 * it outside every error boundary, so it still asks when a page, a part
 * or the whole shell failed. */
export function UpdateDialog() {
  const { t } = useTranslation();
  const update = useSyncExternalStore(updateStore.subscribe, updateStore.get);
  const required = useSyncExternalStore(requiredStore.subscribe, requiredStore.get);
  const [later, setLater] = useState<ServiceWorker | 'reload' | null>(null);
  const open = !required && update !== null && update !== later;
  const close = () => {
    setLater(update);
  };
  return (
    <Dialog
      open={open}
      onClose={close}
      title={t('app.update.title')}
      closeLabel={t('ui.close')}
      placement="center"
    >
      <p>{t('app.update.body')}</p>
      <DialogFooter>
        <Button variant="secondary" onClick={close}>
          {t('app.update.later')}
        </Button>
        <Button
          variant="primary"
          onClick={() => {
            if (update) reloadInto(update);
          }}
        >
          {t('app.update.reloadNow')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/** The offline notice, polite to screen readers: it appears on its own. */
export function OfflineStatus() {
  return (
    <div className="worker-notices" role="status">
      <OfflineNotice />
    </div>
  );
}
