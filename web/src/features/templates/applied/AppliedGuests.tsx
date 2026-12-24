// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Section,
  Stack,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { InviteResults } from '../../identity/invitations';
import type { ChannelGuests, InviteResult } from '../queries';
import '../templates.css';

/**
 * The guests of the channels applying created: each invitation with its
 * link, shown this once, or why it was refused; while nobody is invited
 * (the person is no admin, or inviting failed) their addresses, for an
 * admin to invite.
 */
export function AppliedGuests({
  guests,
  invites,
  pending = false,
  error = null,
}: {
  guests: ChannelGuests[];
  invites?: InviteResult[] | undefined;
  pending?: boolean;
  error?: Error | null;
}) {
  const { t } = useTranslation();
  const uninvited = [...new Set(guests.flatMap((g) => g.addresses.map((a) => a.toLowerCase())))];
  if (uninvited.length === 0) return null;
  return (
    <Section title={t('templates.applied.guests')} heading={3}>
      <Stack gap={12}>
        <ErrorText error={error} />
        {invites ? (
          <>
            {invites.some((r) => r.invite) && <p>{t('templates.applied.guestLinks')}</p>}
            <InviteResults results={invites} />
          </>
        ) : pending ? (
          <Loading label={t('templates.applied.inviting')} />
        ) : (
          <Notice tone="warn">
            <NoticeText>
              <NoticeTitle>{t('templates.applied.uninvited')}</NoticeTitle>
              <NoticeBody>
                <ul className="template-problems">
                  {uninvited.map((address) => (
                    <li key={address}>{address}</li>
                  ))}
                </ul>
              </NoticeBody>
            </NoticeText>
          </Notice>
        )}
      </Stack>
    </Section>
  );
}
