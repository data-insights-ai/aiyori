// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Fact, FactList, Stack, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ModeChoice, SettingsSection, onlyEdited, useSettingsDraft } from '../../ui/page/settings';
import { ErrorText } from '../../ui/ErrorText';
import {
  type ScanningMode,
  type ScanningOverLimit,
  type ScanningSettings as Settings,
  type ScanningSettingsChange,
  type ScanningUnreachable,
  useScanningSettings,
  useUpdateScanningSettings,
} from './queries';

const modes: readonly ScanningMode[] = ['off', 'icap'];
const overLimits: readonly ScanningOverLimit[] = ['store', 'refuse'];
const unreachables: readonly ScanningUnreachable[] = ['hold', 'release'];
const mb = 1024 * 1024;

/** Administration → Malware scanning: off, or an ICAP scanner the
 * organization runs or buys, with the largest file it checks and what
 * happens to larger files and while it cannot be reached. */
export function ScanningSettings() {
  const { t } = useTranslation();
  const settings = useScanningSettings();
  return (
    <Stack gap={16}>
      <p className="hint">{t('scanning.admin.intro')}</p>
      <ErrorText error={settings.error} />
      {settings.data && <ScanningSection settings={settings.data} />}
    </Stack>
  );
}

/** What the form holds while it is open; sizes and times as typed. */
interface Draft {
  mode: ScanningMode;
  url: string;
  maxSize: string;
  overLimit: ScanningOverLimit;
  unreachable: ScanningUnreachable;
  releaseAfter: string;
  backfill: string;
}

const draftOf = (s: Settings): Draft => ({
  mode: s.mode,
  url: s.url ?? '',
  maxSize: String(Math.round(s.maxSize / mb)),
  overLimit: s.overLimit,
  unreachable: s.unreachable ?? 'hold',
  releaseAfter: String(s.releaseAfterMinutes ?? 60),
  backfill: String(s.backfillPerMinute ?? 60),
});

/** The change a saved form makes: the scanner's fields only for icap. */
function changeOf(d: Draft): ScanningSettingsChange {
  if (d.mode === 'off') return { mode: 'off' };
  return {
    mode: d.mode,
    url: d.url.trim(),
    maxSize: Number(d.maxSize) * mb,
    overLimit: d.overLimit,
    unreachable: d.unreachable,
    backfillPerMinute: Number(d.backfill),
    ...(d.unreachable === 'release' && { releaseAfterMinutes: Number(d.releaseAfter) }),
  };
}

const edited = onlyEdited(draftOf, changeOf);

