// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Checkbox,
  ChoiceGroup,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { AlwaysChoice } from './alwaysChoices';
import { type Always, type ConfirmationAsk, useTrustPolicy } from './trustQueries';

/** Why the call asks, when it is more than the tool asking by default:
 * the check's reason, three refusals, a rate cap or a guarded action,
 * and the destinations the person did not name. */
export function AskReason({ ask }: { ask: ConfirmationAsk | undefined }) {
  const { t } = useTranslation();
  if (!ask) return null;
  const unknown = ask.destinations
    .filter((d) => !d.known && d.kind !== 'query')
    .map((d) => d.value);
  const why =
    ask.reason === 'judge'
      ? t('trust.reason.judge', { reason: ask.judgeReason ?? '' })
      : ask.reason === 'judgeStreak' || ask.reason === 'rate' || ask.reason === 'guard'
        ? t(`trust.reason.${ask.reason}`, { guard: ask.guard ? t(`trust.guard.${ask.guard}`) : '' })
        : undefined;
  return (
    <>
      {why && <p>{why}</p>}
      {unknown.length > 0 && <p>{t('trust.newDestinations', { list: unknown.join(', ') })}</p>}
    </>
  );
}

/** "From now on" on a confirmation, as radio rows that show each choice
 * whole (a destination list can be long): only this time, or one of the
 * choices the organization allows, a rule for destinations also in runs
 * nobody waits on where the organization allows it. Every outbound tool
 * comes with a warning. onChange gets what to allow, or undefined. */
export function AlwaysAllow({
  id,
  choices,
  onChange,
}: {
  id: string;
  choices: AlwaysChoice[];
  onChange: (always: Always | undefined) => void;
}) {
  const { t } = useTranslation();
  const [value, setValue] = useState('');
  const [unattended, setUnattended] = useState(false);
  const policy = useTrustPolicy().data;
  if (choices.length === 0) return null;
  const tell = (key: string, alsoUnattended: boolean) => {
    setValue(key);
    setUnattended(alsoUnattended);
    const always = choices.find((c) => c.key === key)?.always;
    onChange(
      always && alsoUnattended && always.level === 'target'
        ? { ...always, unattended: true }
        : always,
    );
  };
  const targeted = choices.find((c) => c.key === value)?.always.level === 'target';
  return (
    <>
      <ChoiceGroup
        legend={t('trust.fromNowOn')}
        name={id}
        appearance="list"
        value={value}
        options={[
          { value: '', label: t('trust.choice.once') },
          ...choices.map((c) => ({ value: c.key, label: t(c.label, c.values ?? {}) })),
        ]}
        onChange={(key) => {
          tell(key, false);
        }}
      />
      {targeted && policy?.unattended && (
        <Checkbox
          id={`${id}-unattended`}
          label={t('trust.unattended')}
          checked={unattended}
          onChange={(event) => {
            tell(value, event.target.checked);
          }}
        />
      )}
      {value === 'all' && (
        <Notice tone="warn">
          <NoticeText>
            <NoticeTitle>{t('trust.allWarning')}</NoticeTitle>
            <NoticeBody>{t('trust.allWarningBody')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
    </>
  );
}
