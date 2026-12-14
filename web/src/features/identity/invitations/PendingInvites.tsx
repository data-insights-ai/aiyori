// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { useDate } from '../../people';
import { usePendingInvites, useResendInviteMail } from './queries';

type Invite = components['schemas']['Invite'];
type MailState = NonNullable<Invite['mailState']>;

const tones: Record<MailState, 'neutral' | 'ok' | 'danger'> = {
  sending: 'neutral',
  sent: 'ok',
  failed: 'danger',
};

/** The invitations that can still be accepted, for admins: whom, as what,
 * until when, and whether the mail with the link arrived at the mail
 * server. One whose mail was not delivered can be sent again from its
 * dialog. The list follows invites.changed; it is left out while empty. */
export function PendingInvites() {
  const { t } = useTranslation();
  const list = usePendingInvites(true);
  const opened = useOpened<string>();
  const invites = list.data ?? [];
  const open = invites.find((i) => i.id === opened.opened);
  if (list.isSuccess && invites.length === 0) return null;
  return (
    <>
      <Collection
        title={t('identity.invites.title')}
        note={t('identity.invites.note')}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
      >
        {invites.map((invite) => (
          <InviteRow
            key={invite.id}
            invite={invite}
            onOpen={() => {
              opened.open(invite.id);
            }}
          />
        ))}
      </Collection>
      {open && <PendingInviteDialog invite={open} onClose={opened.close} />}
    </>
  );
}

function InviteRow({ invite, onOpen }: { invite: Invite; onOpen: () => void }) {
  const { t } = useTranslation();
  const date = useDate();
  return (
    <RecordRow title={invite.email} onOpen={onOpen}>
      <RecordDetail>
        {[
          t(`identity.role.${invite.role}`),
          t('identity.invites.until', { when: date(invite.expiresAt) }),
        ].join(' · ')}
      </RecordDetail>
      <RecordStatus>
        <StatusPill tone={invite.mailState ? tones[invite.mailState] : 'neutral'}>
          {t(`identity.invites.mail.${invite.mailState ?? 'handed'}`)}
        </StatusPill>
      </RecordStatus>
    </RecordRow>
  );
}

/** One invitation: where its mail stands and, for a mailed one, sending
 * it again with a new link that voids the one before. */
function PendingInviteDialog({ invite, onClose }: { invite: Invite; onClose: () => void }) {
  const { t } = useTranslation();
  const resend = useResendInviteMail();
  return (
    <SideDialog
      eyebrow={t('identity.invites.eyebrow')}
      title={invite.email}
      lede={t(`identity.invites.mail.${invite.mailState ?? 'handed'}`)}
      onClose={onClose}
    >
      <Stack gap={16}>
        <p className="hint">
          {t(invite.mailed ? 'identity.invites.resendHint' : 'identity.invites.handedHint')}
        </p>
        {invite.mailed && (
          <Toolbar align="end">
            <Button
              variant={invite.mailState === 'failed' ? 'primary' : 'secondary'}
              disabled={resend.isPending || invite.mailState === 'sending'}
              onClick={() => {
                resend.mutate(invite.id);
              }}
            >
              {t('identity.invites.resend')}
            </Button>
          </Toolbar>
        )}
        <ErrorText error={resend.error} />
      </Stack>
    </SideDialog>
  );
}
