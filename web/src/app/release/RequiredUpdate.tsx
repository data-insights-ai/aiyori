// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter } from '@data-insights-ai/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { reloadLatest, requiredStore, settleServerRelease, typedText } from '../../worker/register';
import {
  healthQuery,
  incompatible,
  loadedRelease,
  noteReload,
  reloadTried,
  serverOlder,
} from './release';

/** The required update, while the server runs a release this page cannot
 * work with (ServerRelease). App.tsx mounts it outside every error
 * boundary, beside the offered update's dialog. */
export function RequiredUpdate({ reload = reloadLatest }: { reload?: () => Promise<void> }) {
  const required = useSyncExternalStore(requiredStore.subscribe, requiredStore.get);
  return required ? <RequiredDialog reload={reload} /> : null;
}

/**
 * Stays until the person reloads: no close button, and Escape and Back do
 * nothing (the design system's `dismissal="required"`); it never reloads
 * by itself. A composer's draft is saved as the page goes away
 * (useSavedDraft); other typed text the dialog says it loses.
 *
 * Reload asks the server once more first: a server that fits again (a
 * rollback undone) closes the dialog. Otherwise it notes the server and
 * this build, and loads the new release (reloadLatest). A page that comes
 * back as the same build got the old one again: the web image or the
 * worker has not caught up, and the dialog says to try again in a moment.
 * A server older than this page (the web deployed before the API) is
 * being updated: the dialog says that instead of an update that is done.
 */
function RequiredDialog({ reload }: { reload: () => Promise<void> }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const server = useQuery(healthQuery).data ?? '';
  const loaded = loadedRelease();
  // Read as it opens: the page behind is inert while it is open.
  const [typed] = useState(() => typedText());
  const [tried] = useState(() => reloadTried(server, loaded));
  const [busy, setBusy] = useState(false);
  const body = serverOlder(server, loaded)
    ? t('app.update.requiredUpdating')
    : tried
      ? t('app.update.requiredNotYet')
      : t('app.update.requiredBody');
  const reloadNow = async () => {
    setBusy(true);
    const now = await client.query({ ...healthQuery, staleTime: 0 }).catch(() => server);
    setBusy(false);
    if (!incompatible(now, loaded)) {
      settleServerRelease();
      return;
    }
    noteReload(now, loaded);
    await reload();
  };
  return (
    <Dialog
      open
      dismissal="required"
      onClose={() => undefined}
      title={t('app.update.requiredTitle')}
      placement="center"
    >
      <p>{body}</p>
      {typed && <p>{t('app.update.typedLost')}</p>}
      <DialogFooter>
        <Button variant="primary" loading={busy} onClick={() => void reloadNow()}>
          {t('app.update.reloadNow')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
