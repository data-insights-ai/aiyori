// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { ChannelPicker } from '../../chat/channels';
import { useInvites, useMe } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { dayFromNow, defaultGuestDays, guestUntil, GuestUntilField } from '../accounts';
import { useTimeZone } from '../../people';
import { Results } from './InviteDialog';
import { parseInvites } from './inviteRows';

/** The most channels a guest is invited to (internal/identity/invitations). */
const maxGuestChannels = 20;

/** Invites guests (docs/explanation/guests.md): people from outside the organization, to
 * channels the admin is in, until a day. Each address gets its link or the
 * reason it failed, as in InviteDialog. */
export function InviteGuestDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const invite = useInvites();
  const me = useMe().data?.id ?? '';
  const [text, setText] = useState('');
  const [channels, setChannels] = useState<string[]>([]);
  const [day, setDay] = useState(dayFromNow(defaultGuestDays, zone));
  const until = guestUntil(day, zone);
  const emails = parseInvites(text, 'member').map((r) => r.email);
  const ready =
    emails.length > 0 && channels.length > 0 && channels.length <= maxGuestChannels && until;
  return (
    <FormDialog
      eyebrow={t('identity.admin.inviteEyebrow')}
      title={t('identity.admin.guestTitle')}
      lede={t(invite.data ? 'identity.admin.inviteDone' : 'identity.admin.guestIntro')}
      done={invite.data && <Results results={invite.data} />}
      submitLabel={t('identity.admin.inviteAction', { count: emails.length })}
      pending={invite.isPending}
      canSubmit={Boolean(ready)}
      onClose={onClose}
      onSubmit={() => {
        if (!until) return;
        invite.mutate(
          emails.map((email) => ({
            email,
            role: 'guest',
            channelIds: channels,
            guestUntil: until,
          })),
        );
      }}
    >
      <TextArea
        id={`${id}-emails`}
        label={t('identity.admin.emails')}
        hint={t('identity.admin.guestEmailsHint')}
        value={text}
        rows={3}
        onChange={(event) => {
          setText(event.target.value);
        }}
        required
      />
      <ChannelPicker
        id={`${id}-channels`}
        label={t('identity.admin.guestChannels')}
        hint={t('identity.admin.guestChannelsHint')}
        me={me}
        values={channels}
        onChange={setChannels}
        writable
      />
      <GuestUntilField id={`${id}-until`} day={day} onChange={setDay} />
      <ErrorText error={invite.error} invalid={t('identity.admin.inviteInvalid')} />
    </FormDialog>
  );
}
