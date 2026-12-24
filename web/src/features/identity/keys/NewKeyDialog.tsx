// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { SecretReveal, TextField } from '@data-insights-ai/ui';
import type { UseMutationResult } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../../people';
import { endOfDay } from '../../../ui/when';

import type { components } from '../../../api/schema.gen';
import { FormDialog } from '../../../ui/page/dialogs';
import { ChannelPicker } from '../../chat/channels';
import { useMe } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import type { ApiKeyRequest } from './keyQueries';
import { ScopeChoice } from './ScopeChoice';

type Issued = components['schemas']['IssuedApiKey'];

interface NewKeyProps {
  create: UseMutationResult<Issued, Error, ApiKeyRequest>;
  role: components['schemas']['Role'];
  owner?: string;
  initialScopes?: string[];
  onClose: () => void;
}

/**
 * Creates an API key with chosen scopes in a side dialog, and shows its
 * token there once, until the dialog is closed. `role` is the owner's,
 * which bounds the scopes it may carry; `owner` is a service account the
 * key is for, whose channels the picker offers; `initialScopes` are the
 * scopes chosen at first (chat only for a person's own service account).
 */
export function NewKeyDialog({ create, role, owner, initialScopes = [], onClose }: NewKeyProps) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const [name, setName] = useState('');
  const [chosen, setChosen] = useState<string[]>(initialScopes);
  const [expires, setExpires] = useState('');
  const [channels, setChannels] = useState<string[]>([]);
  const [issued, setIssued] = useState<Issued>();
  return (
    <FormDialog
      eyebrow={t('identity.keys.eyebrow')}
      title={issued ? issued.key.name : t('identity.keys.newTitle')}
      lede={issued ? undefined : t('identity.keys.intro')}
      done={
        issued && (
          <SecretReveal
            title={t('identity.keys.created', { name: issued.key.name })}
            body={t('identity.keys.createdBody')}
            label={t('identity.keys.token')}
            value={issued.token}
            copyLabel={t('identity.copy')}
            copiedLabel={t('identity.copied')}
            failedLabel={t('ui.copyFailed')}
          />
        )
      }
      submitLabel={t('identity.keys.create')}
      pending={create.isPending}
      canSubmit={chosen.length > 0}
      onClose={onClose}
      onSubmit={() => {
        const expiresAt = endOfDay(expires, zone)?.toISOString();
        create.mutate(
          {
            name,
            scopes: chosen,
            ...(channels.length > 0 ? { channels } : {}),
            ...(expiresAt ? { expiresAt } : {}),
          },
          { onSuccess: setIssued },
        );
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('identity.keys.name')}
        value={name}
        onChange={(event) => {
          setName(event.target.value);
        }}
        required
        maxLength={100}
      />
      <ScopeChoice chosen={chosen} onChange={setChosen} role={role} />
      <ChannelsField id={`${id}-channels`} values={channels} onChange={setChannels} owner={owner} />
      <TextField
        id={`${id}-expires`}
        type="date"
        label={t('identity.keys.expires')}
        hint={t('identity.keys.expiresHint')}
        value={expires}
        onChange={(event) => {
          setExpires(event.target.value);
        }}
      />
      <ErrorText error={create.error} />
    </FormDialog>
  );
}

/** The channels a key is limited to; for a service account's key only those it can use. */
function ChannelsField({
  id,
  values,
  onChange,
  owner,
}: {
  id: string;
  values: string[];
  onChange: (values: string[]) => void;
  owner: string | undefined;
}) {
  const { t } = useTranslation();
  const me = useMe();
  return (
    <ChannelPicker
      id={id}
      label={t('identity.keys.channels')}
      hint={t('identity.keys.channelsHint')}
      me={me.data?.id ?? ''}
      values={values}
      onChange={onChange}
      readableBy={owner}
    />
  );
}
