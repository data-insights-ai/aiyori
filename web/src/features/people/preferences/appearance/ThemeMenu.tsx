// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { themeLabels } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { pickLanguage } from '../../../../i18n/i18n';
import { usePreferenceValues, useUpdatePreferences } from '../queries';

/** The theme for the account menu, in the person's language: the current
 * one, its words, choosing another (saved as the person's preference) and
 * the server's refusal, which the menu says beside itself. */
export function useThemeChoice() {
  const { i18n } = useTranslation();
  const { theme } = usePreferenceValues();
  const update = useUpdatePreferences();
  return {
    value: theme,
    labels: themeLabels[pickLanguage([i18n.language])],
    choose: (next: typeof theme) => {
      update.mutate({ theme: next });
    },
    error: update.error,
  };
}
