// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { RecordRow } from '../../../ui/lists/collection';
import type { Document } from '../queries';
import { documentLink } from './documentLink';
import { useEdited } from './useEdited';

/** A document in its conversation's list; one without a title is not
 * opened on this device yet. */
export function DocumentRow({
  document,
  title,
}: {
  document: Document;
  title?: string | undefined;
}) {
  const { t } = useTranslation();
  const edited = useEdited();
  const navigate = useNavigate();
  return (
    <RecordRow
      title={title ?? t('documents.encrypted.untitled')}
      onOpen={() => {
        void navigate(documentLink(document));
      }}
    >
      <RecordDetail>
        {[
          ...(document.channelDocument ? [t('documents.channel.name')] : []),
          edited(document),
        ].join(' · ')}
      </RecordDetail>
    </RecordRow>
  );
}
