// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Entry,
  EntryEnd,
  EntryList,
  Fact,
  FactList,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { entryOf } from '../../i18n/i18n';

import { SideDialog } from '../../ui/page/dialogs';
import { ErrorText } from '../../ui/ErrorText';
import { useDate } from '../people';
import { HoldForm } from './HoldForm';
import {
  type Hold,
  type HoldExport,
  useDownloadExport,
  useHoldExports,
  useReleaseHold,
  useRequestExport,
  useUpdateHold,
} from './queries';
import { ReasonDialog } from './ReasonDialog';
import { HoldSteps } from './Steps';

/** What the dialog asks a reason for, or the edit form it shows. */
type Step = 'edit' | 'release' | 'export' | null;

/** One hold, opened from its row: what it names, its exports, and for an
 * active one its change, release and a new export, each with a reason. */
export function HoldDialog({ hold, onClose }: { hold: Hold; onClose: () => void }) {
  const { t } = useTranslation();
  const [step, setStep] = useState<Step>(null);
  return (
    <SideDialog
      eyebrow={t('holds.title')}
      title={hold.matter}
      {...(hold.description ? { lede: hold.description } : {})}
      onClose={onClose}
    >
      <Stack gap={24}>
        <HoldFacts hold={hold} />
        {hold.active && (
          <Toolbar align="end">
            {(
              [
                ['edit', 'secondary'],
                ['export', 'secondary'],
                ['release', 'danger'],
              ] as const
            ).map(([s, variant]) => (
              <Button
                key={s}
                variant={variant}
                onClick={() => {
                  setStep(s);
                }}
              >
                {t(`holds.${s}`)}
              </Button>
            ))}
          </Toolbar>
        )}
        <Exports hold={hold} />
        <HoldSteps holdId={hold.id} />
      </Stack>
      {step !== null && (
        <StepDialog
          hold={hold}
          step={step}
          onClose={() => {
            setStep(null);
          }}
        />
      )}
    </SideDialog>
  );
}

/** What the hold names and since when. */
function HoldFacts({ hold }: { hold: Hold }) {
  const { t } = useTranslation();
  const date = useDate();
  const bound = (at: string | undefined) => (at ? date(at) : t('holds.open'));
  const names = (list: string[]) => list.join(', ') || t('holds.none');
  return (
    <FactList layout="stacked">
      <Fact label={t('holds.state')}>
        {hold.active
          ? t('holds.active')
          : t('holds.released', { when: date(hold.releasedAt ?? hold.updatedAt) })}
      </Fact>
      <Fact label={t('holds.custodians')}>
        {names(hold.custodians.map((c) => c.name || t('holds.erased')))}
      </Fact>
      <Fact label={t('holds.channels')}>
        {names(hold.channels.map((c) => c.name || t('holds.kind.unknown')))}
      </Fact>
      <Fact label={t('holds.range')}>{`${bound(hold.from)} – ${bound(hold.to)}`}</Fact>
    </FactList>
  );
}

/** The open step: the edit form, or the reason for a release or an export. */
function StepDialog({
  hold,
  step,
  onClose,
}: {
  hold: Hold;
  step: Exclude<Step, null>;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const release = useReleaseHold(hold.id);
  const request = useRequestExport(hold.id);
  // The hold as the form opened on it: a later version is someone else's.
  const [base] = useState(hold);
  const update = useUpdateHold(base);
  if (step === 'edit') return <HoldForm hold={base} save={update} onClose={onClose} />;
  const act = step === 'release' ? release : request;
  return (
    <ReasonDialog
      title={
        step === 'release'
          ? t('holds.releaseTitle', { matter: hold.matter })
          : t('holds.exportTitle')
      }
      lede={t(step === 'release' ? 'holds.releaseLede' : 'holds.exportLede')}
      submitLabel={t(`holds.${step}`)}
      pending={act.isPending}
      error={act.error}
      onSubmit={(reason) => {
        act.mutate(reason, { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}

const tone = {
  queued: 'neutral',
  running: 'neutral',
  ready: 'ok',
  downloaded: 'neutral',
  failed: 'warn',
  expired: 'neutral',
} as const;

/** The hold's exports, newest first; a ready one downloads once. */
function Exports({ hold }: { hold: Hold }) {
  const { t } = useTranslation();
  const exports = useHoldExports(hold.id);
  return (
    <Stack gap={12}>
      <h3>{t('holds.exports')}</h3>
      <ErrorText error={exports.error} />
      {exports.data?.length === 0 && <p className="hint">{t('holds.noExports')}</p>}
      {exports.data && exports.data.length > 0 && (
        <EntryList label={t('holds.exports')}>
          {exports.data.map((e) => (
            <ExportEntry key={e.id} holdId={hold.id} entry={e} />
          ))}
        </EntryList>
      )}
    </Stack>
  );
}

function ExportEntry({ holdId, entry }: { holdId: string; entry: HoldExport }) {
  const { t } = useTranslation();
  const date = useDate();
  const [asking, setAsking] = useState(false);
  const download = useDownloadExport(holdId, entry.id);
  const written = entry.state === 'ready' || entry.state === 'downloaded';
  return (
    <Entry>
      <span>
        {date(entry.requestedAt)}
        {written &&
          ` · ${t('holds.exportSummary', { messages: entry.messages, files: entry.files })}`}
      </span>
      <EntryEnd>
        <StatusPill tone={entryOf(tone, entry.state) ?? 'neutral'}>
          {t(`holds.exportState.${entry.state}`)}
        </StatusPill>
        {entry.state === 'ready' && (
          <Button
            size="sm"
            onClick={() => {
              setAsking(true);
            }}
          >
            {t('holds.download')}
          </Button>
        )}
      </EntryEnd>
      {asking && (
        <ReasonDialog
          title={t('holds.downloadTitle')}
          lede={t('holds.downloadLede')}
          submitLabel={t('holds.download')}
          pending={download.isPending}
          error={download.error}
          onSubmit={(reason) => {
            download.mutate(reason, {
              onSuccess: () => {
                setAsking(false);
              },
            });
          }}
          onClose={() => {
            setAsking(false);
          }}
        />
      )}
    </Entry>
  );
}
