// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Notice,
  NoticeBody,
  NoticeTitle,
  Stack,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import {
  useAcceptIdentity,
  useChannelState,
  useEncryptionStatus,
  useResetChannel,
  useStateAfterStall,
} from '..';
import './encryption.css';

/** The composer of an end-to-end encrypted channel, once this device may
 * write there; until then why not and what to do, never a failing send.
 * Above it, a member whose identity key changed, with the new key's
 * fingerprint to compare with them before accepting it. */
export function SealedGate({ channelId, children }: { channelId: string; children: ReactNode }) {
  const { t } = useTranslation();
  const status = useEncryptionStatus();
  const state = useChannelState(channelId);
  useStateAfterStall(channelId);
  if (status.isPending || state.isPending) return null;
  const s = status.data;
  if (s === undefined)
    return (
      <Blocked title={t('encryption.gate.cannotWrite')}>
        <Unavailable
          onRetry={() => {
            void status.refetch();
          }}
        />
      </Blocked>
    );
  if (!s.keys || !s.device)
    return (
      <Blocked title={t('encryption.gate.cannotWrite')}>
        <TextLink render={<Link to="/settings/encryption" />}>
          {t(s.keys ? 'encryption.gate.restore' : 'encryption.gate.setUp')}
        </TextLink>
      </Blocked>
    );
  const people = state.data?.people;
  const changed = s.changed.filter((c) => people?.includes(c.userId) ?? true);
  return (
    <>
      {changed.map((c) => (
        <IdentityWarning key={c.userId} userId={c.userId} fingerprint={c.fingerprint} />
      ))}
      {state.data?.ready ? (
        children
      ) : (
        <Blocked title={t('encryption.gate.cannotWrite')}>
          <WhyNot channelId={channelId} state={state} />
        </Blocked>
      )}
    </>
  );
}

/** Why this device may not write, and what to do: try again after a
 * failed read; start a new group while a reported commit stands; else
 * wait for the group's changes or a member's add. */
function WhyNot({
  channelId,
  state,
}: {
  channelId: string;
  state: ReturnType<typeof useChannelState>;
}) {
  const { t } = useTranslation();
  if (state.isError)
    return (
      <Unavailable
        onRetry={() => {
          void state.refetch();
        }}
      />
    );
  if (!state.data?.stuck) return t('encryption.gate.notAdded');
  if (state.data.resettable) return <ResetOffer channelId={channelId} />;
  return t('encryption.gate.behind');
}

/** The device cannot follow the channel's group: any member may start the
 * channel's next one, which the members' devices join. */
function ResetOffer({ channelId }: { channelId: string }) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const reset = useResetChannel(channelId);
  return (
    <Stack gap={8}>
      <span>{t('encryption.gate.stopped')}</span>
      <ErrorText error={reset.error} />
      <span>
        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            setAsking(true);
          }}
        >
          {t('encryption.gate.reset')}
        </Button>
      </span>
      <ConfirmDialog
        open={asking}
        title={t('encryption.gate.resetConfirmTitle')}
        body={t('encryption.gate.resetConfirmBody')}
        confirmLabel={t('encryption.gate.reset')}
        cancelLabel={t('ui.cancel')}
        busy={reset.isPending}
        onConfirm={() => {
          reset.mutate(undefined, {
            onSettled: () => {
              setAsking(false);
            },
          });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </Stack>
  );
}

/** The channel's state could not be read (offline, a failing server):
 * nothing to reset, only to try again. */
function Unavailable({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation();
  return (
    <Stack gap={8}>
      <span>{t('encryption.gate.unavailable')}</span>
      <span>
        <Button variant="secondary" size="sm" onClick={onRetry}>
          {t('encryption.gate.retry')}
        </Button>
      </span>
    </Stack>
  );
}

function Blocked({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="chat-join">
      <Notice variant="line" tone="warn">
        <NoticeTitle>{title}</NoticeTitle>
        <NoticeBody>{children}</NoticeBody>
      </Notice>
    </div>
  );
}

/** A person's identity key changed: their devices are not trusted until
 * the reader compares the new fingerprint with them and accepts it. */
export function IdentityWarning({ userId, fingerprint }: { userId: string; fingerprint: string }) {
  const { t } = useTranslation();
  const names = useNames();
  const accept = useAcceptIdentity();
  return (
    <Notice variant="line" tone="warn">
      <NoticeTitle>{t('encryption.identity.changed', { name: names(userId) })}</NoticeTitle>
      <NoticeBody>
        <Stack gap={8}>
          <span>{t('encryption.identity.compare')}</span>
          <code className="sealed-fingerprint">{fingerprint}</code>
          <ErrorText error={accept.error} />
          <span>
            <Button
              variant="secondary"
              size="sm"
              loading={accept.isPending}
              onClick={() => {
                accept.mutate({ userId, fingerprint });
              }}
            >
              {t('encryption.identity.accept')}
            </Button>
          </span>
        </Stack>
      </NoticeBody>
    </Notice>
  );
}
