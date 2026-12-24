// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CopyValue,
  FileField,
  RecordCard,
  RecordDetail,
  RecordStatus,
  StatusPill,
  TextArea,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { isSignInAgain } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { FormDialog } from '../../../ui/page/dialogs';
import { useInvites } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { parseInvites } from './inviteRows';
import { type Role, RoleSelect } from '../accounts';

type InviteResult = components['schemas']['InviteResult'];
type InviteProblemReason = NonNullable<components['schemas']['InviteProblem']['reason']>;

/** Invites one person or many in a side dialog: addresses pasted one per
 * line, or a CSV file with an address and a role per line. Each row then
 * shows its link or the reason it failed, until the dialog is closed.
 * Each link goes by mail when the server sends mail, which confirms the
 * address; otherwise the admin hands it on. A recovery of an existing
 * account always went by mail to it and shows no link. Under "SSO only"
 * (recovery) it only sends members who have an account a recovery
 * invitation, which they accept through the provider (createInvites). */
export function InviteDialog({
  recovery = false,
  onClose,
}: {
  recovery?: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const invite = useInvites();
  const [text, setText] = useState('');
  const [file, setFile] = useState<File | undefined>();
  const [role, setRole] = useState<Role>('member');
  const rows = parseInvites(text, role);
  return (
    <FormDialog
      eyebrow={t('identity.admin.inviteEyebrow')}
      title={t(recovery ? 'identity.admin.recoverTitle' : 'identity.admin.inviteTitle')}
      lede={t(
        invite.data
          ? 'identity.admin.inviteDone'
          : recovery
            ? 'identity.admin.recoverIntro'
            : 'identity.admin.inviteIntro',
      )}
      done={invite.data && <Results results={invite.data} />}
      submitLabel={t(recovery ? 'identity.admin.recoverAction' : 'identity.admin.inviteAction', {
        count: rows.length,
      })}
      pending={invite.isPending}
      canSubmit={rows.length > 0}
      onClose={onClose}
      onSubmit={() => {
        invite.mutate(rows.map((row) => ({ ...row, mail: true })));
      }}
    >
      <TextArea
        id="invite-emails"
        label={t('identity.admin.emails')}
        hint={t('identity.admin.emailsHint')}
        value={text}
        rows={5}
        onChange={(event) => {
          setText(event.target.value);
        }}
        required
      />
      {!recovery && (
        <FileField
          id="invite-csv"
          label={t('identity.admin.csv')}
          file={file}
          accept=".csv,text/csv,text/plain"
          maxBytes={64 * 1024}
          dropLabel={t('identity.admin.csvDrop')}
          chooseLabel={t('identity.admin.csvChoose')}
          emptyLabel={t('identity.admin.csvEmpty')}
          clearLabel={t('identity.admin.csvClear')}
          wrongTypeLabel={t('identity.admin.csvWrongType')}
          tooLargeLabel={t('identity.admin.csvTooLarge')}
          onFileChange={(chosen) => {
            setFile(chosen);
            if (chosen) void chosen.text().then(setText);
          }}
        />
      )}
      {!recovery && <RoleSelect value={role} onChange={setRole} />}
      <ErrorText
        error={invite.error}
        {...(recovery ? {} : { invalid: t('identity.admin.inviteInvalid') })}
      />
    </FormDialog>
  );
}

/** Each row's link, that it went by mail, or why it failed. */
export function Results({ results }: { results: InviteResult[] }) {
  const { t } = useTranslation();
  return (
    <div aria-live="polite">
      {results.map((row, i) => (
        <RecordCard key={`${String(i)}-${row.email}`} layout="row" title={row.email}>
          <RecordStatus>
            <StatusPill tone={row.invite ? 'ok' : 'danger'}>
              {t(row.invite ? 'identity.admin.inviteCreated' : 'identity.admin.inviteFailed')}
            </StatusPill>
          </RecordStatus>
          {row.invite?.link ? (
            <CopyValue
              value={row.invite.link}
              copyLabel={t('identity.copy')}
              copiedLabel={t('identity.copied')}
              failedLabel={t('ui.copyFailed')}
              mono
            />
          ) : row.invite ? (
            <RecordDetail>{t('identity.admin.inviteMailed')}</RecordDetail>
          ) : (
            <RecordDetail>{problemText(row, t)}</RecordDetail>
          )}
        </RecordCard>
      ))}
    </div>
  );
}

/** The text of a row's refusal: by its reason, which tells refusals of
 * the same status apart (InviteProblem), else by its type and status. */
const refusals: Record<InviteProblemReason, string> = {
  accountDisabled: 'identity.admin.refusedDisabled',
  operatorRecovers: 'identity.admin.refusedOperator',
  noMail: 'identity.admin.refusedNoMail',
  mailFailed: 'identity.admin.refusedMailFailed',
  ssoOnly: 'identity.admin.refusedSsoOnly',
};

function problemText(row: InviteResult, t: (key: string) => string): string {
  const reason = row.problem?.reason;
  if (reason && reason in refusals) return t(refusals[reason]);
  if (row.problem && isSignInAgain(row.problem)) return t('identity.error.signInAgain');
  if (row.problem?.status === 403) return t('identity.admin.inviteForbidden');
  if (row.problem?.status === 422) return t('identity.admin.inviteInvalid');
  if (row.problem?.status === 429) return t('identity.admin.inviteLimited');
  return t('ui.error.unknown');
}
