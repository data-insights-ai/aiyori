// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

/** Names the page in the window title while it is shown. The page shows
 * its name once, as its h1; the app bar repeats none. Gone, it leaves the
 * app's name: the next page may name none, and a conversation's name must
 * not stay in the title of the sign-in page after signing out. */
export function usePageTitle(title: string) {
  const { t } = useTranslation();
  const app = t('app.name');
  useEffect(() => {
    document.title = title ? `${title} · ${app}` : app;
    return () => {
      document.title = app;
    };
  }, [title, app]);
}
