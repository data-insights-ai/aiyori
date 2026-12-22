// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Badge,
  Button,
  EmptyState,
  Fact,
  FactList,
  RecordDetail,
  Stack,
  Tag,
  TagList,
} from '@data-insights-ai/ui';
import type { UseMutationResult } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { RecordRow, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { useDate } from '../../people';
import { useEndOwnerAccess } from './keyQueries';

type ApiKey = components['schemas']['ApiKey'];
type Revoke = UseMutationResult<void, Error, string>;

/** Live keys, each a row that opens the key: what it may do, where, when
 * it ends, and Revoke. A connected MCP tool's grant (docs/explanation/mcp-oauth.md) names the
 * tool and the host it returns to. The error of loading them above.
 * account is the service account the keys are of, whose owner may end a
 * tool's standing reading for them. */
export function KeyList({
  keys,
  revoke,
  account,
}: {
  keys: { data: ApiKey[] | undefined; error: Error | null };
  revoke: Revoke;
  account?: string;
}) {
  const { t } = useTranslation();
  const date = useDate();
  const opened = useOpened<string>();
  const open = keys.data?.find((k) => k.id === opened.opened);
  if (keys.data?.length === 0)
    return <EmptyState title={t('identity.keys.none')} body={t('identity.keys.noneBody')} />;
  return (
    <>
      <ErrorText error={keys.error} />
      {keys.data?.map((key) => (
        <RecordRow
          key={key.id}
          title={key.name}
          onOpen={() => {
            opened.open(key.id);
          }}
        >
          <RecordDetail>
            {[
              key.client
                ? t('identity.keys.connected', { host: key.client.provenHost })
                : `${key.prefix}…`,
              t('identity.keys.until', { when: date(key.expiresAt) }),
            ].join(' · ')}
          </RecordDetail>
        </RecordRow>
      ))}
      {open && (
        <KeyDialog
          apiKey={open}
          revoke={revoke}
          {...(account ? { account } : {})}
          onClose={opened.close}
        />
      )}
    </>
  );
}

/** One key, opened from its row. */
function KeyDialog({
  apiKey: key,
  revoke,
  account,
  onClose,
}: {
  apiKey: ApiKey;
  revoke: Revoke;
  account?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const date = useDate();
  const me = useMe();
  const channel = useChannelLabel(me.data?.id ?? '');
  return (
    <SideDialog eyebrow={t('identity.keys.eyebrow')} title={key.name} onClose={onClose}>
      <Stack gap={24}>
        <FactList layout="stacked">
          {key.client && <ClientFacts apiKey={key} account={account} />}
          <Fact label={t('identity.keys.prefix')} mono>{`${key.prefix}…`}</Fact>
          <Fact label={t('identity.keys.scopes')}>
            <TagList>
              {key.scopes.map((scope) => (
                <Tag key={scope} mono>
                  {scope}
                </Tag>
              ))}
            </TagList>
          </Fact>
          <Fact label={t('identity.keys.channels')}>
            {key.channels ? key.channels.map(channel).join(', ') : t('identity.keys.everyChannel')}
          </Fact>
          <Fact label={t('identity.keys.expires')}>{date(key.expiresAt)}</Fact>
          <Fact label={t('identity.keys.lastUsedLabel')}>
            {key.lastUsedAt ? date(key.lastUsedAt) : t('identity.keys.neverUsed')}
          </Fact>
        </FactList>
        <DangerPanel
          actions={[
            {
              title: t('identity.keys.revoke', { name: key.name }),
              body: t('identity.keys.revokeBody'),
              pending: revoke.isPending,
              onClick: () => {
                revoke.mutate(key.id, { onSuccess: onClose });
              },
            },
          ]}
        >
          <ErrorText error={revoke.error} />
        </DangerPanel>
      </Stack>
    </SideDialog>
  );
}

/** The MCP tool a grant connects: its name, the host it returns to, and
 * until when it reads for its owner beyond single requests, which the
 * owner ends here. */
function ClientFacts({ apiKey: key, account }: { apiKey: ApiKey; account: string | undefined }) {
  const { t } = useTranslation();
  const date = useDate();
  const end = useEndOwnerAccess();
  const client = key.client;
  if (!client) return null;
  return (
    <>
      <Fact label={t('identity.keys.client')}>
        {client.name} · {client.provenHost}{' '}
        {!client.confirmed && <Badge tone="warn">{t('identity.connect.unconfirmed')}</Badge>}
      </Fact>
      {client.ownerAccessUntil && (
        <Fact label={t('identity.keys.readsForOwner')}>
          {t('identity.keys.until', { when: date(client.ownerAccessUntil) })}{' '}
          {account && (
            <Button
              variant="secondary"
              size="sm"
              loading={end.isPending}
              onClick={() => {
                end.mutate({ userId: account, keyId: key.id });
              }}
            >
              {t('identity.keys.endReading')}
            </Button>
          )}
          <ErrorText error={end.error} />
        </Fact>
      )}
    </>
  );
}
