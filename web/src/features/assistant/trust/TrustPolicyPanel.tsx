// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Select, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type TrustPolicy, trustGroups, useSetTrustPolicy, useTrustPolicy } from './trustQueries';

const levels = ['ask', 'conversation', 'target', 'tool', 'all'] as const;

/** Administration → AI → Rules: how far people may let assistants act
 * without asking (docs/explanation/trust-rules.md). The judge of risky calls has no switch. */
export function TrustPolicyPanel() {
  const { t } = useTranslation();
  const policy = useTrustPolicy();
  const save = useSetTrustPolicy();
  const [draft, setDraft] = useState<TrustPolicy | undefined>(undefined);
  const p = policy.data;
  if (!p) return <ErrorText error={policy.error} />;
  const d = draft ?? p;
  return (
    <SettingsSection
      title={t('trust.policy.title')}
      facts={<PolicyFacts policy={p} />}
      onEdit={() => {
        setDraft(p);
      }}
      onSave={(done) => {
        save.mutate(d, { onSuccess: done });
      }}
      saving={save.isPending}
    >
      <Stack variant="form">
        <p className="hint">{t('trust.policy.intro')}</p>
        <PolicyFields
          draft={d}
          set={(change) => {
            setDraft({ ...d, ...change });
          }}
        />
        <ErrorText error={save.error} invalid={t('trust.policy.invalid')} />
      </Stack>
    </SettingsSection>
  );
}

/** The caps in words. */
function PolicyFacts({ policy: p }: { policy: TrustPolicy }) {
  const { t } = useTranslation();
  const onOff = (on: boolean) => t(on ? 'trust.on' : 'trust.off');
  return (
    <FactList layout="rows">
      {trustGroups.map((g) => (
        <Fact key={g} label={t(`trust.group.${g}`)}>
          {t(`trust.level.${p.maxLevels[g] ?? 'all'}`)}
        </Fact>
      ))}
      <Fact label={t('trust.policy.blanket')}>{onOff(p.blanket)}</Fact>
      <Fact label={t('trust.policy.internalMailOnly')}>
        {p.internalMailOnly ? p.internalDomains.join(', ') : onOff(false)}
      </Fact>
      <Fact label={t('trust.policy.ruleDays')}>
        {p.ruleDays === 0 ? t('trust.policy.noEnd') : t('trust.policy.days', { count: p.ruleDays })}
      </Fact>
      <Fact label={t('trust.policy.rates')}>
        {t('trust.policy.ratesOf', { calls: p.callsPerHour, external: p.externalPerHour })}
      </Fact>
      <Fact label={t('trust.policy.unattended')}>{onOff(p.unattended)}</Fact>
    </FactList>
  );
}

/** The caps as fields: the highest level per tool group, then the
 * switches, domains and limits. */
function PolicyFields({
  draft: d,
  set,
}: {
  draft: TrustPolicy;
  set: (change: Partial<TrustPolicy>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  // The domains as typed, so a comma stays while the next one is typed.
  const [domains, setDomains] = useState(d.internalDomains.join(', '));
  const check = (key: 'blanket' | 'internalMailOnly' | 'unattended', hint?: string) => (
    <Checkbox
      id={`${id}-${key}`}
      label={t(`trust.policy.${key}`)}
      {...(hint ? { description: hint } : {})}
      checked={d[key]}
      onChange={(event) => {
        set({ [key]: event.target.checked });
      }}
    />
  );
  const count = (
    key: 'ruleDays' | 'callsPerHour' | 'externalPerHour',
    min: number,
    max: number,
  ) => (
    <TextField
      id={`${id}-${key}`}
      label={t(`trust.policy.${key}`)}
      {...(key === 'ruleDays' ? { hint: t('trust.policy.ruleDaysHint') } : {})}
      type="number"
      inputMode="numeric"
      min={min}
      max={max}
      value={String(d[key])}
      required
      onChange={(event) => {
        set({ [key]: Math.trunc(Number(event.target.value)) });
      }}
    />
  );
  return (
    <>
      <LevelFields id={id} draft={d} set={set} />
      {check('blanket')}
      {check('internalMailOnly')}
      <TextField
        id={`${id}-domains`}
        label={t('trust.policy.domains')}
        hint={t('trust.policy.domainsHint')}
        value={domains}
        onChange={(event) => {
          setDomains(event.target.value);
          set({
            internalDomains: event.target.value
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean),
          });
        }}
      />
      {count('ruleDays', 0, 3650)}
      {count('callsPerHour', 1, 1000)}
      {count('externalPerHour', 1, 1000)}
      {check('unattended', t('trust.policy.unattendedHint'))}
    </>
  );
}

/** The highest level a person may choose, per tool group. */
function LevelFields({
  id,
  draft: d,
  set,
}: {
  id: string;
  draft: TrustPolicy;
  set: (change: Partial<TrustPolicy>) => void;
}) {
  const { t } = useTranslation();
  return trustGroups.map((g) => (
    <Select
      key={g}
      id={`${id}-${g}`}
      label={t(`trust.group.${g}`)}
      value={d.maxLevels[g] ?? 'all'}
      onChange={(event) => {
        set({ maxLevels: { ...d.maxLevels, [g]: event.target.value as (typeof levels)[number] } });
      }}
    >
      {levels.map((l) => (
        <option key={l} value={l}>
          {t(`trust.level.${l}`)}
        </option>
      ))}
    </Select>
  ));
}
