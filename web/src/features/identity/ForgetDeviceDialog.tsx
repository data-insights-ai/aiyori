// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter } from '@data-insights-ai/ui';
import { useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import './forgetDevice.css';

/** The person's answer to losing what only this device holds: forget it
 * anyway, only sign out and keep it, or neither (cancel). */
export type LossAnswer = 'forget' | 'keep' | 'cancel';

// The one question signing out may ask, from outside React (the
// mutation's forgetters): the shells show it, wherever sign-out started.
let answer: ((a: LossAnswer) => void) | undefined;
const listeners = new Set<() => void>();

function notify() {
  for (const listener of listeners) listener();
}

const asking = {
  subscribe: (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  get: () => answer !== undefined,
};

/** Asks whether to forget this device although that loses what only it
 * holds; a question asked again cancels the one before. */
export function confirmForgetLoss(): Promise<LossAnswer> {
  answer?.('cancel');
  return new Promise((resolve) => {
    answer = (a) => {
      answer = undefined;
      notify();
      resolve(a);
    };
    notify();
  });
}

/** "Forget this device anyway?" while confirmForgetLoss waits. Escape,
 * the close button and Cancel leave the person signed in; only signing
 * out is a choice of its own. The design system's ConfirmDialog has two
 * answers, this question three (data-insights-ai/storybook#3). */
export function ForgetDeviceDialog() {
  const { t } = useTranslation();
  const open = useSyncExternalStore(asking.subscribe, asking.get);
  return (
    <Dialog
      open={open}
      placement="center"
      size="md"
      tone="danger"
      title={t('identity.forgetDevice.title')}
      closeLabel={t('ui.close')}
      onClose={() => answer?.('cancel')}
    >
      <p>{t('identity.forgetDevice.body')}</p>
      <ul className="forget-device-consequences">
        <li>{t('identity.forgetDevice.messages')}</li>
        <li>{t('identity.forgetDevice.listed')}</li>
      </ul>
      <DialogFooter>
        <Button variant="secondary" data-autofocus onClick={() => answer?.('cancel')}>
          {t('ui.cancel')}
        </Button>
        <Button variant="secondary" onClick={() => answer?.('keep')}>
          {t('identity.forgetDevice.keep')}
        </Button>
        <Button variant="danger" onClick={() => answer?.('forget')}>
          {t('identity.forgetDevice.confirm')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
