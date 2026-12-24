// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuItem } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Channel } from '../../chat';
import { useOffersChannelDocument, useOpenChannelDocument } from './channelDocument';
import { documentLink } from './documentLink';

/** "Channel document" in a channel's menu: whoever may create
 * documents there creates it by opening it first, the others see it once it
 * is there. */
export function ChannelDocumentItem({ channel, close }: { channel: Channel; close: () => void }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const offers = useOffersChannelDocument(channel);
  const { mutateAsync } = useOpenChannelDocument(channel.id);
  if (!offers) return null;
  return (
    <MenuItem
      onSelect={() => {
        close();
        // The menu is gone by the time it answers; a failure is a toast.
        mutateAsync().then(
          (document) => void navigate(documentLink(document)),
          () => undefined,
        );
      }}
    >
      {t('documents.channel.name')}
    </MenuItem>
  );
}
