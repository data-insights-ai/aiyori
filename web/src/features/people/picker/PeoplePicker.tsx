// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MultiComboBox, type MultiComboBoxOption } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePeopleSearch } from './usePeopleSearch';

/**
 * Picks people from the directory: an accessible combobox (the design
 * system's MultiComboBox, WAI-ARIA combobox pattern) that searches the
 * server as one types, so it works with thousands of accounts. The chosen
 * stand in the field as chips; Backspace in the empty field removes the
 * last. It is for adding people (a conversation, members), so it offers
 * only entries the caller may add: never another person's assistant or
 * service account. `direct` offers whom the caller may write to directly
 * (a direct conversation, a forward): any service account too.
 * `exclude` leaves out who needs no picking (the caller, members).
 * `peopleOnly` leaves out assistants and service accounts (a group's
 * members are people). `also` offers more than the directory, such as a
 * channel's groups, filtered here by what is typed. An
 * option shows the title and marks an assistant; the design system's
 * options take no image, so no avatar.
 */
export function PeoplePicker({
  id,
  label,
  values,
  onChange,
  exclude = [],
  hint,
  invalid = false,
  peopleOnly = false,
  direct = false,
  also = [],
}: {
  id: string;
  label: string;
  values: string[];
  onChange: (values: string[]) => void;
  exclude?: readonly string[];
  hint?: string;
  /** The hint says what is wrong with the choice, and marks the field. */
  invalid?: boolean;
  peopleOnly?: boolean;
  direct?: boolean;
  also?: readonly MultiComboBoxOption[];
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const search = usePeopleSearch(query);
  const options = search.people
    .filter(
      (p) =>
        (direct ? p.directable : p.addable) &&
        !exclude.includes(p.id) &&
        (!peopleOnly || p.kind === 'person'),
    )
    .map((p) => ({
      value: p.id,
      label: p.displayName,
      ...(p.title ? { detail: [p.title] } : {}),
      ...(p.kind === 'assistant' ? { marks: [{ label: t('people.assistant') }] } : {}),
    }));
  const typed = query.trim().toLowerCase();
  const extra = also.filter((o) => o.label.toLowerCase().includes(typed));
  return (
    <MultiComboBox
      id={id}
      label={label}
      options={[...extra, ...options]}
      values={values}
      onChange={onChange}
      onQueryChange={setQuery}
      loading={search.loading}
      loadingLabel={t('people.searching')}
      toggleLabel={t('people.toggle')}
      {...(query.trim() === '' ? {} : { emptyLabel: t('people.none') })}
      removeLabel={(name) => t('people.remove', { name })}
      placeholder={t('people.placeholder')}
      hint={search.error ? t('people.failed') : (hint ?? t('people.hint'))}
      hintTone={search.error || invalid ? 'error' : 'neutral'}
    />
  );
}
