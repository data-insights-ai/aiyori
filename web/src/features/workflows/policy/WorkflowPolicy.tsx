// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup, Fact, FactList, Panel, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ModeChoice, SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import { useDays } from '../../compliance';
import { NumberField } from '../../workspace/settings';
import { SaveProblem } from '../../../ui/page/conflict';
import {
  type WorkflowLimitName,
  isFloor,
  limitNames,
  longestInterval,
  lowestLimits,
} from '../limitBounds';
import { useLimitWords } from '../limitWords';
import { useWorkflowKinds } from '../queries';
import {
  type WorkflowPolicy as Policy,
  type WorkflowPolicyChange,
  useSetWorkflowPolicy,
  useWorkflowPolicy,
} from './queries';

const creatorModes = ['managers', 'admins'] as const;

/** The text key of a limit's name in the workspace's policy: the
 * channel's own names the number of workflows for "this channel". */
const labelOf = (n: WorkflowLimitName) =>
  n === 'workflowsPerChannel' ? 'workflows.policy.workflowsPerChannel' : `workflows.limits.${n}`;

/** The fields as typed; stepKinds undefined while every kind is allowed. */
interface Draft {
  creators: Policy['creators'];
  stepKinds: string[] | undefined;
  limits: Record<WorkflowLimitName, string>;
  retentionDays: string;
  personWorkflows: boolean;
  workflowsPerPerson: string;
}

function draftOf(p: Policy): Draft {
  const limits = {} as Draft['limits'];
  for (const n of limitNames) limits[n] = String(p.limits[n]);
  return {
    creators: p.creators,
    stepKinds: p.stepKinds && [...p.stepKinds],
    limits,
    retentionDays: String(p.retentionDays),
    personWorkflows: p.personWorkflows,
    workflowsPerPerson: String(p.workflowsPerPerson),
  };
}

/** The range the policy takes for a limit: up to the operator's ceiling,
 * or for the shortest interval from its floor. */
function bounds(p: Policy, n: WorkflowLimitName) {
  return isFloor(n)
    ? { lo: p.ceilings[n], hi: longestInterval }
    : { lo: lowestLimits[n], hi: p.ceilings[n] };
}

function outside(p: Policy, n: WorkflowLimitName, raw: string) {
  const v = Number(raw);
  const { lo, hi } = bounds(p, n);
  return raw.trim() === '' || !Number.isInteger(v) || v < lo || v > hi ? { lo, hi } : undefined;
}

function changeOf(d: Draft, base: Policy): WorkflowPolicyChange {
  const limits = { ...base.limits };
  for (const n of limitNames) limits[n] = Number(d.limits[n]);
  return {
    version: base.version,
    creators: d.creators,
    ...(d.stepKinds ? { stepKinds: d.stepKinds } : {}),
    limits,
    retentionDays: Number(d.retentionDays || '0'),
    personWorkflows: d.personWorkflows,
    workflowsPerPerson: Number(d.workflowsPerPerson),
  };
}

/**
 * The workspace's policy for workflows, the admins' alone: who creates
 * them, which step kinds they use, their limits within the operator's
 * ceilings and how long run data is kept. Edit and Save change it from
 * the version read; a change another admin made meanwhile is said as a
 * conflict with Reload.
 */
export function WorkflowPolicy() {
  const { t } = useTranslation();
  const policy = useWorkflowPolicy();
  if (!policy.data) {
    return policy.error ? (
      <Panel title={t('workflows.policy.title')} heading={3}>
        <ErrorText error={policy.error} />
      </Panel>
    ) : null;
  }
  return <PolicyForm stored={policy.data} reload={policy.refetch} />;
}

function PolicyForm({
  stored,
  reload,
}: {
  stored: Policy;
  reload: () => Promise<{ data?: Policy | undefined }>;
}) {
  const { t } = useTranslation();
  const save = useSetWorkflowPolicy();
  const { draft, set, restart, section } = useSettingsDraft(stored, draftOf, changeOf, save);
  const invalid =
    limitNames.some((n) => outside(stored, n, draft.limits[n])) ||
    perPersonOutside(draft.workflowsPerPerson) !== undefined;
  return (
    <SettingsSection
      title={t('workflows.policy.title')}
      facts={<PolicyFacts policy={stored} />}
      {...section}
      onSave={(done) => {
        // A value past its bounds is marked on its field; the server
        // would refuse it.
        if (!invalid) section.onSave(done);
      }}
    >
      <PolicyFields stored={stored} draft={draft} set={set} />
      <SaveProblem
        error={save.error}
        conflict={t('workflows.policy.conflict')}
        invalid={t('workflows.policy.invalid')}
        reload={reload}
        restart={restart}
      />
    </SettingsSection>
  );
}

