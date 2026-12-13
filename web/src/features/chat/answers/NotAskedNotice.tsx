// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useAddMembers } from '../channels';
import { forgetNotAsked, type NotAsked, useAskAssistant, useNotAsked } from './notAsked';
import { type Message, useChannel } from '..';
import { useNameLookup } from '../../people/directory';

/** How many assistants one message asks at most (chat.MaxAssistantMentions). */
const maxAsked = 3;

/** At the caller's own message, the assistants it named but did not ask
 * and why, only for them, as Slack does: "Bob's Notes is not in #live and
 * did not answer." Where the caller may add one (`addable`), "Add to
 * #live", then "Ask again". */
export function NotAskedNotice({ message }: { message: Message }) {
  const { t } = useTranslation();
  const notAsked = useNotAsked(message.id);
  const channel = useChannel(message.channelId).data;
  if (notAsked.length === 0 || !channel) return null;
  const place =
    channel.name === undefined ? t('chat.notAsked.thisConversation') : `#${channel.name}`;
  return (
    <Notice variant="line">
      <NoticeText>
        <NoticeTitle>{t('chat.notAsked.title')}</NoticeTitle>
        {notAsked.map((n) => (
          <NotAskedLine key={n.assistantId} message={message} notAsked={n} place={place} />
        ))}
      </NoticeText>
      <NoticeAction>
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('chat.composer.dismiss')}
          title={t('chat.composer.dismiss')}
          onClick={() => {
            forgetNotAsked(message.id);
          }}
        >
          <X aria-hidden />
        </Button>
      </NoticeAction>
    </Notice>
  );
}

/** One assistant's line: why it did not answer, and what the caller can do. */
function NotAskedLine({
  message,
  notAsked,
  place,
}: {
  message: Message;
  notAsked: NotAsked;
  place: string;
}) {
  const { t } = useTranslation();
  const name = useAssistantName()(notAsked.assistantId);
  const add = useAddMembers(message.channelId);
  const ask = useAskAssistant(message);
  const [added, setAdded] = useState(false);
  const text = added
    ? t('chat.notAsked.added', { name, place })
    : t(`chat.notAsked.${notAsked.reason}`, { name, place, count: maxAsked });
  return (
    <>
      <NoticeBody>
        {text}{' '}
        {notAsked.addable && !added && (
          <Button
            size="sm"
            variant="secondary"
            loading={add.isPending}
            onClick={() => {
              add.mutate(
                { userIds: [notAsked.assistantId], groupIds: [] },
                {
                  onSuccess: () => {
                    setAdded(true);
                  },
                },
              );
            }}
          >
            {t('chat.notAsked.add', { place })}
          </Button>
        )}
        {added && (
          <Button
            size="sm"
            variant="secondary"
            loading={ask.isPending}
            onClick={() => {
              ask.mutate(notAsked.assistantId);
            }}
          >
            {t('chat.notAsked.ask', { name })}
          </Button>
        )}
      </NoticeBody>
      <ErrorText error={add.error ?? ask.error} conflict={t('chat.notAsked.conflict', { name })} />
    </>
  );
}

/** Tells a screen reader, from the composer, that assistants the message
 * named did not answer: the notice at the message is in the feed, which
 * is no live region. */
export function NotAskedStatus({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const name = useAssistantName();
  return (
    <p role="status" className="sr-only">
      {ids.length > 0 && t('chat.notAsked.status', { names: ids.map(name).join(', ') })}
    </p>
  );
}

/** An assistant's name from the directory; a disabled one is not listed
 * there, so it is "An assistant". */
function useAssistantName() {
  const { t } = useTranslation();
  const lookup = useNameLookup();
  return (id: string) => lookup(id) ?? t('chat.notAsked.someAssistant');
}
