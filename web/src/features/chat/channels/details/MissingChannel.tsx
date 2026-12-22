// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { MissingPage } from '../../../../ui/page/missing';

/** The page of a conversation that is not there, or not for this person. */
export function MissingChannel() {
  const { t } = useTranslation();
  return (
    <MissingPage
      kind={t('chat.channel.missingKind')}
      title={t('chat.channel.missing')}
      body={t('chat.channel.missingBody')}
    />
  );
}
