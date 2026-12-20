// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Checkbox,
  Fact,
  FactList,
  RecordDetail,
  Select,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';
import {
  type AssistantHook,
  type AssistantHookAction,
  type AssistantHookRequest,
  type AssistantHookScope,
  useAssistantHooks,
  useCreateAssistantHook,
  useDeleteAssistantHook,
} from './hookQueries';

const actions: AssistantHookAction[] = ['deny', 'allow', 'confirm', 'trust', 'redact', 'cap'];

/** The guarded actions an organization's trust rule may lift (docs/explanation/trust-rules.md). */
const guards = [
  'credentials',
  'publicShare',
  'permanentDelete',
  'payment',
  'fetchingFormulas',
] as const;

/** The actions a scope's rule may take here: trust, which lets the tools
 * it names run without asking, is the organization's; a person allows
 * always from a confirmation, where the call shows what it covers. */
const actionsOf = (scope: AssistantHookScope) =>
  scope === 'organization' ? actions : actions.filter((a) => a !== 'trust');

/** The rule hooks of one scope, in the order they run; "New rule" adds
 * one and each row opens its rule. ownerId names the channel or assistant. */
export function HookPanel({
  label,
  note,
  scope,
  ownerId,
  picker,
}: {
  label: string;
  note: string;
  scope: AssistantHookScope;
  ownerId?: string;
  /** The channel or assistant picker, in the toolbar. */
  picker?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const date = new Intl.DateTimeFormat(i18n.language, { ...zoned(zone), dateStyle: 'medium' });
  const { data: rules, error, isPending } = useAssistantHooks(scope, ownerId);
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = rules?.find((h) => h.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={error} />}
        title={label}
        note={note}
        newLabel={t('hooks.new')}
        onNew={creating.start}
        {...(picker === undefined ? {} : { filters: picker })}
        pending={isPending}
        empty={rules?.length === 0 && { title: t('hooks.none'), body: t('hooks.noneBody') }}
      >
        {rules?.map((h) => (
          <RecordRow
            key={h.id}
            title={h.name}
            onOpen={() => {
              opened.open(h.id);
            }}
          >
            <RecordDetail>{detailOf(h, t, date)}</RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && <HookDialog hook={open} onClose={opened.close} />}
      {creating.opened && <NewHook scope={scope} ownerId={ownerId} onClose={creating.close} />}
    </Stack>
  );
}

/** What a hook does, to which tools and targets, and in which mode; its
 * end in the person's language and time zone. */
function detailOf(hook: AssistantHook, t: TFunction, date: Intl.DateTimeFormat) {
  return [
    t(`hooks.action.${hook.action}`),
    hook.level ? t(`trust.level.${hook.level}`) : undefined,
    hook.tools.length > 0 ? hook.tools.join(', ') : t('hooks.everyTool'),
    hook.targets.length > 0 ? hook.targets.join(', ') : undefined,
    hook.guards?.length ? hook.guards.map((g) => t(`trust.guard.${g}`)).join(', ') : undefined,
    hook.expiresAt ? t('trust.until', { date: date.format(new Date(hook.expiresAt)) }) : undefined,
    hook.pattern ? t('hooks.patternOf', { pattern: hook.pattern }) : undefined,
    hook.maxChars ? t('hooks.capOf', { count: hook.maxChars }) : undefined,
    hook.mode === 'audit' ? t('hooks.auditOnly') : undefined,
    t('hooks.priorityOf', { priority: hook.priority }),
  ]
    .filter(Boolean)
    .join(' · ');
}

/** One rule, opened from its row: what it does, and removing it. */
function HookDialog({ hook, onClose }: { hook: AssistantHook; onClose: () => void }) {
  const { t } = useTranslation();
  const remove = useDeleteAssistantHook();
  return (
    <SideDialog eyebrow={t('hooks.eyebrow')} title={hook.name} onClose={onClose}>
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('hooks.actionLabel')}>{t(`hooks.explain.${hook.action}`)}</Fact>
          <Fact label={t('hooks.tools')}>
            {hook.tools.length > 0 ? hook.tools.join(', ') : t('hooks.everyTool')}
          </Fact>
          {hook.pattern && (
            <Fact label={t('hooks.pattern')} mono>
              {hook.pattern}
            </Fact>
          )}
          {hook.maxChars !== undefined && <Fact label={t('hooks.maxChars')}>{hook.maxChars}</Fact>}
          <Fact label={t('hooks.priority')}>{hook.priority}</Fact>
          <Fact label={t('hooks.mode')}>
            {t(hook.mode === 'audit' ? 'hooks.modeAudit' : 'hooks.modeActive')}
          </Fact>
        </FactList>
        <DangerPanel
          actions={[
            {
              title: t('hooks.delete', { name: hook.name }),
              body: t('hooks.deleteBody'),
              pending: remove.isPending,
              onClick: () => {
                remove.mutate(hook.id, { onSuccess: onClose });
              },
            },
          ]}
        >
          <ErrorText error={remove.error} />
        </DangerPanel>
      </Stack>
    </SideDialog>
  );
}

/** A hook as typed in the form. */
interface Draft {
  name: string;
  action: AssistantHookAction;
  tools: string;
  pattern: string;
  maxChars: string;
  priority: string;
  audit: boolean;
  guards: string[];
}

const emptyDraft: Draft = {
  name: '',
  action: 'deny',
  tools: '',
  pattern: '',
  maxChars: '',
  priority: '',
  audit: false,
  guards: [],
};

/** The request of a draft: tools split at commas, only the field its
 * action takes. */
function requestOf(
  draft: Draft,
  scope: AssistantHookScope,
  ownerId: string | undefined,
): AssistantHookRequest {
  const tools = draft.tools
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  return {
    scope,
    ...(ownerId ? { ownerId } : {}),
    name: draft.name,
    action: draft.action,
    ...(tools.length > 0 ? { tools } : {}),
    ...(draft.action === 'redact' ? { pattern: draft.pattern } : {}),
    ...(draft.action === 'cap' ? { maxChars: Number(draft.maxChars) } : {}),
    ...(draft.action === 'trust'
      ? {
          level: 'tool' as const,
          ...(draft.guards.length > 0
            ? { guards: draft.guards as NonNullable<AssistantHookRequest['guards']> }
            : {}),
        }
      : {}),
    ...(draft.priority.trim() === '' ? {} : { priority: Number(draft.priority) }),
    mode: draft.audit ? 'audit' : 'active',
  };
}

function NewHook({
  scope,
  ownerId,
  onClose,
}: {
  scope: AssistantHookScope;
  ownerId?: string | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateAssistantHook();
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const set = (change: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...change }));
  };
  return (
    <FormDialog
      eyebrow={t('hooks.eyebrow')}
      title={t('hooks.new')}
      submitLabel={t('hooks.add')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(requestOf(draft, scope, ownerId), { onSuccess: onClose });
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('hooks.name')}
        value={draft.name}
        maxLength={80}
        required
        onChange={(event) => {
          set({ name: event.target.value });
        }}
      />
      <Select
        id={`${id}-action`}
        label={t('hooks.actionLabel')}
        hint={t(`hooks.explain.${draft.action}`)}
        value={draft.action}
        onChange={(event) => {
          set({ action: event.target.value as AssistantHookAction });
        }}
      >
        {actionsOf(scope).map((a) => (
          <option key={a} value={a}>
            {t(`hooks.action.${a}`)}
          </option>
        ))}
      </Select>
      <RuleFields id={id} draft={draft} set={set} />
      <ErrorText error={create.error} invalid={t('hooks.invalid')} conflict={t('hooks.conflict')} />
    </FormDialog>
  );
}

