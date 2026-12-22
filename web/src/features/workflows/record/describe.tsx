// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { entryOf } from '../../../i18n/i18n';
import { useChannel, useTitle } from '../../chat';
import { useLabels } from '../../chat/labels';
import { useMe } from '../../identity';
import { usePersonLookup } from '../../people/directory';
import type { Workflow, WorkflowRun } from '../queries';

/** Where a workflow stands: on, turned off by a person, or paused by the
 * engine, which says why. */
export function stateOf(w: Workflow): 'on' | 'off' | 'paused' {
  if (w.enabled) return 'on';
  return w.pausedReason ? 'paused' : 'off';
}

const workflowTone = { on: 'ok', off: 'neutral', paused: 'warn' } as const;

/** A workflow's state as a pill: a word with its dot. A workspace
 * workflow on that paused in some channels (the admins' overview) says
 * in how many. */
export function WorkflowState({ workflow }: { workflow: Workflow }) {
  const { t } = useTranslation();
  const state = stateOf(workflow);
  if (state === 'on' && workflow.pausedChannels) {
    return (
      <StatusPill tone="warn">
        {t('workflows.state.pausedIn', { count: workflow.pausedChannels })}
      </StatusPill>
    );
  }
  return <StatusPill tone={workflowTone[state]}>{t(`workflows.state.${state}`)}</StatusPill>;
}

const runTone: Record<string, ComponentProps<typeof StatusPill>['tone']> = {
  queued: 'neutral',
  running: 'recorded',
  waiting: 'recorded',
  succeeded: 'ok',
  failed: 'danger',
  canceled: 'neutral',
  skipped: 'warn',
};

/** A run's or a step's state as a pill; a state this release does not
 * know shows as itself. */
export function RunState({ state }: { state: string }) {
  const { t } = useTranslation();
  return (
    <StatusPill tone={entryOf(runTone, state) ?? 'neutral'}>
      {t(`workflows.runState.${state}`)}
    </StatusPill>
  );
}

/** What starts a workflow, in words: its trigger's kind, and a command's
 * name. A kind this release does not know shows as itself. */
export function useTrigger() {
  const { t } = useTranslation();
  return (w: Workflow) => {
    const trigger = w.definition.trigger;
    const command = typeof trigger.command === 'string' ? trigger.command : '';
    return t(`workflows.trigger.${trigger.kind}`, { command });
  };
}

/** Where a workspace workflow's command starts a channel's own workflow
 * instead (the admins' overview), in words; undefined where it does
 * nowhere. */
export function useCommandTaken() {
  const { t } = useTranslation();
  return (w: Workflow) => {
    const command = w.definition.trigger.command;
    if (!w.commandTakenIn || typeof command !== 'string') return undefined;
    return t('workflows.commandTakenIn', { command, count: w.commandTakenIn });
  };
}

/** For its managers, that another command took a workflow's command
 * since it was saved, which the menu runs instead; undefined otherwise. */
export function useCommandShadowed() {
  const { t } = useTranslation();
  return (w: Workflow) => {
    const command = w.definition.trigger.command;
    if (!w.commandShadowed || !w.manageable || typeof command !== 'string') return undefined;
    return t('workflows.commandShadowed', { command });
  };
}

/** Whom a workflow acts for, by name: a workspace workflow for its own
 * account, no person; the caller's own as them. */
export function useOwner() {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  return (w: Workflow) => {
    if (w.scope === 'workspace') return t('workflows.ownAccount');
    // A person's own workflow acts as its person, who alone sees it.
    if (w.scope === 'person') return t('workflows.ownWorkflow');
    return w.ownerId
      ? (lookup(w.ownerId)?.displayName ?? t('workflows.someone'))
      : t('workflows.noOwner');
  };
}

/** The label that brings a workspace workflow to its channels, by name;
 * undefined for a channel's workflow. */
export function useLabelOf() {
  const { t } = useTranslation();
  const labels = useLabels().data;
  return (w: Workflow) => {
    if (w.scope !== 'workspace') return undefined;
    const name = labels?.find((l) => l.id === w.labelId)?.name;
    return t('workflows.byLabel', { label: name ?? t('workflows.someLabel') });
  };
}

/** Why a run, a step or a pause failed, in words; a code this release does
 * not know shows as itself. */
export function useReason() {
  const { t } = useTranslation();
  return (code: string) => t(`workflows.reason.${code}`);
}

/** What a run cost, in US dollars as the server estimates it. */
export function useCost() {
  const { i18n } = useTranslation();
  const format = new Intl.NumberFormat(regional(i18n.language), {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 4,
  });
  return (run: WorkflowRun) => (run.costUsd === undefined ? undefined : format.format(run.costUsd));
}

/** A channel's name as the sidebar shows it, once it is read. */
export function useChannelName(channelId: string) {
  const channel = useChannel(channelId).data;
  const title = useTitle();
  const me = useMe().data?.id ?? '';
  return channel ? title(channel, me) : undefined;
}
