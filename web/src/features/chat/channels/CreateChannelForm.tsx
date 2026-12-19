// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Checkbox, ChoiceGroup, Stack, TextField, Toolbar } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SideDialog } from '../../../ui/page/dialogs';

import { ProblemError } from '../../../api/problem';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { useWorkspaceSettings } from '../../workspace';
import { useCreateChannel } from './conversationMutations';

export function CreateChannelForm() {
  const { t } = useTranslation();
  const create = useCreateChannel();
  const navigate = useNavigate();
  const [name, setName] = useState('');
  const [topic, setTopic] = useState('');
  const [kind, setKind] = useState<'public' | 'private'>('public');
  // Only a private channel can be end-to-end encrypted, and only when made
  // so (ADR 0006).
  const [encrypted, setEncrypted] = useState(false);
  // Offered only once an admin turned encrypted channels on.
  const offered = useWorkspaceSettings().data?.encryptedChannels === true;
  const taken = create.error instanceof ProblemError && create.error.status === 409;
  const invalid = create.error instanceof ProblemError && create.error.status === 422;

  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          create.mutate(
            { name, kind, topic, encrypted: kind === 'private' && offered && encrypted },
            {
              onSuccess: (c) => {
                void navigate({ to: '/channels/$channelId', params: { channelId: c.id } });
              },
            },
          );
        }}
      >
        <Stack variant="form">
          <TextField
            id="channel-name"
            label={t('chat.create.name')}
            value={name}
            onChange={(event) => {
              setName(event.target.value);
            }}
            required
            maxLength={81}
            hint={t('chat.create.nameHint')}
            hintTone={taken || invalid ? 'error' : 'neutral'}
          />
          <TextField
            id="channel-topic"
            label={t('chat.create.topic')}
            value={topic}
            onChange={(event) => {
              setTopic(event.target.value);
            }}
            maxLength={250}
          />
          <ChoiceGroup
            legend={t('chat.create.kind')}
            name="channel-kind"
            options={[
              { value: 'public', label: t('chat.kind.public') },
              { value: 'private', label: t('chat.kind.private') },
            ]}
            value={kind}
            onChange={(value) => {
              setKind(value === 'private' ? 'private' : 'public');
            }}
          />
          {kind === 'private' && offered && (
            <EncryptedChoice checked={encrypted} onChange={setEncrypted} />
          )}
          <Toolbar align="end">
            <Button type="submit" loading={create.isPending}>
              {t('chat.create.action')}
            </Button>
          </Toolbar>
        </Stack>
      </form>
      <ErrorText
        error={create.error}
        invalid={t('chat.create.invalid')}
        conflict={t(encrypted ? 'chat.create.encryptionForbidden' : 'chat.create.taken')}
      />
    </>
  );
}

/** Whether a private channel is made end-to-end encrypted (ADR 0006). */
function EncryptedChoice({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <Checkbox
      id="channel-encrypted"
      label={t('chat.create.encrypted')}
      description={t('chat.create.encryptedHint')}
      checked={checked}
      onChange={(event) => {
        onChange(event.target.checked);
      }}
    />
  );
}

/** Creating a channel in a side panel over the page it is asked from. */
/** Whether the reader may create a channel: anyone but a guest, or only
 * admins when the workspace says so. The server refuses it otherwise; the
 * form would only fail. */
export function useMayCreateChannel(): boolean {
  const user = useMe().data;
  const settings = useWorkspaceSettings().data;
  if (!user || user.role === 'guest') return false;
  return settings?.channelCreation !== 'admins' || user.role === 'admin';
}

export function CreateChannelDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <SideDialog title={t('chat.create.title')} onClose={onClose}>
      <CreateChannelForm />
    </SideDialog>
  );
}
