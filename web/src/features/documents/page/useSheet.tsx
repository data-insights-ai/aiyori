// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { getRouteApi } from '@tanstack/react-router';
import type { ReactNode } from 'react';

import { usePageTitle } from '../../../app/pageTitle';
import { type Channel, useTitle } from '../../chat';
import { ThreadPanel } from '../../chat/threads';
import { useMe } from '../../identity';
import type { OpenDocument } from '../encrypted';
import type { Document } from '../queries';
import { VersionsPane } from '../versions';
import type { DocumentSearch } from './documentSearch';
import { DocumentHead, Pane } from './Frame';

const route = getRouteApi('/signed-in/channels/$channelId/documents/$documentId');

/** What stands around a document's text, plain or sealed: its head, and
 * the comments or versions beside it, which the address names. */
export function useSheet(document: Document, channel: Channel, open?: OpenDocument) {
  usePageTitle(document.title);
  const { beside, comment, block } = route.useSearch();
  const navigate = route.useNavigate();
  const show = (search: DocumentSearch) => {
    void navigate({ search, replace: true });
  };
  const close = () => {
    show({});
  };
  const writes = channel.mayPost === true && !channel.archived;
  const me = useMe().data?.id ?? '';
  const place = useTitle()(channel, me);
  return {
    writes,
    comment,
    block,
    onComment: (messageId: string) => {
      show({ beside: 'comments', comment: messageId });
    },
    head: (people: ReactNode, standing: ReactNode) => (
      <DocumentHead
        document={document}
        channel={channel}
        place={place}
        people={people}
        standing={standing}
        beside={beside}
        onBeside={(next) => {
          show(next === beside ? {} : { beside: next });
        }}
        open={open}
      />
    ),
    frame: (text: ReactNode) => (
      <Pane
        label={document.title}
        beside={
          beside === 'comments' ? (
            <ThreadPanel
              channel={channel}
              channelTitle={place}
              backTo={document.title}
              rootId={document.messageId}
              me={me}
              target={comment}
              onClose={close}
            />
          ) : (
            beside === 'versions' && (
              <VersionsPane document={document} open={open} writes={writes} onClose={close} />
            )
          )
        }
      >
        {text}
      </Pane>
    ),
  };
}
