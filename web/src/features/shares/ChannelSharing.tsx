// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Notice,
  NoticeTitle,
  Panel,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { useTimeZone } from '../people';
import { zoned } from '../../ui/when';

import type { Channel } from '../chat';
import { ErrorText, failedChange } from '../../ui/ErrorText';
import { InviteDialog, JoinDialog } from './ShareDialogs';
import { type ChannelShare, sharable, useChannelShare, useDeleteShare } from './shareQueries';

/**
 * The channel's sharing with another Aiyori workspace, in its settings:
 * with whom it is shared, an invitation that waits, and for admins the
 * invitation and the joining of another's, each in a side dialog; owners
 * and admins stop sharing.
 */
export function ChannelSharing({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const share = useChannelShare(channel);
  const [open, setOpen] = useState<'invite' | 'join'>();
  if (!sharable(channel) || share.data === undefined) return null;
  const manage = admin || channel.role === 'owner';
  const close = () => {
    setOpen(undefined);
  };
  return (
    <Panel title={t('shares.title')} heading={3}>
      <Stack gap={12}>
        {share.data === null ? (
          <>
            <p className="hint">{t('shares.none')}</p>
            {admin && !channel.archived && (
              <Toolbar>
                <Button
                  variant="secondary"
                  onClick={() => {
                    setOpen('invite');
                  }}
                >
                  {t('shares.invite')}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => {
                    setOpen('join');
                  }}
                >
                  {t('shares.join')}
                </Button>
              </Toolbar>
            )}
          </>
        ) : (
          <ShareState share={share.data} channel={channel} manage={manage} />
        )}
        <ErrorText error={share.error} />
        {open === 'invite' && <InviteDialog channelId={channel.id} onClose={close} />}
        {open === 'join' && <JoinDialog channelId={channel.id} onClose={close} />}
      </Stack>
    </Panel>
  );
}

function ShareState({
  share,
  channel,
  manage,
}: {
  share: ChannelShare;
  channel: Channel;
  manage: boolean;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const peer = share.peerName ?? '';
  return (
    <>
      {share.state === 'invited' ? (
        <p>
          {t('shares.waiting', {
            date: new Date(share.expiresAt ?? share.createdAt).toLocaleDateString(
              regional(i18n.language),
              zoned(zone),
            ),
          })}
        </p>
      ) : (
        <p>{t('shares.active', { name: peer, url: share.peerUrl ?? '' })}</p>
      )}
      {(share.failedDeliveries > 0 || share.waitingDeliveries > 0) && (
        // One notice, one rule: what the other organization did not take,
        // and what waits for it to update.
        <Notice variant="line" tone={share.failedDeliveries > 0 ? 'warn' : 'neutral'}>
          {share.failedDeliveries > 0 && (
            <NoticeTitle>
              {t('shares.failed', { count: share.failedDeliveries, name: peer })}
            </NoticeTitle>
          )}
          {share.waitingDeliveries > 0 && (
            <NoticeTitle>
              {t('shares.waitingForUpdate', { count: share.waitingDeliveries, name: peer })}
            </NoticeTitle>
          )}
        </Notice>
      )}
      {manage && <StopSharing share={share} channel={channel} />}
    </>
  );
}

function StopSharing({ share, channel }: { share: ChannelShare; channel: Channel }) {
  const { t } = useTranslation();
  const stop = useDeleteShare(channel.id);
  const [confirming, setConfirming] = useState(false);
  const label = t(share.state === 'invited' ? 'shares.withdraw' : 'shares.stop');
  return (
    <div>
      <Button
        variant="secondary"
        onClick={() => {
          setConfirming(true);
        }}
      >
        {label}
      </Button>
      {confirming && (
        <ConfirmDialog
          open
          tone="danger"
          title={label}
          body={t('shares.stopBody', { name: share.peerName ?? '' })}
          confirmLabel={label}
          cancelLabel={t('shares.cancel')}
          busy={stop.isPending}
          {...failedChange(stop.error, t)}
          onConfirm={() => {
            stop.mutate(undefined, {
              onSuccess: () => {
                setConfirming(false);
              },
            });
          }}
          onClose={() => {
            setConfirming(false);
          }}
        />
      )}
    </div>
  );
}

/** Beside a channel's name: the workspace it is shared with, so everyone
 * sees that what they write goes there too. */
export function SharedMark({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const share = useChannelShare(channel).data;
  if (!sharable(channel) || share?.state !== 'active') return null;
  return <StatusPill tone="neutral">{t('shares.mark', { name: share.peerName ?? '' })}</StatusPill>;
}
