// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  EmptyStateIcon,
  Loading,
  Entry,
  EntryDetail,
  EntryEnd,
  EntryList,
  Page,
  Panel,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Bookmark, BookmarkX } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useDateTime } from '../../people/preferences';

import { usePageTitle } from '../../../app/pageTitle';
import { ListPageHeader } from '../../../ui/page/TopBar';
import { useMe } from '../../identity';
import { LoadMore } from '../../../ui/lists/LoadMore';
import { ErrorText } from '../../../ui/ErrorText';
import { Markdown } from '../markdown';
import { shownAuthor, shownText } from '../messages/author';
import { ServerText, messageLink, useTitle, useMyChannels } from '..';
import { useSaved, useSetSaved } from './organizingQueries';
import { ConversationTopics } from '../../../realtime/useTopic';
import { useNames } from '../../people/directory';
import '../chat.css';

function NothingSaved() {
  const { t } = useTranslation();
  return (
    <EmptyState title={t('chat.saved.empty')} body={t('chat.saved.emptyBody')}>
      <EmptyStateIcon>
        <Bookmark />
      </EmptyStateIcon>
    </EmptyState>
  );
}

/** The person's saved messages, last saved first, each with where it was
 * written; only they see this list. */
export function SavedPage() {
  const { t } = useTranslation();
  const dateTime = useDateTime();
  const me = useMe().data?.id ?? '';
  const name = useNames();
  const title = useTitle();
  const channels = new Map(useMyChannels().data?.map((c) => [c.id, c]));
  const saved = useSaved();
  const unsave = useSetSaved();
  usePageTitle(t('chat.saved.title'));
  return (
    <Page width="list">
      <ConversationTopics ids={saved.data?.map((s) => s.message.channelId) ?? []} />
      <ListPageHeader
        title={t('chat.saved.title')}
        lede={t('chat.saved.intro')}
        back={<Link to="/" />}
        backLabel={t('navigation.chats')}
      />
      <Panel>
        <ErrorText error={saved.error ?? unsave.error} />
        {saved.isPending && <Loading label={t('ui.loading')} />}
        {saved.data?.length === 0 && <NothingSaved />}
        {Boolean(saved.data?.length) && (
          <EntryList label={t('chat.saved.title')}>
            {saved.data?.map(({ message: m }) => {
              const channel = channels.get(m.channelId);
              return (
                <Entry key={m.id}>
                  <div className="pin">
                    <p className="msg-head">
                      <bdi className="msg-author">{name(shownAuthor(m))}</bdi>
                      <time className="msg-time" dateTime={m.createdAt}>
                        {dateTime(m.createdAt)}
                      </time>
                    </p>
                    <ServerText channelId={m.channelId}>
                      <Markdown id={`saved-${m.id}`} text={shownText(m)} />
                    </ServerText>
                  </div>
                  <EntryDetail>
                    <TextLink render={<Link {...messageLink(m)} />}>
                      {channel
                        ? t('chat.saved.in', { place: title(channel, me) })
                        : t('chat.saved.open')}
                    </TextLink>
                  </EntryDetail>
                  <EntryEnd>
                    <Button
                      variant="ghost"
                      size="sm"
                      iconOnly
                      aria-label={t('chat.saved.remove')}
                      title={t('chat.saved.remove')}
                      onClick={() => {
                        unsave.mutate({ message: m, saved: false });
                      }}
                    >
                      <BookmarkX aria-hidden />
                    </Button>
                  </EntryEnd>
                </Entry>
              );
            })}
          </EntryList>
        )}
        <LoadMore list={saved} shown={saved.data?.length ?? 0} />
      </Panel>
    </Page>
  );
}
