// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { MissingPage } from '../../ui/page/missing';
import { usePageTitle } from '../pageTitle';

/** Any address the app has no page for, inside the frame. */
export function NotFoundPage() {
  const { t } = useTranslation();
  usePageTitle(t('ui.missing.title'));
  return (
    <MissingPage
      kind={t('ui.missing.title')}
      title={t('ui.missing.nothing')}
      body={t('ui.missing.body')}
    />
  );
}
