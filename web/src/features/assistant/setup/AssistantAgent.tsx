// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Stack,
} from '@data-insights-ai/ui';
import { Plus } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { useCreating } from '../../../ui/lists/collection';
import { useMe } from '../../identity';
import { useNames } from '../../people/directory';
import type { AgentPlace } from '../../slots';
import { OrganizationInstructions } from '../instructions';
import { MorningSummary } from './MorningSummary';
import { AssistantDialog, modelLabel } from './AssistantDialog';
import { firstModel } from '../model';
import { AssistantFieldset, useAssistantFields } from './AssistantForm';
import { noLimit } from './ConnectorLimit';
import { type AssistantRequest, useAssistantModels, useAssistants, useCreateAssistant } from '..';

type Model = components['schemas']['AssistantModel'];

// The assistants on the Agents pages (slot agentKinds): the page lists
// every agent; these are what an assistant adds there.

/** Above the agents: in the settings the organization's instructions,
 * read-only, so a member sees them before mentioning an assistant; on
 * both pages a warning while no key of any provider is in place. */
export function AssistantsLead({ place }: { place: AgentPlace }) {
  const { t } = useTranslation();
  const catalog = useAssistantModels().data;
  return (
    <Stack gap={16}>
      {place === 'settings' && <OrganizationInstructions manage={false} />}
      {catalog && !catalog.items.some((m) => m.keyed) && (
        <Notice tone="warn">
          <NoticeText>
            <NoticeTitle>{t('assistants.noKey')}</NoticeTitle>
            <NoticeBody>{t('assistants.noKeyBody')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
    </Stack>
  );
}

/** "New assistant": one's own in the settings, the organization's in the
 * administration. */
export function NewAssistantAction({
  place,
  onCreated,
}: {
  place: AgentPlace;
  onCreated: () => void;
}) {
  const { t } = useTranslation();
  const creating = useCreating();
  const models = useAssistantModels().data?.items ?? [];
  return (
    <>
      <Button variant="primary" size="sm" onClick={creating.start}>
        <Plus aria-hidden />
        {t('assistants.create')}
      </Button>
      {creating.opened && (
        <NewAssistant
          owner={place === 'settings' ? 'me' : 'organization'}
          models={models}
          onCreated={onCreated}
          onClose={creating.close}
        />
      )}
    </>
  );
}

/** One assistant, opened from its row: whoever manages it changes it,
 * its owner in the settings and every admin in the administration; there
 * a person's assistant names its owner. */
export function AssistantRecord({
  agentId,
  place,
  onClose,
}: {
  agentId: string;
  place: AgentPlace;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const name = useNames();
  const assistants = useAssistants();
  const catalog = useAssistantModels();
  const assistant = assistants.data?.find((a) => a.id === agentId);
  if (!assistant) {
    // A record that did not load says so; the dialog waits for it.
    return assistants.error ? (
      <ErrorText error={assistants.error} />
    ) : (
      <Loading label={t('ui.loading')} />
    );
  }
  const admin = place === 'admin';
  const owner = assistant.ownerId;
  return (
    <AssistantDialog
      assistant={assistant}
      models={catalog.data?.items ?? []}
      manage={admin || (owner !== undefined && owner === me)}
      admin={admin}
      onClose={onClose}
      {...(admin && owner ? { owner: name(owner) } : {})}
    />
  );
}

/** What an assistant's row adds: its model, and whether it answers slash
 * commands. */
export function AssistantDetail({ agentId }: { agentId: string }) {
  const { t } = useTranslation();
  const assistant = useAssistants().data?.find((a) => a.id === agentId);
  const models = useAssistantModels().data?.items ?? [];
  if (!assistant) return null;
  return (
    <>
      {` · ${modelLabel(assistant, models)}`}
      {assistant.default && ` · ${t('assistants.default')}`}
    </>
  );
}

/** Creates an assistant for owner. One's own then offers a morning
 * summary in the same dialog; any other closes it. */
function NewAssistant({
  owner,
  models,
  onCreated,
  onClose,
}: {
  owner: AssistantRequest['owner'];
  models: Model[];
  onCreated: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateAssistant();
  const { fields, set } = useAssistantFields({
    displayName: '',
    initials: '',
    ...firstModel(models),
    instructions: '',
    browser: false,
    workspace: false,
    web: false,
    connectorLimit: noLimit,
  });
  return (
    <FormDialog
      eyebrow={t('assistants.eyebrow')}
      title={t('assistants.create')}
      lede={t('assistants.intro')}
      submitLabel={t('assistants.createAction')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        const initials = fields.initials.trim();
        create.mutate(
          {
            displayName: fields.displayName,
            owner,
            provider: fields.provider,
            model: fields.model,
            instructions: fields.instructions,
            browser: fields.browser,
            workspace: fields.workspace,
            web: fields.web,
            ...(fields.connectorLimit.limited ? { connectorLimit: fields.connectorLimit } : {}),
            ...(initials === '' ? {} : { initials }),
          },
          {
            onSuccess: () => {
              onCreated();
              if (owner !== 'me') onClose();
            },
          },
        );
      }}
      done={
        create.data && owner === 'me' ? (
          <Stack gap={16}>
            <Notice tone="ok" variant="line">
              <NoticeTitle>
                {t('assistants.created', { name: create.data.displayName })}
              </NoticeTitle>
            </Notice>
            <MorningSummary assistantId={create.data.id} name={create.data.displayName} />
          </Stack>
        ) : undefined
      }
    >
      <AssistantFieldset id={id} fields={fields} set={set} models={models} />
      <ErrorText error={create.error} invalid={t('assistants.invalid')} />
    </FormDialog>
  );
}
