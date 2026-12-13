// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DensityProvider, ThemeProvider } from '@data-insights-ai/ui';
import { type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { browserLanguage, setLanguage } from '../../../i18n/i18n';
import { useWorkspace } from '../../workspace';
import { defaultPreferences, usePreferences, useUpdatePreferences } from './queries';

/**
 * Applies the person's preferences to everything below: the theme and the
 * density through the design system's providers, and the language, which
 * overrides the browser's unless it is "auto"; a browser that asks for
 * none of Aiyori's languages gets the workspace's default language. Mounted above the router, so
 * the sign-in page and the start-up loader follow it too. Nothing below
 * renders before the preferences are known and their language is set,
 * or a dark or German person would first see light or English; for
 * nobody signed in the query answers the defaults at once. A failed or
 * slow request shows the defaults after `hold` milliseconds rather than a
 * blank page.
 */
export function AppliedPreferences({
  children,
  hold = 1000,
}: {
  children: ReactNode;
  hold?: number;
}) {
  const { i18n } = useTranslation();
  const query = usePreferences();
  const prefs = query.data ?? defaultPreferences;
  const update = useUpdatePreferences();
  const fallback = useWorkspace().data?.defaultLanguage ?? 'en';
  const language =
    prefs.language === 'auto' ? (browserLanguage(navigator.languages) ?? fallback) : prefs.language;
  const [shown, setShown] = useState(false);
  if (!shown && !query.isPending && i18n.language === language) setShown(true);
  useEffect(() => {
    void setLanguage(language);
  }, [language]);
  useEffect(() => {
    const timer = setTimeout(() => {
      setShown(true);
    }, hold);
    return () => {
      clearTimeout(timer);
    };
  }, [hold]);
  if (!shown) return null;
  return (
    <ThemeProvider value={prefs.theme}>
      <DensityProvider
        value={prefs.density}
        onChange={(density) => {
          update.mutate({ density });
        }}
      >
        {children}
      </DensityProvider>
    </ThemeProvider>
  );
}