/** The tools, the field the action takes, the priority and the mode. */
function RuleFields({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (change: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-tools`}
        label={t('hooks.tools')}
        hint={t('hooks.toolsHint')}
        value={draft.tools}
        onChange={(event) => {
          set({ tools: event.target.value });
        }}
      />
      {draft.action === 'trust' && <GuardFields id={id} draft={draft} set={set} />}
      {draft.action === 'redact' && (
        <TextField
          id={`${id}-pattern`}
          label={t('hooks.pattern')}
          hint={t('hooks.patternHint')}
          value={draft.pattern}
          maxLength={500}
          required
          onChange={(event) => {
            set({ pattern: event.target.value });
          }}
        />
      )}
      {draft.action === 'cap' && (
        <TextField
          id={`${id}-cap`}
          label={t('hooks.maxChars')}
          type="number"
          inputMode="numeric"
          min={100}
          max={100000}
          value={draft.maxChars}
          required
          onChange={(event) => {
            set({ maxChars: event.target.value });
          }}
        />
      )}
      <TextField
        id={`${id}-priority`}
        label={t('hooks.priority')}
        hint={t('hooks.priorityHint')}
        type="number"
        inputMode="numeric"
        min={-1000}
        max={1000}
        value={draft.priority}
        onChange={(event) => {
          set({ priority: event.target.value });
        }}
      />
      <Select
        id={`${id}-mode`}
        label={t('hooks.mode')}
        value={draft.audit ? 'audit' : 'active'}
        onChange={(event) => {
          set({ audit: event.target.value === 'audit' });
        }}
      >
        <option value="active">{t('hooks.modeActive')}</option>
        <option value="audit">{t('hooks.modeAudit')}</option>
      </Select>
    </>
  );
}

/** The guarded actions an organization's trust rule lifts besides its
 * tools' questions. */
function GuardFields({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (change: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  return (
    <fieldset className="hook-guards">
      <legend>{t('trust.guardsLabel')}</legend>
      {guards.map((g) => (
        <Checkbox
          key={g}
          id={`${id}-guard-${g}`}
          label={t(`trust.guard.${g}`)}
          checked={draft.guards.includes(g)}
          onChange={(event) => {
            set({
              guards: event.target.checked
                ? [...draft.guards, g]
                : draft.guards.filter((x) => x !== g),
            });
          }}
        />
      ))}
    </fieldset>
  );
}
