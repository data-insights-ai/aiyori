// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Search, SquarePen } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { NewDirectDialog } from '../../features/chat/channels';
import { ConversationNav } from '../../features/chat/sidebar';
import { useWorkspace } from '../../features/workspace';
import { usePageTitle } from '../pageTitle';

/**
 * The start screen on a phone, as the phone chat apps start: the
 * workspace's name with search and a new message, then the conversations
 * with their unread counts, full width; the notices (`children`)
 * between them. A conversation then fills the
 * screen; its back arrow, or a swipe, returns here.
 */
export function PhoneHome({ me, children }: { me: string; children: ReactNode }) {
  const { t } = useTranslation();
  const name = useWorkspace().data?.name ?? t('app.name');
  const [writing, setWriting] = useState(false);
  usePageTitle(t('navigation.chats'));
  return (
    <section className="phone-home" aria-labelledby="phone-home-title">
      <header className="phone-head">
        <h1 id="phone-home-title">{name}</h1>
        <Button
          variant="ghost"
          iconOnly
          aria-label={t('navigation.search')}
          title={t('navigation.search')}
          render={<Link to="/search" />}
        >
          <Search aria-hidden />
        </Button>
        <Button
          variant="ghost"
          iconOnly
          aria-label={t('navigation.newDirect')}
          title={t('navigation.newDirect')}
          aria-haspopup="dialog"
          onClick={() => {
            setWriting(true);
          }}
        >
          <SquarePen aria-hidden />
        </Button>
      </header>
      {children}
      {/* The same landmark as the sidebar at a desk: the conversations. */}
      <nav className="phone-list" aria-label={t('navigation.label')}>
        <ConversationNav me={me} />
      </nav>
      {writing && (
        <NewDirectDialog
          me={me}
          onClose={() => {
            setWriting(false);
          }}
        />
      )}
    </section>
  );
}
