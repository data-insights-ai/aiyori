// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Fact, FactList, Panel, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SaveProblem } from '../../../ui/page/conflict';
import { ModeChoice, SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import { useTemplateTexts } from '../texts';
import { NumberField } from '../../workspace/settings';
import { type Policy, type PolicyChange, useSetTemplatePolicy, useTemplatePolicy } from './queries';

const who = ['everyone', 'admins'] as const;
const rights = ['apply', 'writePerson', 'writeWorkspace'] as const;
const limits = ['perPerson', 'workspace', 'kilobytes', 'parts', 'channels'] as const;
type Limit = (typeof limits)[number];

/** The fields as typed; the size in KiB. */
type Draft = Pick<Policy, (typeof rights)[number] | 'hidden'> & { limits: Record<Limit, string> };

const kib = 1024;

/** The limits in what a person reads: a size in whole KiB, rounded up. */
const numbersOf = (l: Policy['limits']): Record<Limit, number> => ({
  perPerson: l.perPerson,
  workspace: l.workspace,
  kilobytes: Math.ceil(l.definitionBytes / kib),
  parts: l.parts,
  channels: l.channels,
});

function draftOf(p: Policy): Draft {
  const numbers = numbersOf(p.limits);
  const typed = Object.fromEntries(limits.map((l) => [l, String(numbers[l])]));
  return {
    apply: p.apply,
    writePerson: p.writePerson,
    writeWorkspace: p.writeWorkspace,
    hidden: p.hidden,
    limits: typed as Record<Limit, string>,
  };
}

const changeOf = ({ limits: typed, ...rights }: Draft, base: Policy): PolicyChange => ({
  version: base.version,
  ...rights,
  limits: {
    perPerson: Number(typed.perPerson),
    workspace: Number(typed.workspace),
    // A size left alone keeps its bytes.
    definitionBytes:
      typed.kilobytes === String(numbersOf(base.limits).kilobytes)
        ? base.limits.definitionBytes
        : Number(typed.kilobytes) * kib,
    parts: Number(typed.parts),
    channels: Number(typed.channels),
  },
});

const outside = (raw: string, max: number) => {
  const v = Number(raw);
  return raw.trim() === '' || !Number.isInteger(v) || v < 1 || v > max;
};

/**
 * The workspace's policy for templates, the admins' alone: who applies
 * and who writes them, which shipped ones are offered, and the limits. A
 * change another admin made meanwhile is said as a conflict with Reload.
 */
export function TemplatePolicy() {
  const { t } = useTranslation();
  const policy = useTemplatePolicy();
  if (policy.data) return <PolicyForm stored={policy.data} reload={policy.refetch} />;
  if (!policy.error) return null;
  return (
    <Panel title={t('templates.policy.title')} heading={3}>
      <ErrorText error={policy.error} />
    </Panel>
  );
}

interface FormProps {
  stored: Policy;
  reload: () => Promise<{ data?: Policy | undefined }>;
}

function PolicyForm({ stored, reload }: FormProps) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetTemplatePolicy();
  const { draft, set, restart, section } = useSettingsDraft(stored, draftOf, changeOf, save);
  const ceilings = numbersOf(stored.ceilings);
  const invalid = limits.some((l) => outside(draft.limits[l], ceilings[l]));
  return (
    <SettingsSection
      title={t('templates.policy.title')}
      facts={<PolicyFacts policy={stored} />}
      {...section}
      onSave={(done) => {
        // A value past its bounds is marked on its field.
        if (!invalid) section.onSave(done);
      }}
    >
      <Stack gap={16}>
        {rights.map((r) => (
          <ModeChoice
            key={r}
            name={`${id}-${r}`}
            legend={t(`templates.policy.${r}`)}
            label={(m) => t(`templates.policy.who.${m}`)}
            hint={(m) => t(`templates.policy.whoHint.${m}`)}
            modes={who}
            value={draft[r]}
            onChange={(m) => {
              set({ [r]: m });
            }}
          />
        ))}
        <Offered id={id} policy={stored} hidden={draft.hidden} set={set} />
        {limits.map((l) => (
          <NumberField
            key={l}
            id={`${id}-${l}`}
            label={t(`templates.policy.limit.${l}`)}
            hint={t('templates.policy.upTo', { max: ceilings[l] })}
            error={
              outside(draft.limits[l], ceilings[l])
                ? t('templates.policy.upTo', { max: ceilings[l] })
                : undefined
            }
            value={draft.limits[l]}
            min={1}
            max={ceilings[l]}
            onChange={(v) => {
              set({ limits: { ...draft.limits, [l]: v } });
            }}
          />
        ))}
      </Stack>
      <SaveProblem
        error={save.error}
        conflict={t('templates.policy.conflict')}
        invalid={t('templates.policy.invalid')}
        reload={reload}
        restart={restart}
      />
    </SettingsSection>
  );
}

/** The shipped templates, each offered or not. */
function Offered({
  id,
  policy,
  hidden,
  set,
}: {
  id: string;
  policy: Policy;
  hidden: string[];
  set: (patch: { hidden: string[] }) => void;
}) {
  const { t } = useTranslation();
  const texts = useTemplateTexts();
  const ids = policy.shipped.map((s) => s.id);
  return (
    <ChoiceGroup
      name={`${id}-offered`}
      legend={t('templates.policy.offered')}
      hint={t('templates.policy.offeredHint')}
      appearance="list"
      multiple
      value={ids.filter((x) => !hidden.includes(x))}
      options={policy.shipped.map((s) => ({ value: s.id, label: texts(s.texts).title }))}
      onChange={(offered) => {
        set({ hidden: ids.filter((x) => !offered.includes(x)) });
      }}
    />
  );
}

/** The policy as it is stored, in words. */
function PolicyFacts({ policy }: { policy: Policy }) {
  const { t } = useTranslation();
  const texts = useTemplateTexts();
  const numbers = numbersOf(policy.limits);
  const hidden = policy.shipped
    .filter((s) => policy.hidden.includes(s.id))
    .map((s) => texts(s.texts).title);
  return (
    <FactList layout="stacked">
      {rights.map((r) => (
        <Fact key={r} label={t(`templates.policy.${r}`)}>
          {t(`templates.policy.who.${policy[r]}`)}
        </Fact>
      ))}
      <Fact label={t('templates.policy.hidden')}>
        {hidden.join(', ') || t('templates.policy.noneHidden')}
      </Fact>
      {limits.map((l) => (
        <Fact key={l} label={t(`templates.policy.limit.${l}`)}>
          {numbers[l]}
        </Fact>
      ))}
    </FactList>
  );
}
