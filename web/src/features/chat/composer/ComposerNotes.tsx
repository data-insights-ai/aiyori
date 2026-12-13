// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeIcon, NoticeTitle } from '@data-insights-ai/ui';
import { MessageSquareShare, WifiOff } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import './composer.css';

/** Whether a reply goes to the channel too: a toggle in the pill, beside
 * the emoji, and while it is on a quiet line above the pill that says so. */
export interface AlsoInChannel {
  channelTitle: string;
  on: boolean;
  onChange: (on: boolean) => void;
}

/** The toggle in the pill. */
export function AlsoInChannelToggle({ also }: { also: AlsoInChannel }) {
  const { t } = useTranslation();
  const label = t('chat.thread.alsoInChannel', { channel: also.channelTitle });
  return (
    <Button
      type="button"
      variant="ghost"
      iconOnly
      className="composer-also-toggle"
      aria-label={label}
      aria-pressed={also.on}
      title={label}
      onClick={() => {
        also.onChange(!also.on);
      }}
    >
      <MessageSquareShare aria-hidden />
    </Button>
  );
}

/** Above the pill while the reply goes to the channel too. */
export function AlsoInChannelNote({ also }: { also: AlsoInChannel }) {
  const { t } = useTranslation();
  if (!also.on) return null;
  return (
    <p className="composer-also">
      <MessageSquareShare aria-hidden />
      {t('chat.thread.alsoInChannelOn', { channel: also.channelTitle })}
    </p>
  );
}

/** Above the pill, where a phone shows it too: that a message sent offline
 * waits for the connection; a status line, read out when it appears. */
export function WaitingNote({ waiting }: { waiting: boolean }) {
  const { t } = useTranslation();
  return (
    <div role="status" className="composer-waiting">
      {waiting && (
        <Notice variant="line" tone="warn">
          <NoticeIcon>
            <WifiOff />
          </NoticeIcon>
          <NoticeTitle>{t('chat.composer.waiting')}</NoticeTitle>
        </Notice>
      )}
    </div>
  );
}

/** Under the composer: the actions' hints and what went wrong. */
export function ComposerNotes({
  hints,
  sendError,
  notes,
}: {
  /** The actions' hints (where files may be dropped) and notes after the send error. */
  hints: ReactNode;
  sendError: Error | null;
  notes: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <>
      {hints}
      {/* A member's message is refused only for @channel or @here. */}
      <ErrorText error={sendError} forbidden={t('chat.mention.refused')} />
      {notes}
    </>
  );
}
