// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useLastPreferencesError, usePreferences } from './queries';
import { settingsSections } from './sections';

/** The person's settings, one panel per section (`sections.ts`). Every
 * choice applies and saves at once; there is no Save button. */
export function SettingsPage() {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const saveError = useLastPreferencesError();
  return (
    <Stack>
      <p className="hint">{t('preferences.intro')}</p>
      <ErrorText error={prefs.error ?? saveError} />
      <Stack>
        {settingsSections.map(({ id, Section }) => (
          <Section key={id} />
        ))}
      </Stack>
    </Stack>
  );
}
