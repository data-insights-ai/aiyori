// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { PreferenceChoice } from '../PreferenceChoice';

/** What sends a message in the composer. */
export function ComposerSettings() {
  const { t } = useTranslation();
  return (
    <Panel title={t('preferences.composer')} heading={3}>
      <Stack variant="form">
        <PreferenceChoice
          name="sendKey"
          legend={t('preferences.sendKey.label')}
          options={[
            { value: 'enter', label: t('preferences.sendKey.enter') },
            { value: 'modEnter', label: t('preferences.sendKey.modEnter') },
          ]}
        />
      </Stack>
    </Panel>
  );
}
