// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Select, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { languages } from '../../../../i18n/i18n';
import { PreferenceChoice } from '../PreferenceChoice';
import { type Preferences, usePreferenceValues, useUpdatePreferences } from '../queries';

// Each language by its own name, marked with its language (WCAG 3.1.2).
const ownNames = { en: 'English', de: 'Deutsch', es: 'Español' } as const;
const choices: readonly Preferences['language'][] = ['auto', ...languages];

/** The language, overriding the browser's, and the clock. */
export function LanguageSettings() {
  const { t } = useTranslation();
  const id = useId();
  const prefs = usePreferenceValues();
  const update = useUpdatePreferences();
  return (
    <Panel title={t('preferences.languageAndTime')} heading={3}>
      <Stack variant="form">
        <Select
          id={id}
          label={t('preferences.language.label')}
          hint={t('preferences.language.hint')}
          value={prefs.language}
          onChange={(event) => {
            const language = choices.find((c) => c === event.target.value);
            if (language) update.mutate({ language });
          }}
        >
          <option value="auto">{t('preferences.language.auto')}</option>
          {languages.map((lng) => (
            <option key={lng} value={lng} lang={lng}>
              {ownNames[lng]}
            </option>
          ))}
        </Select>
        <PreferenceChoice
          name="timeFormat"
          legend={t('preferences.timeFormat.label')}
          options={[
            { value: 'auto', label: t('preferences.timeFormat.auto') },
            { value: 'h12', label: t('preferences.timeFormat.h12') },
            { value: 'h24', label: t('preferences.timeFormat.h24') },
          ]}
        />
      </Stack>
    </Panel>
  );
}
