// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import type { LiveBlockSettings } from '../../slots';
import { isRecentParams } from './recentParams';

/** Says what the block shows before it goes into the document: the digest
 * of the document's channel, or of the one it names already. */
export function RecentSettings({ channelId, params, onDone, onClose }: LiveBlockSettings) {
  const { t } = useTranslation();
  return (
    <FormDialog
      title={t('workflows.recent.title')}
      submitLabel={t('workflows.recent.show')}
      pending={false}
      onSubmit={() => {
        onDone({ channelId: params && isRecentParams(params) ? params.channelId : channelId });
      }}
      onClose={onClose}
    >
      <p>{t('workflows.recent.body')}</p>
    </FormDialog>
  );
}
