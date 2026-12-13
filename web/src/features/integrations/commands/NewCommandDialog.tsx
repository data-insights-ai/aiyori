// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type SlashCommand, useCreateSlashCommand } from './commandQueries';
import { IssuedSecret } from '..';

export type CommandFields = Pick<
  SlashCommand,
  'description' | 'argumentHint' | 'url' | 'visibility'
>;

const empty: CommandFields = { description: '', argumentHint: '', url: '', visibility: 'public' };

/** Registers a slash command in a side dialog and shows its signing
 * secret there once, until the dialog is closed. */
export function NewCommandDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateSlashCommand();
  const [name, setName] = useState('');
  const [fields, setFields] = useState(empty);
  return (
    <FormDialog
      eyebrow={t('integrations.command.eyebrow')}
      title={create.data ? `/${create.data.command.name}` : t('integrations.command.new')}
      done={
        create.data && (
          <IssuedSecret name={`/${create.data.command.name}`} signing={create.data.secret} />
        )
      }
      submitLabel={t('integrations.command.create')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate({ name: name.replace(/^\//, ''), ...fields });
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('integrations.command.name')}
        hint={t('integrations.command.nameHint')}
        value={name}
        onChange={(event) => {
          setName(event.target.value);
        }}
        required
        maxLength={33}
        mono
      />
      <CommandFieldset id={id} value={fields} onChange={setFields} />
      <ErrorText
        error={create.error}
        invalid={t('integrations.command.invalid')}
        conflict={t('integrations.command.taken')}
      />
    </FormDialog>
  );
}

/** What a command says and does: its description, argument hint, URL and
 * who sees its answer. Registering and editing share it. */
export function CommandFieldset({
  id,
  value,
  onChange,
}: {
  id: string;
  value: CommandFields;
  onChange: (value: CommandFields) => void;
}) {
  const { t } = useTranslation();
  const set = (change: Partial<CommandFields>) => {
    onChange({ ...value, ...change });
  };
  return (
    <>
      <TextField
        id={`${id}-description`}
        label={t('integrations.command.description')}
        value={value.description}
        onChange={(event) => {
          set({ description: event.target.value });
        }}
        required
        maxLength={200}
      />
      <TextField
        id={`${id}-hint`}
        label={t('integrations.command.argumentHint')}
        hint={t('integrations.command.argumentHintHint')}
        value={value.argumentHint}
        onChange={(event) => {
          set({ argumentHint: event.target.value });
        }}
        maxLength={100}
      />
      <TextField
        id={`${id}-url`}
        type="url"
        label={t('integrations.command.url')}
        hint={t('integrations.command.urlHint')}
        value={value.url}
        onChange={(event) => {
          set({ url: event.target.value });
        }}
        required
        maxLength={2048}
      />
      <ChoiceGroup
        legend={t('integrations.command.visibility')}
        name={`${id}-visibility`}
        appearance="list"
        value={value.visibility}
        onChange={(v) => {
          set({ visibility: v === 'private' ? 'private' : 'public' });
        }}
        options={[
          {
            value: 'public',
            label: t('integrations.command.public'),
            description: t('integrations.command.publicHint'),
          },
          {
            value: 'private',
            label: t('integrations.command.private'),
            description: t('integrations.command.privateHint'),
          },
        ]}
      />
    </>
  );
}
