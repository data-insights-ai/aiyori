// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type InternalHost, useInternalHosts, useSetHost } from './hostQueries';

/** An entry as it is typed and named in the path: `host:port`, with an
 * IPv6 address in brackets. */
function entryOf(h: InternalHost): string {
  return `${h.host.includes(':') ? `[${h.host}]` : h.host}:${String(h.port)}`;
}

/** The host and port entries sign-on and the integrations an admin set up
 * may reach on private networks: "Allow host" allows another, a row opens
 * its entry. */
export function AllowedHosts() {
  const { t } = useTranslation();
  const hosts = useInternalHosts();
  const creating = useCreating();
  const opened = useOpened<string>();
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={hosts.error} />}
        title={t('workspace.hosts.title')}
        note={t('workspace.hosts.intro')}
        newLabel={t('workspace.hosts.add')}
        onNew={creating.start}
        pending={hosts.isPending}
        empty={
          hosts.data?.length === 0 && {
            title: t('workspace.hosts.none'),
            body: t('workspace.hosts.noneBody'),
          }
        }
      >
        {hosts.data?.map(entryOf).map((entry) => (
          <RecordRow
            key={entry}
            title={entry}
            onOpen={() => {
              opened.open(entry);
            }}
          />
        ))}
      </Collection>
      {opened.opened !== null && <HostDialog entry={opened.opened} onClose={opened.close} />}
      {creating.opened && <AddHost onClose={creating.close} />}
    </Stack>
  );
}

/** One entry, opened from its row, and removing it. */
function HostDialog({ entry, onClose }: { entry: string; onClose: () => void }) {
  const { t } = useTranslation();
  const set = useSetHost();
  return (
    <SideDialog eyebrow={t('workspace.hosts.eyebrow')} title={entry} onClose={onClose}>
      <DangerPanel
        actions={[
          {
            title: t('workspace.hosts.remove', { host: entry }),
            body: t('workspace.hosts.removeBody'),
            pending: set.isPending,
            onClick: () => {
              set.mutate({ host: entry, allow: false }, { onSuccess: onClose });
            },
          },
        ]}
      >
        <ErrorText error={set.error} invalid={t('workspace.hosts.invalid')} />
      </DangerPanel>
    </SideDialog>
  );
}

function AddHost({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const set = useSetHost();
  const [host, setHost] = useState('');
  return (
    <FormDialog
      eyebrow={t('workspace.hosts.eyebrow')}
      title={t('workspace.hosts.add')}
      submitLabel={t('workspace.hosts.add')}
      pending={set.isPending}
      onClose={onClose}
      onSubmit={() => {
        set.mutate({ host: host.trim(), allow: true }, { onSuccess: onClose });
      }}
    >
      <TextField
        id={`${id}-host`}
        label={t('workspace.hosts.host')}
        hint={t('workspace.hosts.hostHint')}
        value={host}
        onChange={(event) => {
          setHost(event.target.value);
        }}
        required
        maxLength={253}
        mono
      />
      <ErrorText error={set.error} invalid={t('workspace.hosts.invalid')} />
    </FormDialog>
  );
}
