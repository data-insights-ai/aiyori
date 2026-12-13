// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import { slot } from '../../slots';
import { useChannel } from '..';
import { Composer as Plain } from './Composer';

/** The composer, which in an end-to-end encrypted channel writes only once
 * this device may (the sealing slot's Gate, ADR 0006). In the gate it is
 * another element, so it remounts with the encrypted channel's actions. */
export function Composer(props: ComponentProps<typeof Plain>) {
  const { t } = useTranslation();
  const encrypted = useChannel(props.channelId).data?.encrypted;
  // Not known yet: no composer, which would hand the server text (ADR 0006).
  if (encrypted === undefined) return null;
  if (!encrypted) return <Plain {...props} />;
  const sealing = slot('sealing')[0];
  if (!sealing)
    return (
      <div className="chat-join">
        <Notice variant="line" tone="warn">
          <NoticeTitle>{t('chat.composer.cannotWrite')}</NoticeTitle>
        </Notice>
      </div>
    );
  return (
    <sealing.Gate channelId={props.channelId}>
      <Plain {...props} />
    </sealing.Gate>
  );
}
