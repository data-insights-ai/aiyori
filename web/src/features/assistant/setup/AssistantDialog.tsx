// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Disclosure,
  Fact,
  FactList,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { AssistantNotes } from '../../memory';
import { AssistantTasks } from '../tasks';
import { AssistantEvaluations, AssistantResults } from '../feedback';
import { AssistantFieldset, useAssistantFields } from './AssistantForm';
import { Capabilities } from './Capabilities';
import { HostedSection } from './HostedSection';
import { sameLimit, useLimitText } from './ConnectorLimit';
import { type Assistant, useSetAssistantDisabled, useUpdateAssistant } from '..';
import '../assistant.css';

type Model = components['schemas']['AssistantModel'];

/** The label of an assistant's model in the catalog, else its id. */
export function modelLabel(assistant: Assistant, models: Model[]) {
  return (
    models.find((m) => m.provider === assistant.provider && m.id === assistant.model)?.label ??
    assistant.model
  );
}

/**
 * One assistant, opened from its row: its state, its settings (changed
 * with Edit by whoever manages it), and for them the links to the AI
 * pages it runs with (hosted only, ADR 0040), marking it the default,
 * disabling it, its results per version, its comparisons, its tasks and,
 * on one's own, its notes, each read once opened.
 */
export function AssistantDialog({
  assistant,
  models,
  owner,
  manage,
  admin,
  onClose,
}: {
  assistant: Assistant;
  models: Model[];
  /** Whom it belongs to, in words; absent where the scope says it. */
  owner?: string;
  manage: boolean;
  /** Opened on Administration → Agents: its hosted section links to the
   * administration's AI pages. */
  admin: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <SideDialog
      size="lg"
      eyebrow={t('assistants.eyebrow')}
      title={assistant.displayName}
      lede={[modelLabel(assistant, models), owner].filter(Boolean).join(' · ')}
      onClose={onClose}
    >
      <Stack gap={24}>
        {(assistant.disabled || assistant.default) && (
          <Toolbar label={t('assistants.state')}>
            {assistant.default && <StatusPill tone="ok">{t('assistants.default')}</StatusPill>}
            {assistant.disabled && <StatusPill tone="warn">{t('assistants.disabled')}</StatusPill>}
          </Toolbar>
        )}
        {manage && <Actions assistant={assistant} />}
        <Settings assistant={assistant} models={models} manage={manage} />
        {manage && <HostedSection admin={admin} />}
        {manage && <Insights assistant={assistant} models={models} />}
      </Stack>
    </SideDialog>
  );
}

/** Marking it the default for slash commands, and disabling or enabling it. */
function Actions({ assistant }: { assistant: Assistant }) {
  const { t } = useTranslation();
  // Marking the default is a change of its own, with its own error.
  const mark = useUpdateAssistant(assistant.id);
  const setDisabled = useSetAssistantDisabled(assistant.id);
  const name = assistant.displayName;
  return (
    <Stack gap={12}>
      <Toolbar label={t('assistants.actions', { name })}>
        <Button
          variant="secondary"
          size="sm"
          disabled={mark.isPending}
          onClick={() => {
            mark.mutate({ default: !assistant.default });
          }}
        >
          {t(assistant.default ? 'assistants.clearDefault' : 'assistants.makeDefault', { name })}
        </Button>
        <Button
          variant={assistant.disabled ? 'secondary' : 'danger'}
          size="sm"
          disabled={setDisabled.isPending}
          onClick={() => {
            setDisabled.mutate(!assistant.disabled);
          }}
        >
          {t(assistant.disabled ? 'assistants.enable' : 'assistants.disable', { name })}
        </Button>
      </Toolbar>
      <ErrorText error={mark.error} />
      <ErrorText error={setDisabled.error} />
    </Stack>
  );
}

/** The fields of an assistant as it is now. */
function fieldsOf(assistant: Assistant) {
  return {
    displayName: assistant.displayName,
    initials: assistant.initials,
    provider: assistant.provider,
    model: assistant.model,
    instructions: assistant.instructions,
    browser: assistant.browser,
    workspace: assistant.workspace,
    web: assistant.web,
    connectorLimit: assistant.connectorLimit,
  };
}

