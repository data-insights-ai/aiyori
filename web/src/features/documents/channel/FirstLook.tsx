// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useState } from 'react';

import type { Channel } from '../../chat';
import { channelDocumentQuery, hasChannelDocument } from './channelDocument';
import { documentLink } from './documentLink';

/** The channels whose first look was decided since the app loaded, whether
 * there was a document or not: whoever is in the channel by then is not
 * led away from it, and going back to it shows its messages. */
const decided = new WeakMap<QueryClient, Set<string>>();

/** Leads a new member to the channel's document on their first look at the
 * channel, also right after they joined it from its page; not when they
 * followed a link to a message. A channel without one shows its messages. */
export function FirstLook({ channel }: { channel: Channel }) {
  if (channel.role === undefined) return null;
  return <Look key={channel.id} channel={channel} />;
}

function Look({ channel }: { channel: Channel }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const { message, thread }: { message?: unknown; thread?: unknown } = useSearch({ strict: false });
  // As it was when the member's channel came: showing its messages reads them.
  const [first] = useState(
    () =>
      channel.firstLook === true &&
      hasChannelDocument(channel) &&
      message === undefined &&
      thread === undefined,
  );
  const { id } = channel;
  useEffect(() => {
    const done = decided.get(client) ?? new Set<string>();
    decided.set(client, done);
    if (!first || done.has(id)) return;
    let left = false;
    client.query(channelDocumentQuery(id)).then(
      (document) => {
        if (left || done.has(id)) return;
        done.add(id);
        if (document) void navigate(documentLink(document));
      },
      // The messages show; the menu opens the document.
      () => undefined,
    );
    return () => {
      left = true;
    };
  }, [first, client, id, navigate]);
  return null;
}