/** The mode and, for a scanner, its address and rules, changed with Edit. */
function ScanningSection({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateScanningSettings();
  const { draft, set, section } = useSettingsDraft(settings, draftOf, edited, update);
  return (
    <SettingsSection
      title={t('scanning.admin.section')}
      saveLabel={t('scanning.admin.save')}
      facts={<Facts settings={settings} />}
      {...section}
    >
      <ModeChoice
        name={`${id}-mode`}
        legend={t('scanning.admin.mode')}
        label={(m) => t(`scanning.admin.modes.${m}`)}
        hint={(m) => t(`scanning.admin.modeHints.${m}`)}
        modes={modes}
        value={draft.mode}
        onChange={(mode) => {
          set({ mode });
        }}
      />
      {draft.mode === 'icap' && <ScannerFields id={id} draft={draft} set={set} />}
      <ErrorText error={update.error} invalid={t('scanning.admin.invalid')} />
    </SettingsSection>
  );
}

/** What is stored, and where files go. */
function Facts({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const on = settings.mode === 'icap';
  return (
    <FactList layout="stacked">
      <Fact label={t('scanning.admin.mode')}>{t(`scanning.admin.modes.${settings.mode}`)}</Fact>
      <Fact label={t('scanning.admin.where')}>
        {on ? settings.host : t('scanning.admin.whereOff')}
      </Fact>
      {on && (
        <>
          <Fact label={t('scanning.admin.maxSize')}>{Math.round(settings.maxSize / mb)}</Fact>
          <Fact label={t('scanning.admin.overLimit')}>
            {t(`scanning.admin.overLimits.${settings.overLimit}`)}
          </Fact>
          {settings.unreachable && (
            <Fact label={t('scanning.admin.unreachable')}>
              {t(`scanning.admin.unreachables.${settings.unreachable}`)}
            </Fact>
          )}
          {settings.unreachable === 'release' && (
            <Fact label={t('scanning.admin.releaseAfter')}>{settings.releaseAfterMinutes}</Fact>
          )}
          {settings.backfillPerMinute !== undefined && (
            <Fact label={t('scanning.admin.backfill')}>{settings.backfillPerMinute}</Fact>
          )}
          {settings.backfillWaiting !== undefined && (
            <Fact label={t('scanning.admin.backfillWaiting')}>
              {settings.backfillWaiting === 0
                ? t('scanning.admin.backfillDone')
                : t('scanning.admin.backfillLeft', { count: settings.backfillWaiting })}
            </Fact>
          )}
        </>
      )}
    </FactList>
  );
}

/** The scanner's address, the largest file it checks, and the rules for
 * larger files and for a scanner that cannot be reached. */
function ScannerFields({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-url`}
        label={t('scanning.admin.url')}
        hint={t('scanning.admin.urlHint')}
        required
        value={draft.url}
        maxLength={500}
        pattern="icaps?://.+/.+"
        onChange={(event) => {
          set({ url: event.target.value });
        }}
      />
      <TextField
        id={`${id}-size`}
        label={t('scanning.admin.maxSize')}
        hint={t('scanning.admin.maxSizeHint')}
        type="number"
        inputMode="numeric"
        min={1}
        max={1024}
        required
        value={draft.maxSize}
        onChange={(event) => {
          set({ maxSize: event.target.value });
        }}
      />
      <ChoiceGroup
        name={`${id}-over`}
        legend={t('scanning.admin.overLimit')}
        appearance="list"
        value={draft.overLimit}
        onChange={(value) => {
          set({ overLimit: value as ScanningOverLimit });
        }}
        options={overLimits.map((o) => ({ value: o, label: t(`scanning.admin.overLimits.${o}`) }))}
      />
      <ChoiceGroup
        name={`${id}-unreachable`}
        legend={t('scanning.admin.unreachable')}
        appearance="list"
        value={draft.unreachable}
        onChange={(value) => {
          set({ unreachable: value as ScanningUnreachable });
        }}
        options={unreachables.map((u) => ({
          value: u,
          label: t(`scanning.admin.unreachables.${u}`),
        }))}
      />
      <LaterFields id={id} draft={draft} set={set} />
    </>
  );
}

/** How long a file waits for a scanner that is down before it is
 * released, and how many stored files are checked a minute. */
function LaterFields({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      {draft.unreachable === 'release' && (
        <TextField
          id={`${id}-release`}
          label={t('scanning.admin.releaseAfter')}
          hint={t('scanning.admin.releaseAfterHint')}
          type="number"
          inputMode="numeric"
          min={5}
          max={10080}
          required
          value={draft.releaseAfter}
          onChange={(event) => {
            set({ releaseAfter: event.target.value });
          }}
        />
      )}
      <PaceField id={id} draft={draft} set={set} />
    </>
  );
}

/** How many stored files without a scan are checked a minute. */
function PaceField({
  id,
  draft,
  set,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  return (
    <TextField
      id={`${id}-backfill`}
      label={t('scanning.admin.backfill')}
      hint={t('scanning.admin.backfillHint')}
      type="number"
      inputMode="numeric"
      min={1}
      max={600}
      required
      value={draft.backfill}
      onChange={(event) => {
        set({ backfill: event.target.value });
      }}
    />
  );
}