/** Its model, switches and instructions; Edit switches them to the form. */
function Settings({
  assistant,
  models,
  manage,
}: {
  assistant: Assistant;
  models: Model[];
  manage: boolean;
}) {
  const { t } = useTranslation();
  const update = useUpdateAssistant(assistant.id);
  const { fields, set, reset } = useAssistantFields(fieldsOf(assistant));
  const limitText = useLimitText(assistant.connectorLimit);
  return (
    <SettingsSection
      title={t('assistants.settings')}
      editLabel={manage ? t('assistants.edit') : ''}
      saveLabel={t('assistants.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('assistants.form.model')}>{modelLabel(assistant, models)}</Fact>
            <Fact label={t('assistants.form.initials')}>{assistant.initials}</Fact>
            <Fact label={t('assistants.form.browser')}>
              {t(assistant.browser ? 'assistants.yes' : 'assistants.no')}
            </Fact>
            <Fact label={t('assistants.form.workspace')}>
              {t(assistant.workspace ? 'assistants.yes' : 'assistants.no')}
            </Fact>
            <Fact label={t('assistants.form.web')}>
              {t(assistant.web ? 'assistants.yes' : 'assistants.no')}
            </Fact>
            <Fact label={t('assistants.connectors.legend')}>{limitText}</Fact>
            <Fact label={t('assistants.form.instructions')} wide>
              <span className="assistant-instructions">
                {assistant.instructions || t('assistants.noInstructions')}
              </span>
            </Fact>
          </FactList>
        </>
      }
      onEdit={() => {
        reset(fieldsOf(assistant));
        update.reset();
      }}
      onSave={(done) => {
        // The limit is sent only when it changed: it is audited apart.
        const { connectorLimit, ...rest } = fields;
        update.mutate(
          {
            version: assistant.version,
            ...rest,
            initials: fields.initials.trim(),
            ...(sameLimit(connectorLimit, assistant.connectorLimit) ? {} : { connectorLimit }),
          },
          { onSuccess: done },
        );
      }}
      saving={update.isPending}
    >
      <AssistantFieldset
        id={`assistant-${assistant.id}`}
        fields={fields}
        set={set}
        models={models}
      />
      <ErrorText
        error={update.error}
        invalid={t('assistants.invalid')}
        conflict={t('assistants.conflict')}
      />
    </SettingsSection>
  );
}

/** What the assistant can do, what it did and how it did, each read once
 * opened. */
function Insights({ assistant, models }: { assistant: Assistant; models: Model[] }) {
  const { t } = useTranslation();
  // Notes are their person's alone: shown on one's own assistant only.
  const me = useMe().data;
  const own = assistant.ownerId !== undefined && assistant.ownerId === me?.id;
  const name = assistant.displayName;
  return (
    <Stack gap={12}>
      <Opened title={t('assistants.capabilities.of', { name })}>
        {() => <Capabilities assistantId={assistant.id} />}
      </Opened>
      <Opened title={t('assistants.results.of', { name })}>
        {() => <AssistantResults assistant={assistant} />}
      </Opened>
      <Opened title={t('assistants.evaluations.of', { name })}>
        {() => <AssistantEvaluations assistant={assistant} models={models} />}
      </Opened>
      <Opened title={t('assistants.tasksOf', { name })}>
        {() => <AssistantTasks assistantId={assistant.id} />}
      </Opened>
      {own && (
        <Opened title={t('memory.notes.of', { name })}>
          {() => <AssistantNotes assistantId={assistant.id} />}
        </Opened>
      )}
    </Stack>
  );
}

/** A disclosure whose content is read only once opened: opening an
 * assistant asks for no tasks or notes. */
function Opened({ title, children }: { title: string; children: () => ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <Disclosure title={title} headingLevel={3} open={open} onOpenChange={setOpen}>
      {open && children()}
    </Disclosure>
  );
}
