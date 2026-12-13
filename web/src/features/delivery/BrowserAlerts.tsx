// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Panel } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

type Permission = NotificationPermission | 'unsupported';

function current(): Permission {
  return typeof Notification === 'undefined' ? 'unsupported' : Notification.permission;
}

/** Whether this browser may show notifications while the tab is in the
 * background, and the button that asks. */
export function BrowserAlerts() {
  const { t } = useTranslation();
  const [permission, setPermission] = useState<Permission>(current);
  return (
    <Panel title={t('notify.browser.title')} heading={3}>
      <p>{t(`notify.browser.${permission}`)}</p>
      {permission === 'default' && (
        <Button
          variant="secondary"
          onClick={() => {
            void Notification.requestPermission().then(setPermission);
          }}
        >
          {t('notify.browser.ask')}
        </Button>
      )}
    </Panel>
  );
}
