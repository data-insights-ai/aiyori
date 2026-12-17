// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';

import { useChannelChoices } from './channelChoices';

/** Where a channel's AI settings are: its Agents tab, the one place for
 * them. For a person, a link to the Agents tab of each channel they own; an admin
 * opens any channel's. */
export function ChannelsNote({ admin }: { admin: boolean }) {
  const { t } = useTranslation();
  const { choices } = useChannelChoices(false);
  const owned = admin ? [] : choices;
  return (
    <Notice>
      <NoticeText>
        <NoticeTitle>{t('assistants.channelsNote.title')}</NoticeTitle>
        <NoticeBody>
          {t(admin ? 'assistants.channelsNote.admin' : 'assistants.channelsNote.body')}
          {owned.length > 0 && ' '}
          {owned.map((c, i) => (
            <Fragment key={c.id}>
              {i > 0 && ', '}
              <Link
                to="/channels/$channelId/details/$tab"
                params={{ channelId: c.id, tab: 'agents' }}
                aria-label={t('assistants.channelsNote.link', { channel: c.name })}
              >
                {c.name}
              </Link>
            </Fragment>
          ))}
        </NoticeBody>
      </NoticeText>
    </Notice>
  );
}
