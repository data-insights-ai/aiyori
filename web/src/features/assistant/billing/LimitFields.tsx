// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** A limit as typed: dollars, empty for none. */
export interface LimitText {
  monthly: string;
  person: string;
}

/** The limits as the API takes them: absent for none. */
export function limitsOf(text: LimitText, withPerson: boolean) {
  const usd = (raw: string) => (raw.trim() === '' ? {} : { v: Number(raw) });
  const monthly = usd(text.monthly);
  const person = withPerson ? usd(text.person) : {};
  return {
    ...('v' in monthly ? { monthlyLimitUsd: monthly.v } : {}),
    ...('v' in person ? { personLimitUsd: person.v } : {}),
  };
}

/** A limit as the form shows it. */
export function limitText(usd: number | undefined): string {
  return usd === undefined ? '' : String(usd);
}

/** The monthly limit of a key and, on an organization key, the default
 * limit of each person on it; empty for no limit. */
export function LimitFields({
  id,
  value,
  withPerson,
  onChange,
}: {
  id: string;
  value: LimitText;
  withPerson: boolean;
  onChange: (value: LimitText) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-monthly`}
        label={t('billing.keys.monthlyLimit')}
        hint={t('billing.keys.limitHint')}
        type="number"
        inputMode="decimal"
        min={0}
        max={1000000}
        step={0.01}
        value={value.monthly}
        onChange={(event) => {
          onChange({ ...value, monthly: event.target.value });
        }}
      />
      {withPerson && (
        <TextField
          id={`${id}-person`}
          label={t('billing.keys.personLimit')}
          hint={t('billing.keys.personLimitHint')}
          type="number"
          inputMode="decimal"
          min={0}
          max={1000000}
          step={0.01}
          value={value.person}
          onChange={(event) => {
            onChange({ ...value, person: event.target.value });
          }}
        />
      )}
    </>
  );
}

/** A provider key as it is typed: hidden, never filled in by the browser,
 * and never shown again once stored. */
export function SecretField({
  id,
  label,
  value,
  onChange,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <TextField
      id={id}
      label={label}
      hint={t('billing.keys.secretHint')}
      type="password"
      autoComplete="off"
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      required
      minLength={8}
      maxLength={1000}
      mono
    />
  );
}
