// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Select,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../ui/lists/collection';
import { RemovePanel, FormDialog, SideDialog } from '../../ui/page/dialogs';
import { ErrorText } from '../../ui/ErrorText';
import { ConnectorError } from './ConnectorError';
import {
  type Connector,
  type ConnectorScope,
  type ConnectorServer,
  useConnectorServers,
  useConnectors,
  useCreateConnector,
  useDeleteConnector,
  useImportConnectorSkills,
} from './connectorQueries';

/** The connectors of one scope and owner: the catalog's servers whose
 * tools the assistants there may call. "Add connector" binds another and
 * each row opens its connector, with the import of its skills. */
export function ConnectorPanel({
  label,
  note,
  scope,
  ownerId,
  picker,
}: {
  label: string;
  note: string;
  scope: ConnectorScope;
  ownerId?: string;
  /** The channel or assistant picker, in the toolbar. */
  picker?: ReactNode;
}) {
  const { t } = useTranslation();
  const list = useConnectors(scope, ownerId);
  const servers = useConnectorServers().data ?? [];
  const byId = new Map(servers.map((s) => [s.id, s]));
  // A built-in connector (Google) is never bound: a run has its tools by
  // what the asker connected.
  const unbound = servers.filter(
    (s) => s.kind !== 'builtin' && !list.data?.some((c) => c.serverId === s.id),
  );
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = list.data?.find((c) => c.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={list.error} />}
        title={label}
        note={note}
        newLabel={t('connectors.new')}
        onNew={unbound.length > 0 ? creating.start : undefined}
        filters={<>{picker}</>}
        pending={list.isPending}
        empty={
          list.data?.length === 0 && { title: t('connectors.none'), body: t('connectors.noneBody') }
        }
      >
        {list.data?.map((c) => (
          <RecordRow
            key={c.id}
            title={byId.get(c.serverId)?.title ?? ''}
            onOpen={() => {
              opened.open(c.id);
            }}
          >
            <RecordDetail>{byId.get(c.serverId)?.url ?? ''}</RecordDetail>
            <RecordStatus>
              <ImportState connector={c} />
            </RecordStatus>
          </RecordRow>
        ))}
      </Collection>
      {open && (
        <ConnectorDialog connector={open} server={byId.get(open.serverId)} onClose={opened.close} />
      )}
      {creating.opened && (
        <Bind scope={scope} ownerId={ownerId} servers={unbound} onClose={creating.close} />
      )}
    </Stack>
  );
}

function ImportState({ connector }: { connector: Connector }) {
  const { t } = useTranslation();
  switch (connector.importState) {
    case 'queued':
      return <StatusPill tone="neutral">{t('connectors.importQueued')}</StatusPill>;
    case 'done':
      return (
        <StatusPill tone={connector.importProblem ? 'warn' : 'ok'}>
          {t('connectors.imported', { count: connector.importCount })}
        </StatusPill>
      );
    case 'failed':
      return <StatusPill tone="danger">{t('connectors.importFailed')}</StatusPill>;
    default:
      return null;
  }
}

/** One connector, opened from its row: its server, the import of its
 * skills and removing it. */
function ConnectorDialog({
  connector,
  server,
  onClose,
}: {
  connector: Connector;
  server: ConnectorServer | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteConnector(connector.id);
  const importing = useImportConnectorSkills(connector.id);
  const name = server?.title ?? '';
  return (
    <SideDialog eyebrow={t('connectors.eyebrow')} title={name} onClose={onClose}>
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('connectors.address')} mono>
            {server?.url ?? ''}
          </Fact>
          <Fact label={t('connectors.skills')}>
            <ImportState connector={connector} />
          </Fact>
        </FactList>
        {connector.importProblem && (
          <p className="hint">{t(`connectors.problem.${connector.importProblem}`)}</p>
        )}
        <Toolbar>
          <Button
            variant="secondary"
            loading={importing.isPending}
            disabled={connector.importState === 'queued'}
            onClick={() => {
              importing.mutate();
            }}
          >
            {t('connectors.import', { name })}
          </Button>
        </Toolbar>
        <ConnectorError error={importing.error} />
        <RemovePanel
          title={t('connectors.remove', { name })}
          body={t('connectors.removeBody')}
          remove={remove}
          onRemoved={onClose}
        >
          <ConnectorError error={remove.error} />
        </RemovePanel>
      </Stack>
    </SideDialog>
  );
}

/** Binds one of the catalog's servers not bound here yet. */
function Bind({
  scope,
  ownerId,
  servers,
  onClose,
}: {
  scope: ConnectorScope;
  ownerId: string | undefined;
  servers: ConnectorServer[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateConnector();
  const [picked, setPicked] = useState('');
  const chosen = servers.some((s) => s.id === picked) ? picked : (servers[0]?.id ?? '');
  return (
    <FormDialog
      eyebrow={t('connectors.eyebrow')}
      title={t('connectors.new')}
      submitLabel={t('connectors.add')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(
          { serverId: chosen, scope, ...(ownerId && scope !== 'person' ? { ownerId } : {}) },
          { onSuccess: onClose },
        );
      }}
    >
      <Select
        id={`${id}-server`}
        label={t('connectors.server')}
        value={chosen}
        onChange={(event) => {
          setPicked(event.target.value);
        }}
      >
        {servers.map((s) => (
          <option key={s.id} value={s.id}>
            {s.title}
          </option>
        ))}
      </Select>
      <ErrorText error={create.error} conflict={t('connectors.conflict')} />
    </FormDialog>
  );
}
