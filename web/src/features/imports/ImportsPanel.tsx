// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, RecordDetail, RecordStatus, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { entryOf } from '../../i18n/i18n';

import { useTimeZone } from '../people';
import { useClock } from '../people/preferences';
import { zoned } from '../../ui/when';

import { Collection, RecordRow } from '../../ui/lists/collection';
import { ErrorText } from '../../ui/ErrorText';
import { ImportDialog } from './ImportDialog';
import { type Import, useImports } from './importQueries';
import { UploadImportDialog } from './UploadImportDialog';

const tones = {
  uploading: 'quiet',
  analyzing: 'quiet',
  ready: 'neutral',
  importing: 'inferred',
  done: 'ok',
  failed: 'danger',
} as const;

/** Imports from Mattermost: upload an export, then pick its team in a side
 * dialog that also shows what an import made and skipped. import.updated
 * keeps the list current; nothing polls. */
export function ImportsPanel() {
  const { t } = useTranslation();
  const imports = useImports();
  const [uploading, setUploading] = useState(false);
  const [open, setOpen] = useState<string>();
  const shown = imports.data?.find((i) => i.id === open);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={imports.error} />}
        title={t('imports.title')}
        note={t('imports.intro')}
        newLabel={t('imports.upload')}
        onNew={() => {
          setUploading(true);
        }}
        pending={imports.isPending}
        empty={
          imports.data?.length === 0 && {
            title: t('imports.none'),
            body: t('imports.noneBody'),
          }
        }
      >
        {imports.data?.map((run) => (
          <ImportRow key={run.id} run={run} onOpen={setOpen} />
        ))}
      </Collection>
      {uploading && (
        <UploadImportDialog
          onClose={() => {
            setUploading(false);
          }}
        />
      )}
      {shown && (
        <ImportDialog
          run={shown}
          onClose={() => {
            setOpen(undefined);
          }}
        />
      )}
    </Stack>
  );
}

/** One import: when it came, how far it is; it opens to start it or
 * to show what it made. */
function ImportRow({ run, onOpen }: { run: Import; onOpen: (id: string) => void }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const day = new Intl.DateTimeFormat(regional(i18n.language), {
    ...zoned(zone),
    ...clock,
    dateStyle: 'medium',
    timeStyle: 'short',
  });
  const count = new Intl.NumberFormat(regional(i18n.language));
  return (
    <RecordRow
      title={t('imports.row', { date: day.format(new Date(run.createdAt)) })}
      onOpen={() => {
        onOpen(run.id);
      }}
    >
      <RecordStatus>
        <Badge tone={entryOf(tones, run.state) ?? 'neutral'} track="prose">
          {t(`imports.states.${run.state}`)}
        </Badge>
      </RecordStatus>
      <RecordDetail>
        {[
          `${t('imports.lines')} ${lines(run, count)}`,
          `${t('imports.counts.messages')} ${count.format(run.counts.messages)}`,
        ].join(' · ')}
      </RecordDetail>
    </RecordRow>
  );
}

/** Lines done of all, or done alone while the archive is read. */
function lines(run: Import, count: Intl.NumberFormat): string {
  if (run.state === 'ready' || run.state === 'analyzing' || run.state === 'uploading')
    return count.format(run.linesTotal || run.linesDone);
  return `${count.format(run.linesDone)} / ${count.format(run.linesTotal)}`;
}
