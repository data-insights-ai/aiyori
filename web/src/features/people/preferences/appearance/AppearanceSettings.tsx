// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { densityChoices, Panel, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { PreferenceChoice } from '../PreferenceChoice';

/** Theme and density (from the tightest), through the design system's providers. */
export function AppearanceSettings() {
  const { t } = useTranslation();
  return (
    <Panel title={t('preferences.appearance')} heading={3}>
      <Stack variant="form">
        <PreferenceChoice
          name="theme"
          legend={t('preferences.theme.label')}
          options={[
            { value: 'auto', label: t('preferences.theme.auto') },
            { value: 'light', label: t('preferences.theme.light') },
            { value: 'dark', label: t('preferences.theme.dark') },
          ]}
        />
        <PreferenceChoice
          name="density"
          legend={t('preferences.density.label')}
          options={densityChoices.map((d) => ({
            value: d,
            label: t(`preferences.density.${d}`),
          }))}
        />
      </Stack>
    </Panel>
  );
}
