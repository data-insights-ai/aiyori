// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  Loading,
  Panel,
  RecordActions,
  RecordCard,
  Stack,
  StatusPill,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Channel } from '../../chat';
import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import type { Change, ChannelState } from '../crypto';
import { useChannelState, useEncryptionStatus, useInvite } from '..';
import { GroupPeople } from './GroupPeople';
import { IdentityWarning } from './SealedGate';
import './encryption.css';

/** An encrypted channel's Encryption tab: who is in its group and whether
 * the reader compared their keys, the members a member still has to add,
 * and who changed the group (ADR 0006). */
export function EncryptionTab({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const status = useEncryptionStatus();
  const state = useChannelState(channel.id);
  if (status.isPending || state.isPending) return <Loading label={t('encryption.loading')} />;
  const s = state.data;
  if (status.data === undefined || s === undefined)
    return <ErrorText error={status.error ?? state.error} />;
  if (!status.data.device || !s)
    return (
      <p className="hint">
        <TextLink render={<Link to="/settings/encryption" />}>
          {t('encryption.tab.noDevice')}
        </TextLink>
      </p>
    );
  const known = new Map(status.data.people.map((p) => [p.userId, p]));
  return (
    <Stack gap={24}>
      <p className="hint">{t('encryption.tab.intro')}</p>
      {status.data.changed.map((c) => (
        <IdentityWarning key={c.userId} userId={c.userId} fingerprint={c.fingerprint} />
      ))}
      <GroupPeople
        people={s.people}
        known={known}
        changed={new Set(status.data.changed.map((c) => c.userId))}
      />
      {s.waiting.length > 0 && (
        <Waiting channelId={channel.id} waiting={s.waiting} ready={s.ready} />
      )}
      <Log log={s.log} skipped={s.skipped} {...(s.started ? { started: s.started } : {})} />
    </Stack>
  );
}

function Waiting({
  channelId,
  waiting,
  ready,
}: {
  channelId: string;
  waiting: string[];
  ready: boolean;
}) {
  const { t } = useTranslation();
  const names = useNames();
  const invite = useInvite(channelId);
  return (
    <Panel title={t('encryption.tab.waiting')} heading={3}>
      <Stack gap={8}>
        <p className="hint">{t('encryption.tab.waitingHint')}</p>
        <ErrorText error={invite.error} />
        {waiting.map((userId) => (
          <RecordCard key={userId} layout="row" title={names(userId)}>
            {ready && (
              <RecordActions>
                <Button
                  variant="secondary"
                  size="sm"
                  loading={invite.isPending && invite.variables === userId}
                  aria-label={t('encryption.tab.addPerson', { name: names(userId) })}
                  onClick={() => {
                    invite.mutate(userId);
                  }}
                >
                  {t('encryption.tab.add')}
                </Button>
              </RecordActions>
            )}
          </RecordCard>
        ))}
      </Stack>
    </Panel>
  );
}

/** The group's history, newest first: who started the current group by
 * a reset and whose changes no member could apply, as the server lists
 * them, then the changes this device applied. */
function Log({ log, skipped, started }: Pick<ChannelState, 'log' | 'skipped' | 'started'>) {
  const { t } = useTranslation();
  const names = useNames();
  const line = (c: Change) =>
    c.by === undefined
      ? t('encryption.log.joined', { name: names(c.userId) })
      : t(`encryption.log.${c.kind}`, { by: names(c.by), name: names(c.userId) });
  return (
    <Panel title={t('encryption.tab.log')} heading={3}>
      {log.length + skipped.length === 0 && !started ? (
        <EmptyState title={t('encryption.tab.noLog')} />
      ) : (
        <ol className="sealed-log">
          {skipped.map((k) => (
            <li key={`skipped-${String(k.epoch)}-${k.at}`}>
              {t('encryption.log.skipped', { name: names(k.userId) })}{' '}
              <StatusPill tone="warn">{t('encryption.log.flagged')}</StatusPill>
            </li>
          ))}
          {started && <li>{t('encryption.log.reset', { name: names(started.by) })}</li>}
          {[...log].reverse().map((c, i) => (
            <li key={`${String(c.epoch)}-${c.deviceId}-${String(i)}`}>
              {line(c)}
              {!c.allowed && (
                <>
                  {' '}
                  <StatusPill tone="warn">{t('encryption.log.flagged')}</StatusPill>
                </>
              )}
            </li>
          ))}
        </ol>
      )}
    </Panel>
  );
}
