// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  FilterBar,
  FilterBarEnd,
  FilterBarItem,
  FilterSelect,
  SearchField,
} from '@data-insights-ai/ui';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

/** One choice above a list, a design system FilterSelect: a filter, whose
 * first value is what it is when nothing is set (all, everyone) and which
 * counts as set otherwise; the order (`kind: 'sort'`); or a choice that
 * always has a value and says it (`kind: 'choice'`, what a table groups
 * by). Neither of the last two counts as set. */
export interface ListChoice {
  name: string;
  label: string;
  value: string;
  values: readonly string[];
  words: (value: string) => string;
  onChange: (value: string) => void;
  kind?: 'sort' | 'choice';
  /** Stays in the bar at every width, as the search does: the only choice of
   * a bar without a search, which would otherwise fold into a lone trigger. */
  keep?: boolean;
}

/**
 * The search, a field and the choices above a list, as the design system's
 * `FilterBar`: one row at every width, the choices folding into its sheet
 * as the row narrows, the search and the field kept. Every list with a
 * search or a filter uses it, and a list searched elsewhere (the results
 * of the app bar's search) for its choices alone.
 */
export function ListFilters({
  label,
  search,
  field,
  choices = [],
  end,
}: {
  /** Names the search landmark, or the group without a search: "Find files". */
  label: string;
  search?: Search;
  /** A field of the list's own that stays in the bar: the channel whose
   * rules show, the month of a usage table. */
  field?: ReactNode;
  choices?: readonly ListChoice[];
  /** Actions at the bar's end that never fold, such as an invitation. */
  end?: ReactNode;
}) {
  const { t } = useTranslation();
  const set = choices.filter((c) => c.kind === undefined && c.value !== c.values[0]);
  const ownId = useId();
  const id = search?.id ?? ownId;
  return (
    <FilterBar
      label={label}
      role={search ? 'search' : 'group'}
      filtersLabel={t('ui.filters')}
      countUnit={t('ui.filtersSet')}
      closeLabel={t('ui.close')}
      doneLabel={t('ui.done')}
      clearLabel={t('ui.clearAll')}
      onClear={() => {
        search?.onChange('');
        for (const c of set) c.onChange(c.values[0] ?? '');
      }}
    >
      {search && (
        <FilterBarItem name="search" keep grow>
          {(place) => <SearchBox search={search} place={place} />}
        </FilterBarItem>
      )}
      {field !== undefined && (
        <FilterBarItem name="field" keep grow={!search}>
          {() => field}
        </FilterBarItem>
      )}
      {choices.map((c) => (
        <FilterBarItem key={c.name} name={c.name} keep={c.keep ?? false} active={set.includes(c)}>
          {(place) => <ChoiceSelect id={`${id}-${c.name}-${place}`} choice={c} place={place} />}
        </FilterBarItem>
      ))}
      {end !== undefined && <FilterBarEnd>{end}</FilterBarEnd>}
    </FilterBar>
  );
}

interface Search {
  id: string;
  label: string;
  placeholder: string;
  maxLength: number;
  value: string;
  onChange: (text: string) => void;
}

function SearchBox({ search, place }: { search: Search; place: 'bar' | 'sheet' }) {
  return (
    <SearchField
      // "/" starts a command in the composer, never a search.
      shortcut=""
      id={place === 'sheet' ? `${search.id}-sheet` : search.id}
      label={search.label}
      placeholder={search.placeholder}
      maxLength={search.maxLength}
      value={search.value}
      onChange={(e) => {
        search.onChange(e.target.value);
      }}
    />
  );
}

/** A filter with its first value as "all", or the order or a choice with
 * every value its own. */
function ChoiceSelect({
  id,
  choice,
  place,
}: {
  id: string;
  choice: ListChoice;
  place: 'bar' | 'sheet';
}) {
  const filter = choice.kind === undefined;
  const [first = '', ...rest] = choice.values;
  const options = (filter ? rest : choice.values).map((v) => ({
    value: v,
    label: choice.words(v),
  }));
  return (
    <FilterSelect
      id={id}
      place={place}
      label={choice.label}
      {...(filter ? { all: choice.words(first) } : {})}
      {...(choice.kind === 'sort' ? { kind: 'sort' as const } : {})}
      value={filter && choice.value === first ? '' : choice.value}
      options={options}
      onChange={(v) => {
        choice.onChange(v || first);
      }}
    />
  );
}
