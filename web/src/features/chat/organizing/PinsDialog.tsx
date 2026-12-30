// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Dialog,
  EmptyState,
  Entry,
  EntryDetail,
  EntryEnd,
  EntryList,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { PinOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useDateTime } from '../../people/preferences';

import { ErrorText } from '../../../ui/ErrorText';
import { Markdown } from '../markdown';
import { shownAuthor, shownText } from '../messages/author';
import { ServerText, isolated, messageLink, type Channel } from '..';
import { usePins, useSetPinned } from './organizingQueries';
import { useNames } from '../../people/directory';
import '../chat.css';

/** A channel's pinned messages beside it, last pinned first; each opens
 * where it is (its thread for a reply), and members may take a pin away
 * here. */
export function PinsDialog({
  channel,
  title,
  onClose,
}: {
  channel: Channel;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const dateTime = useDateTime();
  const name = useNames();
  const pins = usePins(channel.id);
  const unpin = useSetPinned(channel.id);
  const member = channel.role !== undefined && !channel.archived;
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('chat.pins.title', { name: title })}
      closeLabel={t('chat.thread.close')}
      placement="side"
      size="md"
    >
      <ErrorText error={pins.error ?? unpin.error} />
      {pins.data?.length === 0 && (
        <EmptyState title={t('chat.pins.empty')} body={t('chat.pins.emptyBody')} />
      )}
      <EntryList label={t('chat.pins.list')}>
        {pins.data?.map((p) => (
          <Entry key={p.message.id}>
            <div className="pin">
              <p className="msg-head">
                <bdi className="msg-author">{name(shownAuthor(p.message))}</bdi>
                <time className="msg-time" dateTime={p.message.createdAt}>
                  {dateTime(p.message.createdAt)}
                </time>
              </p>
              <ServerText channelId={p.message.channelId}>
                <Markdown id={`pin-${p.message.id}`} text={shownText(p.message)} />
              </ServerText>
            </div>
            <EntryDetail>
              {t('chat.pins.by', { name: isolated(name(p.pinnedBy)) })} ·{' '}
              <TextLink render={<Link {...messageLink(p.message)} onClick={onClose} />}>
                {t('chat.pins.open')}
              </TextLink>
            </EntryDetail>
            {member && (
              <EntryEnd>
                <Button
                  variant="ghost"
                  size="sm"
                  iconOnly
                  aria-label={t('chat.message.unpin')}
                  title={t('chat.message.unpin')}
                  loading={unpin.isPending && unpin.variables.messageId === p.message.id}
                  onClick={() => {
                    unpin.mutate({ messageId: p.message.id, pinned: false });
                  }}
                >
                  <PinOff aria-hidden />
                </Button>
              </EntryEnd>
            )}
          </Entry>
        ))}
      </EntryList>
    </Dialog>
  );
}