/** The policy as it is stored, in words. */
function PolicyFacts({ policy }: { policy: Policy }) {
  const { t } = useTranslation();
  const days = useDays();
  const { nameOf, valueOf } = useLimitWords();
  return (
    <FactList layout="stacked">
      <Fact label={t('workflows.policy.creators')}>
        {t(`workflows.policy.creatorsMode.${policy.creators}`)}
      </Fact>
      <Fact label={t('workflows.policy.stepKinds')}>
        {policy.stepKinds
          ? policy.stepKinds.map((k) => t(`workflows.kind.${k}`)).join(', ') ||
            t('workflows.policy.noKind')
          : t('workflows.policy.everyKind')}
      </Fact>
      {limitNames.map((n) => (
        <Fact
          key={n}
          label={
            n === 'workflowsPerChannel' ? t('workflows.policy.workflowsPerChannel') : nameOf(n)
          }
        >
          {valueOf(n, policy.limits[n])}
        </Fact>
      ))}
      <Fact label={t('workflows.limits.retentionDays')}>
        {policy.retentionDays > 0
          ? days(policy.retentionDays)
          : t('workflows.limits.channelRetention')}
      </Fact>
      <Fact label={t('workflows.policy.personWorkflows')}>
        {t(policy.personWorkflows ? 'workflows.policy.personOn' : 'workflows.policy.personOff')}
      </Fact>
      <Fact label={t('workflows.policy.workflowsPerPerson')}>{policy.workflowsPerPerson}</Fact>
    </FactList>
  );
}

function PolicyFields({
  stored,
  draft,
  set,
}: {
  stored: Policy;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Stack gap={16}>
      <ModeChoice
        name={`${id}-creators`}
        legend={t('workflows.policy.creators')}
        label={(m) => t(`workflows.policy.creatorsMode.${m}`)}
        hint={(m) => t(`workflows.policy.creatorsHint.${m}`)}
        modes={creatorModes}
        value={draft.creators}
        onChange={(creators) => {
          set({ creators });
        }}
      />
      <StepKinds id={id} draft={draft} set={set} />
      {limitNames.map((n) => {
        const wrong = outside(stored, n, draft.limits[n]);
        return (
          <NumberField
            key={n}
            id={`${id}-${n}`}
            label={t(labelOf(n))}
            hint={t('workflows.policy.between', bounds(stored, n))}
            error={wrong && t('workflows.policy.between', wrong)}
            value={draft.limits[n]}
            min={bounds(stored, n).lo}
            max={bounds(stored, n).hi}
            onChange={(v) => {
              set({ limits: { ...draft.limits, [n]: v } });
            }}
          />
        );
      })}
      <NumberField
        id={`${id}-retention`}
        label={t('workflows.limits.retentionDays')}
        hint={t('workflows.policy.retentionHint')}
        value={draft.retentionDays}
        min={0}
        max={36500}
        onChange={(v) => {
          set({ retentionDays: v });
        }}
      />
      <PersonFields id={id} draft={draft} set={set} />
    </Stack>
  );
}

/** The bounds of the workflows a person keeps. */
const perPerson = { lo: 1, hi: 1000 };

function perPersonOutside(raw: string) {
  const v = Number(raw);
  return raw.trim() === '' || !Number.isInteger(v) || v < perPerson.lo || v > perPerson.hi
    ? perPerson
    : undefined;
}

/** Whether people keep workflows of their own (Settings → Workflows), and
 * how many each. */
function PersonFields({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const wrong = perPersonOutside(draft.workflowsPerPerson);
  return (
    <>
      <Checkbox
        id={`${id}-person`}
        label={t('workflows.policy.personWorkflows')}
        description={t('workflows.policy.personWorkflowsHint')}
        checked={draft.personWorkflows}
        onChange={(event) => {
          set({ personWorkflows: event.target.checked });
        }}
      />
      <NumberField
        id={`${id}-per-person`}
        label={t('workflows.policy.workflowsPerPerson')}
        hint={t('workflows.policy.between', perPerson)}
        error={wrong && t('workflows.policy.between', wrong)}
        value={draft.workflowsPerPerson}
        min={perPerson.lo}
        max={perPerson.hi}
        onChange={(v) => {
          set({ workflowsPerPerson: v });
        }}
      />
    </>
  );
}

/** The step kinds of the catalog, each allowed or not; all of them stores
 * none, so a kind a later release adds is allowed too. */
function StepKinds({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const kinds = (useWorkflowKinds().data ?? []).filter((k) => k.role === 'step').map((k) => k.kind);
  const allowed = draft.stepKinds ?? kinds;
  return (
    <ChoiceGroup
      name={`${id}-kinds`}
      legend={t('workflows.policy.stepKinds')}
      hint={t('workflows.policy.stepKindsHint')}
      appearance="list"
      multiple
      value={allowed}
      options={kinds.map((k) => ({ value: k, label: t(`workflows.kind.${k}`) }))}
      onChange={(next) => {
        set({ stepKinds: kinds.every((x) => next.includes(x)) ? undefined : next });
      }}
    />
  );
}
