// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { SearchField } from '@data-insights-ai/ui';
import { useNavigate, useRouterState } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { queryOf } from './queries';
import { searchParams } from './searchParams';
import './search.css';

/** The search of the app bar: Enter opens the results page. On the
 * results page it shows the search that is open, and a new one keeps its
 * order. It takes no key: "/" starts a command in the composer. Ctrl+K
 * opens the quick switcher, which searches the messages too
 * (chat/QuickSwitcher). */
export function SearchBox() {
  const open = useRouterState({
    select: (s): string => {
      const search: unknown = s.location.search;
      return s.location.pathname === '/search' ? queryOf(search) : '';
    },
  });
  const sort = useRouterState({
    select: (s) =>
      s.location.pathname === '/search'
        ? searchParams(s.location.search as Record<string, unknown>).sort
        : undefined,
  });
  // A new key starts the field over with the search that is open.
  return <SearchForm key={open} open={open} sort={sort} />;
}

function SearchForm({ open, sort }: { open: string; sort: 'relevance' | undefined }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [value, setValue] = useState(open);

  return (
    <form
      role="search"
      className="app-search"
      onSubmit={(event) => {
        event.preventDefault();
        const q = value.trim();
        if (q !== '') void navigate({ to: '/search', search: sort ? { q, sort } : { q } });
      }}
    >
      <SearchField
        id="app-search"
        // "/" starts a command in the composer, never a search.
        shortcut=""
        label={t('search.label')}
        placeholder={t('search.placeholder')}
        maxLength={500}
        value={value}
        onChange={(event) => {
          setValue(event.target.value);
        }}
      />
    </form>
  );
}
