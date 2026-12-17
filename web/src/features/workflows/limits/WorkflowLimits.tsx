// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Fact,
  FactList,
  Notice,
  NoticeAction,
  NoticeTitle,
  Panel,
  Stack,
} from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import type { Channel } from '../../chat';
import { useDays } from '../../compliance';
import { useIsGuest } from '../../identity';
import { NumberField } from '../../workspace/settings';
import {
  type ChannelWorkflowLimits,
  type ChannelWorkflowLimitsChange,
  type WorkflowLimitName,
  useChannelWorkflowLimits,
  useSetChannelWorkflowLimits,
} from './queries';

/** Every limit in the order the API lists them. */
const names: readonly WorkflowLimitName[] = [
  'workflowsPerChannel',
  'runsPerHour',
  'runsAtOnce',
  'failuresBeforePause',
  'runDepth',
  'stepsPerDefinition',
  'branchesPerParallel',
  'minIntervalMinutes',
  'dataPerRun',
];

/** The shortest interval is the one limit a channel may only raise. */
const floor = (name: WorkflowLimitName) => name === 'minIntervalMinutes';

/** The fields as typed: empty follows the workspace's value. */
type Draft = Record<WorkflowLimitName | 'retentionDays', string>;

function draftOf(l: ChannelWorkflowLimits): Draft {
  const text = (v: number | undefined) => (v === undefined ? '' : String(v));
  const draft = { retentionDays: text(l.retentionDays) } as Draft;
  for (const n of names) draft[n] = text(l.limits[n]);
  return draft;
}

/** The smallest value of each limit the API takes; the shortest
 * interval's is the workspace's instead. */
const lowest: Record<WorkflowLimitName, number> = {
  workflowsPerChannel: 1,
  runsPerHour: 1,
  runsAtOnce: 1,
  failuresBeforePause: 1,
  runDepth: 0,
  stepsPerDefinition: 1,
  branchesPerParallel: 2,
  minIntervalMinutes: 1,
  dataPerRun: 1024,
};

/** The longest interval a schedule takes, a day in minutes. */
const longestInterval = 1440;

/** The range a channel may set a limit to: up to the workspace's value,
 * or for the shortest interval from it. */
function bounds(l: ChannelWorkflowLimits, name: WorkflowLimitName) {
  const ws = l.workspace[name];
  return floor(name) ? { lo: ws, hi: longestInterval } : { lo: lowest[name], hi: ws };
}

/** What is wrong with a typed value, or undefined: past the workspace's
 * value, or past what the API takes at all. */
function beyond(l: ChannelWorkflowLimits, name: WorkflowLimitName, raw: string) {
  if (raw.trim() === '') return undefined;
  const v = Number(raw);
  const { lo, hi } = bounds(l, name);
  if (v < lo)
    return floor(name)
      ? { key: 'workflows.limits.below', value: lo }
      : { key: 'workflows.limits.tooLow', value: lo };
  if (v > hi)
    return floor(name)
      ? { key: 'workflows.limits.tooHigh', value: hi }
      : { key: 'workflows.limits.above', value: hi };
  return undefined;
}

/** The longest period for run data a channel may set. */
const retentionMost = (l: ChannelWorkflowLimits) =>
  l.workspaceRetentionDays > 0 ? l.workspaceRetentionDays : 36500;

/** What is wrong with a typed period, or undefined. */
function retentionBeyond(l: ChannelWorkflowLimits, raw: string) {
  if (raw.trim() === '') return undefined;
  const v = Number(raw);
  if (v < 1) return { key: 'workflows.limits.tooLow', value: 1 };
  if (v > retentionMost(l))
    return l.workspaceRetentionDays > 0
      ? { key: 'workflows.limits.retentionAbove', value: l.workspaceRetentionDays }
      : { key: 'workflows.limits.tooHigh', value: retentionMost(l) };
  return undefined;
}

/**
 * A channel's own workflow limits and run-data retention, in its
 * settings: each within the workspace's value, which the field names as
 * its maximum (the shortest interval's as its minimum); an empty field
 * follows the workspace. Owners and admins change them with Edit and
 * Save, from the version they read; members read them. A direct
 * conversation and an end-to-end encrypted channel run no workflow.
 */
export function WorkflowLimits({ channel }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const guest = useIsGuest();
  const runsWorkflows = !guest && channel.kind !== 'direct' && !channel.encrypted;
  const limits = useChannelWorkflowLimits(channel.id, runsWorkflows);
  if (!runsWorkflows) return null;
  if (!limits.data) {
    return limits.error ? (
      <Panel title={t('workflows.limits.title')} heading={3}>
        <ErrorText error={limits.error} />
      </Panel>
    ) : null;
  }
  return limits.data.manageable && !channel.archived ? (
    <LimitsForm stored={limits.data} reload={limits.refetch} />
  ) : (
    <Panel title={t('workflows.limits.title')} heading={3}>
      <LimitFacts limits={limits.data} />
    </Panel>
  );
}

