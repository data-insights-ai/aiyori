// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CodeBlock,
  Fact,
  FactList,
  Panel,
  PanelLead,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
  Switch,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../ui/lists/collection';
import { LoadMore } from '../../ui/lists/LoadMore';
import { ErrorText } from '../../ui/ErrorText';
import { useDate } from '../people';
import { HoldDialog } from './HoldDialog';
import { HoldForm } from './HoldForm';
import {
  useCreateHold,
  useExportKey,
  useHolds,
  useHoldSettings,
  useSetHoldSettings,
} from './queries';
import { ReasonDialog } from './ReasonDialog';
import { HoldSteps } from './Steps';

/** /admin/legal-holds: the legal holds, for compliance accounts alone.
 * "New hold" names custodians and channels; each row opens its hold, its
 * exports and its release. Below, each on its own panel, whether
 * encrypted channels may be created while a hold is active, and the key
 * that verifies exports. */
export function HoldsPage() {
  const { t } = useTranslation();
  const date = useDate();
  const holds = useHolds();
  const creating = useCreating();
  const opened = useOpened<string>();
  const create = useCreateHold();
  const items = holds.data?.pages.flatMap((p) => p.items) ?? [];
  const open = items.find((h) => h.id === opened.opened);
  return (
    <Stack gap={24}>
      <Stack gap={16}>
        <Collection
          error={<ErrorText error={holds.error} />}
          title={t('holds.title')}
          note={t('holds.intro')}
          newLabel={t('holds.new')}
          onNew={creating.start}
          pending={holds.isPending}
          empty={
            holds.data !== undefined &&
            items.length === 0 && { title: t('holds.empty'), body: t('holds.emptyBody') }
          }
        >
          {items.map((h) => (
            <RecordRow
              key={h.id}
              title={h.matter}
              onOpen={() => {
                opened.open(h.id);
              }}
            >
              <RecordDetail>
                {t('holds.names', { custodians: h.custodians.length, channels: h.channels.length })}{' '}
                · {date(h.createdAt)}
              </RecordDetail>
              <RecordStatus>
                <StatusPill tone={h.active ? 'ok' : 'neutral'}>
                  {h.active ? t('holds.active') : t('holds.releasedShort')}
                </StatusPill>
              </RecordStatus>
            </RecordRow>
          ))}
          <LoadMore list={holds} shown={items.length} />
        </Collection>
      </Stack>
      <EncryptedChannels />
      <ExportKey />
      {open && <HoldDialog hold={open} onClose={opened.close} />}
      {creating.opened && <HoldForm save={create} onClose={creating.close} />}
    </Stack>
  );
}

/** Whether the organization forbids new encrypted channels while a hold
 * is active, whose messages a hold can export only as ciphertext. A change
 * asks why first. */
function EncryptedChannels() {
  const { t } = useTranslation();
  const id = useId();
  const settings = useHoldSettings();
  const save = useSetHoldSettings();
  const [asking, setAsking] = useState<boolean | null>(null);
  const forbidden = settings.data?.encryptedChannelsForbidden === true;
  return (
    <Panel>
      <Switch
        id={`${id}-encrypted`}
        on={forbidden}
        onToggle={setAsking}
        title={t('holds.encrypted')}
        description={t(forbidden ? 'holds.encryptedOn' : 'holds.encryptedOff')}
        layout="row"
        disabled={!settings.data || save.isPending}
      />
      <ErrorText error={settings.error} />
      <HoldSteps />
      {asking !== null && (
        <ReasonDialog
          title={t('holds.encrypted')}
          submitLabel={t('holds.save')}
          pending={save.isPending}
          error={save.error}
          onSubmit={(reason) => {
            save.mutate(
              { encryptedChannelsForbidden: asking, reason },
              {
                onSuccess: () => {
                  setAsking(null);
                },
              },
            );
          }}
          onClose={() => {
            setAsking(null);
          }}
        />
      )}
    </Panel>
  );
}

/** The public key that verifies an export's signed manifest, for whoever
 * receives the export. */
function ExportKey() {
  const { t } = useTranslation();
  const key = useExportKey();
  return (
    <Panel title={t('holds.key')} heading={3}>
      <PanelLead>{t('holds.keyHint')}</PanelLead>
      <ErrorText error={key.error} />
      {key.data && (
        <FactList layout="stacked">
          <Fact label={t('holds.keyId')} mono>
            {key.data.keyId}
          </Fact>
          <Fact label={t('holds.keyAlgorithm')}>{key.data.algorithm}</Fact>
          <Fact label={t('holds.keyPem')}>
            <CodeBlock label={t('holds.keyPem')}>{key.data.pem}</CodeBlock>
          </Fact>
        </FactList>
      )}
    </Panel>
  );
}
