// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  FilterBar,
  FilterBarEnd,
  FilterBarItem,
  FilterBarSheet,
  FilterSelect,
  Menu,
  MenuItem,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { Download } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { AccountField } from '../identity/accounts';
import { ErrorText } from '../../ui/ErrorText';
import { AuditTable } from './AuditTable';
import { type AuditFilter, auditActions, useAuditEvents, useAuditExport } from './queries';

const none: AuditFilter = { actor: '', action: '', since: '', until: '' };

/** The audit log for admins: filter it, read it, export it. The API refuses it to anyone else. */
export function AuditPage() {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<AuditFilter>(none);
  const events = useAuditEvents(filter);
  const retention = events.data?.pages[0]?.retentionDays;
  return (
    <Stack>
      {retention !== undefined && <p className="hint">{t('audit.intro', { days: retention })}</p>}
      <Filters filter={filter} onChange={setFilter} />
      <ErrorText error={events.error} invalid={t('audit.invalid')} />
      {events.data && (
        <AuditTable events={events.data.pages.flatMap((p) => p.items)} list={events} />
      )}
    </Stack>
  );
}

/**
 * Who, which action and which days, as every list's filters
 * (`FilterBar`): in one row that folds into the Filters sheet as it
 * narrows, so on a phone the entries show at once. The days stand in the
 * sheet alone, with their labels; the export of what the filters match
 * stays at the bar's end.
 */
function Filters({
  filter,
  onChange,
}: {
  filter: AuditFilter;
  onChange: (f: AuditFilter) => void;
}) {
  const { t } = useTranslation();
  const exporting = useAuditExport(filter);
  const set = (key: keyof AuditFilter) => (value: string) => {
    onChange({ ...filter, [key]: value });
  };
  return (
    <Stack gap={8}>
      <FilterBar
        label={t('audit.filters')}
        role="search"
        filtersLabel={t('ui.filters')}
        countUnit={t('ui.filtersSet')}
        closeLabel={t('ui.close')}
        doneLabel={t('ui.done')}
        clearLabel={t('ui.clearAll')}
        count={[filter.since, filter.until].filter(Boolean).length}
        onClear={() => {
          onChange(none);
        }}
      >
        <FilterBarItem name="actor" grow active={filter.actor !== ''}>
          {(place) => (
            // A search of every account, disabled ones too: it works with
            // thousands.
            <AccountField
              id={`audit-actor-${place}`}
              label={t('audit.actor')}
              hideLabel={place === 'bar'}
              placeholder={t('audit.anyone')}
              value={filter.actor}
              onChange={set('actor')}
            />
          )}
        </FilterBarItem>
        <FilterBarItem name="action" active={filter.action !== ''}>
          {(place) => (
            <FilterSelect
              id={`audit-action-${place}`}
              place={place}
              label={t('audit.action')}
              all={t('audit.anyAction')}
              value={filter.action}
              options={auditActions.map((a) => ({ value: a, label: t(`audit.actions.${a}`) }))}
              onChange={set('action')}
            />
          )}
        </FilterBarItem>
        <FilterBarSheet>
          <TextField
            id="audit-since"
            type="date"
            label={t('audit.since')}
            value={filter.since}
            onChange={(e) => {
              set('since')(e.target.value);
            }}
          />
          <TextField
            id="audit-until"
            type="date"
            label={t('audit.until')}
            value={filter.until}
            onChange={(e) => {
              set('until')(e.target.value);
            }}
          />
        </FilterBarSheet>
        <FilterBarEnd>
          <ExportMenu exporting={exporting} />
        </FilterBarEnd>
      </FilterBar>
      <ErrorText error={exporting.error} invalid={t('audit.invalid')} />
    </Stack>
  );
}

/** The export of what the filters match, in either format. */
function ExportMenu({ exporting }: { exporting: ReturnType<typeof useAuditExport> }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('audit.export')}
      align="end"
      trigger={(props) => (
        <Button {...props} variant="secondary" loading={exporting.isPending}>
          <Download aria-hidden />
          {t('audit.export')}
        </Button>
      )}
    >
      {(['csv', 'json'] as const).map((format) => (
        <MenuItem
          key={format}
          onSelect={() => {
            setOpen(false);
            exporting.mutate(format);
          }}
        >
          {t(format === 'csv' ? 'audit.exportCsv' : 'audit.exportJson')}
        </MenuItem>
      ))}
    </Menu>
  );
}