/** Each limit as it applies, and whether it is the channel's own. */
function LimitFacts({ limits }: { limits: ChannelWorkflowLimits }) {
  const { t } = useTranslation();
  const days = useDays();
  const ws = limits.workspaceRetentionDays;
  const retention =
    limits.retentionDays !== undefined
      ? ws > 0
        ? t('workflows.limits.ownValue', { value: days(limits.retentionDays), workspace: days(ws) })
        : days(limits.retentionDays)
      : ws > 0
        ? t('workflows.limits.workspaceValue', { value: days(limits.workspaceRetentionDays) })
        : t('workflows.limits.channelRetention');
  return (
    <FactList layout="stacked">
      {names.map((n) => (
        <Fact key={n} label={t(`workflows.limits.${n}`)}>
          {limits.limits[n] !== undefined
            ? t('workflows.limits.ownValue', {
                value: limits.effective[n],
                workspace: limits.workspace[n],
              })
            : t('workflows.limits.workspaceValue', { value: limits.effective[n] })}
        </Fact>
      ))}
      <Fact label={t('workflows.limits.retentionDays')}>{retention}</Fact>
    </FactList>
  );
}

function changeOf(stored: ChannelWorkflowLimits) {
  return (draft: Draft): ChannelWorkflowLimitsChange => {
    const limits: ChannelWorkflowLimitsChange['limits'] = {};
    for (const n of names) if (draft[n].trim() !== '') limits[n] = Number(draft[n]);
    return {
      version: stored.version,
      limits,
      ...(draft.retentionDays.trim() !== '' ? { retentionDays: Number(draft.retentionDays) } : {}),
    };
  };
}

function LimitsForm({
  stored,
  reload,
}: {
  stored: ChannelWorkflowLimits;
  reload: () => Promise<{ data?: ChannelWorkflowLimits | undefined }>;
}) {
  const { t } = useTranslation();
  const save = useSetChannelWorkflowLimits(stored.channelId);
  const { draft, set, section } = useSettingsDraft(stored, draftOf, changeOf(stored), save);
  const invalid =
    names.some((n) => beyond(stored, n, draft[n])) || retentionBeyond(stored, draft.retentionDays);
  const conflict = save.error instanceof ProblemError && save.error.status === 409;
  return (
    <SettingsSection
      title={t('workflows.limits.title')}
      facts={<LimitFacts limits={stored} />}
      {...section}
      onSave={(done) => {
        // A value past its bounds is marked on its field; the server
        // would refuse it.
        if (!invalid) section.onSave(done);
      }}
    >
      <p className="hint">{t('workflows.limits.hint')}</p>
      <LimitFields stored={stored} draft={draft} set={set} />
      {conflict ? (
        <ConflictNotice
          onReload={() => {
            void reload().then(({ data }) => {
              if (data) set(draftOf(data));
              save.reset();
            });
          }}
        />
      ) : (
        <ErrorText error={save.error} invalid={t('workflows.limits.invalid')} />
      )}
    </SettingsSection>
  );
}

/** Someone changed the limits since they were read: reload them. */
function ConflictNotice({ onReload }: { onReload: () => void }) {
  const { t } = useTranslation();
  return (
    <Notice variant="line" tone="danger">
      <NoticeTitle>{t('workflows.limits.conflict')}</NoticeTitle>
      <NoticeAction>
        <Button variant="secondary" size="sm" onClick={onReload}>
          {t('workflows.limits.reload')}
        </Button>
      </NoticeAction>
    </Notice>
  );
}

/** A field per limit and the retention, each with the workspace's value
 * as its bound and marked when past it. */
function LimitFields({
  stored,
  draft,
  set,
}: {
  stored: ChannelWorkflowLimits;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const wrongRetention = retentionBeyond(stored, draft.retentionDays);
  return (
    <Stack gap={12}>
      {names.map((n) => {
        const wrong = beyond(stored, n, draft[n]);
        return (
          <NumberField
            key={n}
            id={`${id}-${n}`}
            label={t(`workflows.limits.${n}`)}
            hint={t(floor(n) ? 'workflows.limits.atLeast' : 'workflows.limits.atMost', {
              value: stored.workspace[n],
            })}
            error={wrong && t(wrong.key, { value: wrong.value })}
            required={false}
            value={draft[n]}
            min={bounds(stored, n).lo}
            max={bounds(stored, n).hi}
            onChange={(v) => {
              set({ [n]: v });
            }}
          />
        );
      })}
      <NumberField
        id={`${id}-retention`}
        label={t('workflows.limits.retentionDays')}
        hint={
          stored.workspaceRetentionDays > 0
            ? t('workflows.limits.retentionAtMost', { value: stored.workspaceRetentionDays })
            : t('workflows.limits.retentionHint')
        }
        error={wrongRetention && t(wrongRetention.key, { value: wrongRetention.value })}
        required={false}
        value={draft.retentionDays}
        min={1}
        max={retentionMost(stored)}
        onChange={(v) => {
          set({ retentionDays: v });
        }}
      />
    </Stack>
  );
}
