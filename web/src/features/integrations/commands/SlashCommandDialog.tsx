// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Disclosure,
  Fact,
  FactList,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type SlashCommand,
  useDeleteSlashCommand,
  useRotateSlashCommand,
  useSlashCommandDeliveries,
  useUpdateSlashCommand,
} from './commandQueries';
import {
  BearerTokenFact,
  DeliveryLog,
  IssuedSecret,
  noBearerEdit,
  RotateSecretDialog,
  TriggerAgentFact,
} from '..';
import { CommandFieldset, commandBody, type CommandFields } from './NewCommandDialog';

/** One registered command, opened from its row: what it does, changed
 * with Edit, its calls, a new secret and deleting it, each after a
 * confirmation. */
export function SlashCommandDialog({
  command,
  onClose,
}: {
  command: SlashCommand;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const rotate = useRotateSlashCommand();
  const [rotating, setRotating] = useState(false);
  const close = () => {
    setRotating(false);
  };
  const name = `/${command.name}`;
  return (
    <SideDialog
      size="lg"
      eyebrow={t('integrations.command.eyebrow')}
      title={name}
      lede={command.description}
      onClose={onClose}
    >
      <Stack gap={24}>
        {rotate.data && <IssuedSecret name={name} signing={rotate.data.secret} />}
        <Settings command={command} />
        <Disclosure title={t('integrations.log.callsOf', { name })} headingLevel={3}>
          <Calls command={command} />
        </Disclosure>
        <Toolbar align="end">
          <Button
            variant="secondary"
            onClick={() => {
              setRotating(true);
            }}
          >
            {t('integrations.rotate', { name })}
          </Button>
        </Toolbar>
        <ErrorText error={rotate.error} />
        <DeleteCommand command={command} name={name} onDeleted={onClose} />
      </Stack>
      <RotateSecretDialog
        open={rotating}
        name={name}
        busy={rotate.isPending}
        onConfirm={() => {
          rotate.mutate(command.id, { onSuccess: close });
        }}
        onClose={close}
      />
    </SideDialog>
  );
}

/** Deleting the command, in the danger panel, after a confirmation. */
function DeleteCommand({
  command,
  name,
  onDeleted,
}: {
  command: SlashCommand;
  name: string;
  onDeleted: () => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteSlashCommand();
  const [asking, setAsking] = useState(false);
  const close = () => {
    setAsking(false);
  };
  return (
    <DangerPanel
      actions={[
        {
          title: t('integrations.delete', { name }),
          body: t('integrations.command.deleteBody'),
          onClick: () => {
            setAsking(true);
          },
        },
      ]}
    >
      <ErrorText error={remove.error} />
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('integrations.deleteTitle', { name })}
        body={t('integrations.command.deleteBody')}
        confirmLabel={t('integrations.deleteConfirm')}
        cancelLabel={t('integrations.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(command.id, { onSuccess: onDeleted });
        }}
        onClose={close}
      />
    </DangerPanel>
  );
}

function Calls({ command }: { command: SlashCommand }) {
  const { t } = useTranslation();
  const log = useSlashCommandDeliveries(command.id);
  return (
    <DeliveryLog label={t('integrations.log.callsOf', { name: `/${command.name}` })} log={log} />
  );
}

/** What the command does, read until Edit switches it to the form. */
function Settings({ command }: { command: SlashCommand }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateSlashCommand();
  const current: CommandFields = {
    description: command.description,
    argumentHint: command.argumentHint,
    url: command.url,
    visibility: command.visibility,
    bearer: noBearerEdit,
  };
  const [fields, setFields] = useState(current);
  return (
    <SettingsSection
      title={t('integrations.command.settings')}
      saveLabel={t('integrations.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('integrations.command.description')}>{command.description}</Fact>
            <Fact label={t('integrations.command.argumentHint')} mono>
              {command.argumentHint || '—'}
            </Fact>
            <Fact label={t('integrations.command.url')} mono>
              {command.url}
            </Fact>
            <BearerTokenFact set={command.bearerTokenSet} />
            <Fact label={t('integrations.command.visibility')}>
              {t(`integrations.command.${command.visibility}`)}
            </Fact>
            <TriggerAgentFact accountId={command.accountId} />
          </FactList>
        </>
      }
      onEdit={() => {
        setFields(current);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate({ commandId: command.id, change: commandBody(fields) }, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <CommandFieldset
        id={id}
        value={fields}
        onChange={setFields}
        saved={{ url: command.url, bearerTokenSet: command.bearerTokenSet }}
      />
      <ErrorText error={update.error} invalid={t('integrations.command.invalid')} />
    </SettingsSection>
  );
}
