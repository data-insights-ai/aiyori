// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MultiComboBox } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Person } from '../../people/directory';
import { usePeopleSearch } from '../../people/picker';

/**
 * Picks one agent the directory finds as one types: those `keep` admits
 * (an outside agent, a hosted one), left out who needs no picking
 * (members). A second pick replaces the first.
 */
export function AgentPicker({
  id,
  label,
  hint,
  value,
  onChange,
  keep,
}: {
  id: string;
  label: string;
  hint: string;
  value: string | undefined;
  onChange: (agent: Person | undefined) => void;
  keep: (agent: Person) => boolean;
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const search = usePeopleSearch(query);
  const found = search.people.filter((p) => p.kind === 'agent' && !p.disabled && keep(p));
  const [picked, setPicked] = useState<Person>();
  const options = [...(picked && picked.id === value ? [picked] : []), ...found]
    .filter((p, i, all) => all.findIndex((o) => o.id === p.id) === i)
    .map((p) => ({
      value: p.id,
      label: p.displayName,
      marks: [
        {
          label: t(
            p.runtime === 'external'
              ? 'invocations.runtime.external'
              : 'invocations.runtime.hosted',
          ),
        },
      ],
    }));
  return (
    <MultiComboBox
      id={id}
      label={label}
      options={options}
      values={value ? [value] : []}
      onChange={(values) => {
        const next = values.at(-1);
        const agent = [...found, ...(picked ? [picked] : [])].find((p) => p.id === next);
        setPicked(agent);
        onChange(agent);
      }}
      onQueryChange={setQuery}
      loading={search.loading}
      loadingLabel={t('people.searching')}
      toggleLabel={t('people.toggle')}
      {...(query.trim() === '' ? {} : { emptyLabel: t('invocations.access.noAgent') })}
      removeLabel={(name) => t('people.remove', { name })}
      placeholder={t('invocations.access.agentPlaceholder')}
      hint={search.error ? t('people.failed') : hint}
      hintTone={search.error ? 'error' : 'neutral'}
    />
  );
}
