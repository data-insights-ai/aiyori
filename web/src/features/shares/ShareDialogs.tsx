// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, SecretReveal, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { useAcceptShare, useCreateShare } from './shareQueries';

/** Invites another workspace into the channel: creating the invitation
 * shows this workspace's address and the code once, which its admin
 * enters within seven days. */
export function InviteDialog({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const create = useCreateShare(channelId);
  const done = create.data;
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('shares.inviteTitle')}
      closeLabel={t('shares.close')}
      placement="side"
      size="md"
      onSubmit={(event) => {
        event.preventDefault();
        if (done) onClose();
        else create.mutate();
      }}
    >
      <Stack variant="form">
        <p>{t('shares.inviteBody')}</p>
        {done && (
          <>
            <SecretReveal
              title={t('shares.addressTitle')}
              body={t('shares.addressBody')}
              label={t('shares.address')}
              value={done.url}
              copyLabel={t('identity.copy')}
              copiedLabel={t('identity.copied')}
              failedLabel={t('ui.copyFailed')}
            />
            <SecretReveal
              title={t('shares.codeTitle')}
              body={t('shares.codeBody')}
              label={t('shares.code')}
              value={done.code}
              copyLabel={t('identity.copy')}
              copiedLabel={t('identity.copied')}
              failedLabel={t('ui.copyFailed')}
            />
          </>
        )}
        <ErrorText error={create.error} />
      </Stack>
      <DialogFooter>
        {!done && (
          <Button variant="secondary" type="button" onClick={onClose}>
            {t('shares.cancel')}
          </Button>
        )}
        <Button type="submit" loading={create.isPending}>
          {t(done ? 'shares.done' : 'shares.invite')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/** Connects the channel to another workspace's invitation: its address
 * and the code its admin gave. */
export function JoinDialog({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const accept = useAcceptShare(channelId);
  const [url, setUrl] = useState('');
  const [code, setCode] = useState('');
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('shares.joinTitle')}
      closeLabel={t('shares.close')}
      placement="side"
      size="md"
      onSubmit={(event) => {
        event.preventDefault();
        accept.mutate({ url: url.trim(), code: code.trim() }, { onSuccess: onClose });
      }}
    >
      <Stack variant="form">
        <p>{t('shares.joinBody')}</p>
        <TextField
          id={`${id}-url`}
          type="url"
          label={t('shares.address')}
          hint={t('shares.addressHint')}
          value={url}
          onChange={(event) => {
            setUrl(event.target.value);
          }}
          required
          maxLength={2048}
        />
        <TextField
          id={`${id}-code`}
          label={t('shares.code')}
          value={code}
          onChange={(event) => {
            setCode(event.target.value);
          }}
          required
          maxLength={128}
          autoComplete="off"
        />
        <ErrorText error={accept.error} />
      </Stack>
      <DialogFooter>
        <Button variant="secondary" type="button" onClick={onClose}>
          {t('shares.cancel')}
        </Button>
        <Button type="submit" loading={accept.isPending}>
          {t('shares.join')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
