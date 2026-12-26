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
import { Link } from '@tanstack/react-router';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { AssistantNotes } from '../../memory';
import { ScopeRules } from '../agentrules';
import { AssistantTasks } from '../tasks';
import { AssistantEvaluations, AssistantResults } from '../feedback';
import { AssistantFieldset, useAssistantFields } from './AssistantForm';
import { Capabilities } from './Capabilities';
import { sameLimit, useLimitText } from './ConnectorLimit';
import { type Assistant, useSetAssistantDisabled, useUpdateAssistant } from '..';
import '../assistant.css';

type Model = components['schemas']['AgentModel'];

/** The label of an assistant's model in the catalog, else its id. */
export function modelLabel(assistant: Assistant, models: Model[]) {
  return (
    models.find((m) => m.provider === assistant.provider && m.id === assistant.model)?.label ??
    assistant.model
  );
}

/**
 * One assistant, opened from its row: its state, its settings (changed
 * with Edit by whoever manages it), and for them marking it the default,
 * disabling it, its rules for agents (hosted only, ADR 0040), what it can
 * do, its results per version, its comparisons, its tasks and, on one's
 * own, its notes, each read once opened.
 */
export function AssistantDialog({
  assistant,
  models,
  owner,
  manage,
  onClose,
}: {
  assistant: Assistant;
  models: Model[];
  /** Whom it belongs to, in words; absent where the scope says it. */
  owner?: string;
  manage: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <SideDialog
      size="lg"
      eyebrow={t('agents.eyebrow')}
      title={assistant.displayName}
      lede={[modelLabel(assistant, models), owner].filter(Boolean).join(' · ')}
      onClose={onClose}
    >
      <Stack gap={24}>
        {(assistant.disabled || assistant.default) && (
          <Toolbar label={t('agents.state')}>
            {assistant.default && <StatusPill tone="ok">{t('agents.default')}</StatusPill>}
            {assistant.disabled && <StatusPill tone="warn">{t('agents.disabled')}</StatusPill>}
          </Toolbar>
        )}
        {manage && <Actions assistant={assistant} />}
        <Settings assistant={assistant} models={models} manage={manage} />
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
      <Toolbar label={t('agents.actions', { name })}>
        <Button
          variant="secondary"
          size="sm"
          disabled={mark.isPending}
          onClick={() => {
            mark.mutate({ default: !assistant.default });
          }}
        >
          {t(assistant.default ? 'agents.clearDefault' : 'agents.makeDefault', { name })}
        </Button>
        <Button
          variant="secondary"
          size="sm"
          render={<Link to="/settings/ai/templates" search={{ from: assistant.id }} />}
        >
          {t('agents.saveAsTemplate')}
        </Button>
        <Button
          variant={assistant.disabled ? 'secondary' : 'danger'}
          size="sm"
          disabled={setDisabled.isPending}
          onClick={() => {
            setDisabled.mutate(!assistant.disabled);
          }}
        >
          {t(assistant.disabled ? 'agents.enable' : 'agents.disable', { name })}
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

/** What was edited: a rename moves no version on, so a name left alone
 * would undo someone else's. The limit is audited apart. A model goes
 * with its provider. */
function editedOf({ connectorLimit, ...fields }: ReturnType<typeof fieldsOf>, base: Assistant) {
  const { provider, model } = fields;
  const typed = { ...fields, initials: fields.initials.trim() };
  const before = fieldsOf(base);
  return {
    ...Object.fromEntries(
      Object.entries(typed).filter(([key, value]) => value !== before[key as keyof typeof typed]),
    ),
    ...(provider === base.provider && model === base.model ? {} : { provider, model }),
    ...(sameLimit(connectorLimit, base.connectorLimit) ? {} : { connectorLimit }),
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
  // What the form started from: an event of someone else's change moves
  // the assistant on while it is open, and their version is not ours.
  const [base, setBase] = useState(assistant);
  const { fields, set, reset } = useAssistantFields(fieldsOf(assistant));
  const limitText = useLimitText(assistant.connectorLimit);
  return (
    <SettingsSection
      title={t('agents.settings')}
      editLabel={manage ? t('agents.edit') : ''}
      saveLabel={t('agents.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('agents.form.model')}>{modelLabel(assistant, models)}</Fact>
            <Fact label={t('agents.form.initials')}>{assistant.initials}</Fact>
            <Fact label={t('agents.form.browser')}>
              {t(assistant.browser ? 'agents.yes' : 'agents.no')}
            </Fact>
            <Fact label={t('agents.form.workspace')}>
              {t(assistant.workspace ? 'agents.yes' : 'agents.no')}
            </Fact>
            <Fact label={t('agents.form.web')}>
              {t(assistant.web ? 'agents.yes' : 'agents.no')}
            </Fact>
            <Fact label={t('agents.connectors.legend')}>{limitText}</Fact>
            <Fact label={t('agents.form.instructions')} wide>
              <span className="assistant-instructions">
                {assistant.instructions || t('agents.noInstructions')}
              </span>
            </Fact>
          </FactList>
        </>
      }
      onEdit={() => {
        setBase(assistant);
        reset(fieldsOf(assistant));
        update.reset();
      }}
      onSave={(done) => {
        update.mutate({ version: base.version, ...editedOf(fields, base) }, { onSuccess: done });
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
        invalid={t('agents.invalid')}
        conflict={t('agents.conflict')}
      />
    </SettingsSection>
  );
}

/** Its rules for agents, what it can do, what it did and how it did, each read once
 * opened. */
function Insights({ assistant, models }: { assistant: Assistant; models: Model[] }) {
  const { t } = useTranslation();
  // Notes are their person's alone: shown on one's own assistant only.
  const me = useMe().data;
  const own = assistant.ownerId !== undefined && assistant.ownerId === me?.id;
  const name = assistant.displayName;
  return (
    <Stack gap={12}>
      <Opened title={t('agentRules.of', { name })}>
        {() => <ScopeRules scope="agent" ownerId={assistant.id} name={name} />}
      </Opened>
      <Opened title={t('agents.capabilities.of', { name })}>
        {() => <Capabilities agentId={assistant.id} />}
      </Opened>
      <Opened title={t('agents.results.of', { name })}>
        {() => <AssistantResults assistant={assistant} />}
      </Opened>
      <Opened title={t('agents.evaluations.of', { name })}>
        {() => <AssistantEvaluations assistant={assistant} models={models} />}
      </Opened>
      <Opened title={t('agents.tasksOf', { name })}>
        {() => <AssistantTasks agentId={assistant.id} />}
      </Opened>
      {own && (
        <Opened title={t('memory.notes.of', { name })}>
          {() => <AssistantNotes agentId={assistant.id} />}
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
